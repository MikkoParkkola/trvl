package flights

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// pageFetchTimeout bounds a shared page request on its own clock, so the
// first caller's deadline cannot cancel it for callers still waiting.
const pageFetchTimeout = 45 * time.Second

// pageInFlight is one results-page request being sent; callers asking the
// same page meanwhile wait for it instead of sending it again.
type pageInFlight struct {
	done  chan struct{}
	page  batchexec.FlightsPage
	err   error
	grant *googleGrant // the grant of the action that started the request
}

var (
	pagesMu       sync.Mutex
	pagesInFlight = map[string]*pageInFlight{}
	// pageJoined runs, under pagesMu, when a caller joins a page already in
	// flight; tests replace it to wait for the join instead of sleeping.
	pageJoined = func() {}
)

// fetchGooglePage is the only way to Google's results page. An identical page
// already in flight (same client, URL and transport mode) is shared, so it is
// one request. Joining follows the rule for sending: only a caller that is
// eligible (googleEligible: not a savings pass, a sweep day, a leg or a marked
// secondary search) may join. A search of the action that started the
// request joins on that grant; a search of another action joins only when it
// could have sent the page itself, and spends its own grant to do so
// (claimGooglePage). Every other caller is not asked, in flight or not; a
// context without a grant sends nothing. A page that comes too soon after the
// last one waits its turn in the client, at most until pageWaitUntil.
func fetchGooglePage(ctx context.Context, client *batchexec.Client, url string, stealth bool) (batchexec.FlightsPage, error) {
	key := fmt.Sprintf("%p|%v|%s", client, stealth, url)
	pagesMu.Lock()
	call, inFlight := pagesInFlight[key]
	switch {
	case ctx.Err() != nil:
		// Already cancelled, checked under the lock so a caller cancelled
		// while waiting for it neither starts nor joins a page: the request
		// runs detached and would go out for nobody (MIK-11488 RT.7).
		pagesMu.Unlock()
		return batchexec.FlightsPage{}, ctx.Err()
	case inFlight && googleEligible(ctx) && (grantOf(ctx) == call.grant || claimGooglePage(ctx)):
		pageJoined() // under the lock: no sibling can claim in between
	case !inFlight && claimGooglePage(ctx):
		call = &pageInFlight{done: make(chan struct{}), grant: grantOf(ctx)}
		pagesInFlight[key] = call
		go sendPage(batchexec.WithPageWaitLimit(ctx, pageWaitUntil(ctx)), client, key, url, stealth, call)
	default:
		pagesMu.Unlock()
		return batchexec.FlightsPage{}, errGoogleNotAsked
	}
	pagesMu.Unlock()
	// Every caller, the one that started the request too, waits on its own
	// deadline; the request itself runs on its own (sendPage).
	select {
	case <-call.done:
		return call.page, call.err
	case <-ctx.Done():
		return batchexec.FlightsPage{}, ctx.Err()
	}
}

// pageWaitUntil is the latest time a page of this search may wait for its
// turn: one gap from now, and early enough to leave the caller the time a
// search has without a wait.
func pageWaitUntil(ctx context.Context) time.Time {
	if set, ok := ctx.Value(pageWaitKey{}).(time.Time); ok {
		return set
	}
	until := time.Now().Add(batchexec.GooglePageGap)
	if end, ok := ctx.Deadline(); ok {
		if latest := end.Add(-sharedFlightSearchTimeout); latest.Before(until) {
			return latest
		}
	}
	return until
}

// googlePageCtx is the context of one search's Google page: the wait limit
// comes from the search's own deadline, and a per-provider timeout, when the
// caller set one, bounds the page itself, not the wait for its turn.
func googlePageCtx(ctx context.Context, client *batchexec.Client, timeout time.Duration) (context.Context, context.CancelFunc) {
	d, ok := explicitProviderTimeout(timeout)
	if !ok {
		end, limited := ctx.Deadline()
		if !limited {
			return ctx, func() {}
		}
		// The other sources start once Google is done, so a page that hangs
		// leaves them time to answer.
		rest := min(10*time.Second, time.Until(end)/3)
		return context.WithDeadline(context.WithValue(ctx, pageWaitKey{}, pageWaitUntil(ctx)), end.Add(-rest))
	}
	// The timeout grows by exactly the wait the page is allowed, so a page never
	// goes out for a search that has already given up on it.
	now := time.Now()
	until := now
	if client != nil {
		if turn := now.Add(client.PageWait(now)); !turn.After(pageWaitUntil(ctx)) {
			d, until = d+turn.Sub(now), turn
		}
	}
	return context.WithTimeout(context.WithValue(ctx, pageWaitKey{}, until), d)
}

// pageWaitKey carries a wait limit set before a shorter timeout was put on
// the context.
type pageWaitKey struct{}

// pageWaitRoom is the time a shared search gets on top of its own for that
// wait: none when it does not ask Google or its caller cannot wait.
func pageWaitRoom(ctx context.Context) time.Duration {
	if !googleEligible(ctx) {
		return 0
	}
	return max(time.Until(pageWaitUntil(ctx)), 0)
}

// errPagePanic is a shared page request that panicked.
var errPagePanic = errors.New("google flights page request failed unexpectedly")

// sendPage sends one shared page request on a deadline of its own, then
// releases its waiters, also if the fetch panics.
func sendPage(ctx context.Context, client *batchexec.Client, key, url string, stealth bool, call *pageInFlight) {
	defer func() {
		if recover() != nil {
			call.page, call.err = batchexec.FlightsPage{}, errPagePanic
		}
		// Delete and release under one lock: no caller can find the entry
		// gone yet its waiters still waiting.
		pagesMu.Lock()
		delete(pagesInFlight, key)
		close(call.done)
		pagesMu.Unlock()
	}()
	shared, cancel := searchctx.DetachedWithin(ctx, batchexec.GooglePageGap+pageFetchTimeout)
	defer cancel()
	call.page, call.err = client.FetchFlightsPageStealth(shared, url, stealth)
}
