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
	done chan struct{}
	page batchexec.FlightsPage
	err  error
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
// one request; an eligible caller that joins one spends its own grant too, so
// nothing else in its action asks later. Otherwise the page is sent only when
// the caller may spend its action's grant (claimGooglePage); a context without
// a grant sends nothing. This is where a minimum interval between separate
// actions' pages would sit.
func fetchGooglePage(ctx context.Context, client *batchexec.Client, url string, stealth bool) (batchexec.FlightsPage, error) {
	key := fmt.Sprintf("%p|%v|%s", client, stealth, url)
	pagesMu.Lock()
	call, joined := pagesInFlight[key]
	switch {
	case joined:
		spendGrant(ctx) // under the lock: no sibling can claim in between
		pageJoined()
	case claimGooglePage(ctx):
		call = &pageInFlight{done: make(chan struct{})}
		pagesInFlight[key] = call
		go sendPage(ctx, client, key, url, stealth, call)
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

// errPagePanic is a shared page request that panicked.
var errPagePanic = errors.New("google flights page request failed unexpectedly")

// sendPage sends one shared page request on a deadline of its own, then
// releases its waiters, also if the fetch panics.
func sendPage(ctx context.Context, client *batchexec.Client, key, url string, stealth bool, call *pageInFlight) {
	defer func() {
		if recover() != nil {
			call.page, call.err = batchexec.FlightsPage{}, errPagePanic
		}
		pagesMu.Lock()
		delete(pagesInFlight, key)
		pagesMu.Unlock()
		close(call.done)
	}()
	shared, cancel := searchctx.DetachedWithin(ctx, pageFetchTimeout)
	defer cancel()
	call.page, call.err = client.FetchFlightsPageStealth(shared, url, stealth)
}
