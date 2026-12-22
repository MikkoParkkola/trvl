package flights

import (
	"context"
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
	if call, ok := pagesInFlight[key]; ok {
		pagesMu.Unlock()
		spendGrant(ctx)
		select {
		case <-call.done:
			return call.page, call.err
		case <-ctx.Done():
			return batchexec.FlightsPage{}, ctx.Err()
		}
	}
	if !claimGooglePage(ctx) {
		pagesMu.Unlock()
		return batchexec.FlightsPage{}, errGoogleNotAsked
	}
	call := &pageInFlight{done: make(chan struct{})}
	pagesInFlight[key] = call
	pagesMu.Unlock()
	// Released even if the fetch panics, so waiters never hang.
	defer func() {
		pagesMu.Lock()
		delete(pagesInFlight, key)
		pagesMu.Unlock()
		close(call.done)
	}()

	shared, cancel := searchctx.DetachedWithin(ctx, pageFetchTimeout)
	defer cancel()
	call.page, call.err = client.FetchFlightsPageStealth(shared, url, stealth)
	return call.page, call.err
}
