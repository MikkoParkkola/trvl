package batchexec

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"
)

// GooglePageGap is the least time between two Google Flights results pages
// sent from this machine, by any trvl process. Measured 2026-12-24 and 25: all
// 27 pages sent 20 s or more after the one before were served, and the one
// refusal followed gaps of 11, 10 and 19 s (MIK-11547).
const GooglePageGap = 25 * time.Second

// PageTooSoonError is a results page that was not sent: another one went out
// less than the page gap ago, and the caller could not wait until Next.
type PageTooSoonError struct {
	Next time.Time     // when a page can go out
	ago  time.Duration // how long ago the last one did
	gap  time.Duration
}

func (e *PageTooSoonError) Error() string {
	return fmt.Sprintf("not asked: another Google Flights search ran %d s ago, and trvl leaves %d s between them",
		int(e.ago/time.Second), int(e.gap/time.Second))
}

// pageTurn marks a request as a results page. previous is when the last page
// before this one went out (zero for none), for the page log line.
type pageTurn struct{ previous time.Time }

type (
	pageTurnKey      struct{}
	pageWaitLimitKey struct{}
	pageNoticeKey    struct{}
)

// WithPageWaitLimit bounds the wait for a page's turn made with ctx: a turn
// that comes after until is not waited for (PageTooSoonError, at once).
func WithPageWaitLimit(ctx context.Context, until time.Time) context.Context {
	return context.WithValue(ctx, pageWaitLimitKey{}, until)
}

// WithPageWaitNotice has fn told how long a page made with ctx is about to
// wait for its turn, before it waits.
func WithPageWaitNotice(ctx context.Context, fn func(time.Duration)) context.Context {
	return context.WithValue(ctx, pageNoticeKey{}, fn)
}

// admitPage runs with the Google lock held and no pause in force. It stops a
// results page whose answer is already held (ErrPageHeld) or that comes too
// soon (PageTooSoonError). An admitted page is recorded before it is sent: a
// request that then fails may still have reached Google. Any other request
// passes.
func (c *Client) admitPage(ctx context.Context) error {
	if heldAnswer(ctx) {
		return ErrPageHeld
	}
	turn, ok := ctx.Value(pageTurnKey{}).(*pageTurn)
	if !ok {
		return nil
	}
	now := time.Now()
	last := c.lastPageSent(now)
	if next := last.Add(c.pageGap); !last.IsZero() && now.Before(next) {
		return &PageTooSoonError{Next: next, ago: now.Sub(last), gap: c.pageGap}
	}
	turn.previous = last
	c.recordPageSent(now)
	return nil
}

// recordPageSent keeps the time a results page went out, for this process and
// the others. The Google lock is held.
func (c *Client) recordPageSent(at time.Time) {
	c.lastPage = at
	if err := c.writeTime(c.statePath(googleFlightsLastPageFilename), at); err != nil {
		slog.Debug("google page time persist", "error", logredact.Err(err))
	}
}

// PageWait is how long a results page asked at now would wait for its turn, at
// most the page gap. While another Google call is being sent, whose outcome is
// not known yet, it is the whole gap.
func (c *Client) PageWait(now time.Time) time.Duration {
	if !c.googleMu.TryLock() {
		return c.pageGap
	}
	defer c.googleMu.Unlock()
	last := c.lastPageSent(now)
	if last.IsZero() {
		return 0
	}
	return max(last.Add(c.pageGap).Sub(now), 0)
}

// statePath is a file of the shared folder, or "" for a memory-only client.
func (c *Client) statePath(name string) string {
	if c.refusalDir == "" {
		return ""
	}
	return filepath.Join(c.refusalDir, name)
}

// lastPageSent is when this machine last sent a results page: the later of
// this process's own record and the shared one. A time ahead of now (a clock
// set back, a damaged file) is not used.
func (c *Client) lastPageSent(now time.Time) (last time.Time) {
	shared, _ := c.readTime(c.statePath(googleFlightsLastPageFilename))
	for _, at := range []time.Time{c.lastPage, shared} {
		if at.After(last) && !at.After(now) {
			last = at
		}
	}
	return last
}

// waitPageTurn waits for the turn soon names, without holding any lock. The
// caller then starts over, so the pause and the kept answers are checked again
// and a page another search sent meanwhile counts. A turn past the caller's
// limit or deadline is not waited for: soon comes back at once.
func waitPageTurn(ctx context.Context, soon *PageTooSoonError) error {
	if until, ok := ctx.Value(pageWaitLimitKey{}).(time.Time); ok && soon.Next.After(until) {
		return soon
	}
	if end, ok := ctx.Deadline(); ok && soon.Next.After(end) {
		return soon
	}
	wait := time.Until(soon.Next)
	if tell, ok := ctx.Value(pageNoticeKey{}).(func(time.Duration)); ok && wait >= time.Second {
		tell(wait)
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
