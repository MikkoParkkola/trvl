package batchexec

import (
	"context"
	"errors"
)

// ErrPageHeld is a results page not sent because, once admitted, the caller
// found the answer already held (see PageAdmission.Held).
var ErrPageHeld = errors.New("google flights page already held")

// PageAdmission lets the caller of FetchFlightsPageStealth act while the
// machine-wide Google lock is held, so what it keeps and what it re-checks
// cannot be overtaken by another process asking the same page.
type PageAdmission struct {
	// Held runs once admission is won and no pause holds. True means the
	// answer is already held: nothing is sent and ErrPageHeld is returned.
	Held func() bool
	// Kept runs on a complete results page, before the lock is let go.
	Kept func(FlightsPage)
}

type admissionKey struct{}
type answeredKey struct{}

// WithPageAdmission attaches adm to the page request made with ctx.
func WithPageAdmission(ctx context.Context, adm PageAdmission) context.Context {
	return context.WithValue(ctx, admissionKey{}, adm)
}

// SetNoCache turns the client's response cache off.
func (c *Client) SetNoCache(disable bool) { c.noCache = disable }

// NoCache says whether the client's response cache is off.
func (c *Client) NoCache() bool { return c.noCache }

// heldAnswer reports whether the request's Held hook finds the answer held.
func heldAnswer(ctx context.Context) bool {
	adm, _ := ctx.Value(admissionKey{}).(PageAdmission)
	return adm.Held != nil && adm.Held()
}

// answered runs the hook FetchFlightsPageStealth set for a complete answer,
// still under the Google lock; only a results page request sets one.
func answered(ctx context.Context) {
	if fn, ok := ctx.Value(answeredKey{}).(func()); ok {
		fn()
	}
}
