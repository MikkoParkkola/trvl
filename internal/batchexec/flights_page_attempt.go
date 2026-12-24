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
	// A wait Google names is honoured in full (MIK-11488); with none, trvl's
	// default pause applies.
	now := time.Now()
	named, ok := namedRetryAfter(resp.Header.Get("Retry-After"), now)
	pause := named
	if !ok {
		pause = googleRefusalWait(resp.StatusCode, "", nil, now)
	}
	deadline, own := c.armRefusal(keyFlights, pause)
	// The note is tied to the deadline actually in force: when a later one
	// was already set, Google's wait is not the one that ends the pause.
	c.recordFlightsPauseSource(ok && own, deadline)
	logPageRefusal(resp, named, ok, pause)
	return true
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
