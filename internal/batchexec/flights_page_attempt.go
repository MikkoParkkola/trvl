package batchexec

import (
	"context"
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

// flightsPageDefaultPause, when set, replaces trvl's default pause after a
// refused results page that named no wait. Zero (trvl's normal default) in
// every release build; only the T2 test build (google_pause_t2.go, build tag
// trvl_t2pause) sets it.
var flightsPageDefaultPause time.Duration

// armPageStop arms the pause for a refused results page, whichever check
// caught it (the page shape here, or the shared 403/429 check), and writes
// its log line. key keeps the scope the shared check chose: a 429 pauses
// every Google call. Only the Flights pause honours a wait Google named in
// full (MIK-11488); the shared pause keeps its bounded wait.
func (c *Client) armPageStop(key refusalKey, resp *http.Response, body []byte) {
	now := time.Now()
	header := resp.Header.Get("Retry-After")
	named, ok := namedRetryAfter(header, now)
	var pause time.Duration
	switch {
	case key == keyFlights && ok && named > 0:
		pause = named
	case key == keyFlights && flightsPageDefaultPause > 0:
		pause = flightsPageDefaultPause // a T2 test build only
	case key == keyFlights:
		pause = googleRefusalWait(resp.StatusCode, "", body, now)
	default:
		pause = googleRefusalWait(resp.StatusCode, header, body, now)
	}
	deadline, own := c.armRefusal(key, pause)
	if key == keyFlights && ok && named > 0 && own {
		c.recordNamedFlightsPause(deadline)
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
