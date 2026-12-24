package batchexec

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// Helpers for the Google Flights results page (MIK-11488), kept out of
// client.go so the shared client stays within its size limit.

// pageRefusal classifies one page answer from its status, Location header
// and body: true means Google refused this machine and the Flights pause must
// be armed. The retry loop calls it with the in-flight Google lock still
// held, so nothing else can be sent between the refusal and the pause. RPC
// callers pass nil.
type pageRefusal func(status int, location string, body []byte) bool

// armIfPageRefused runs refused on one answer and arms the Flights pause when
// it says so. Called with the Google lock held.
func (c *Client) armIfPageRefused(refused pageRefusal, resp *http.Response, body []byte) bool {
	if refused == nil {
		return false
	}
	if !refused(resp.StatusCode, resp.Header.Get("Location"), body) {
		return false
	}
	c.armPageStop(keyFlights, resp, nil)
	return true
}

// armGoogleStop arms the pause the shared Google refusal check chose: for
// the results page with the page's wait and log line (armPageStop), for any
// other Google call with its bounded wait. Called with the Google lock held.
func (c *Client) armGoogleStop(key refusalKey, page bool, resp *http.Response, body []byte) {
	if page {
		c.armPageStop(key, resp, body)
		return
	}
	wait := googleRefusalWait(resp.StatusCode, resp.Header.Get("Retry-After"), body, time.Now())
	c.armRefusal(key, wait)
	slog.Warn("google_refused", "status", resp.StatusCode, "cooldown_s", wait.Seconds())
}

// armPageStop arms the pause for a refused results page, whichever check
// caught it (the page shape here, or the shared 403/429 check), and writes
// its log line. key keeps the scope the shared check chose: a 429 pauses
// every Google call with its bounded wait. A wait Google named binds the
// Flights page in full in either case (MIK-11488): its deadline is written
// to the note first, then the Flights pause is armed to that same deadline,
// so an interruption between the two writes never leaves only a shorter
// pause.
func (c *Client) armPageStop(key refusalKey, resp *http.Response, body []byte) {
	now := time.Now()
	header := resp.Header.Get("Retry-After")
	named, ok := namedRetryAfter(header, now)
	pause := googleRefusalWait(resp.StatusCode, header, body, now)
	if key == keyFlights {
		pause = googleRefusalWait(resp.StatusCode, "", body, now)
		if flightsPageDefaultPause > 0 {
			pause = flightsPageDefaultPause // the T2 test build only
		}
	}
	if ok && named > 0 {
		deadline := now.Add(named)
		// Only a later deadline replaces the note: never shorten a wait
		// Google named that is still in force.
		if deadline.After(c.namedFlightsDeadline(now)) {
			c.recordNamedFlightsPause(deadline)
		}
		c.armRefusalUntil(keyFlights, deadline)
		if key == keyFlights {
			pause = named
		}
	}
	if key != keyFlights || !ok || named <= 0 {
		c.armRefusal(key, pause)
	}
	logPageRefusal(resp, named, ok, pause)
}

// singleAttemptKey tags a request context: the request may reach the wire at
// most once, on any transport. Untagged requests keep the HTTP/1.1 fallback.
type singleAttemptKey struct{}

func withSingleAttempt(ctx context.Context) context.Context {
	return context.WithValue(ctx, singleAttemptKey{}, true)
}

func singleAttempt(ctx context.Context) bool {
	tagged, _ := ctx.Value(singleAttemptKey{}).(bool)
	return tagged
}
