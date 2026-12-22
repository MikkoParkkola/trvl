package flights

import (
	"context"
	"fmt"
	"sync"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
)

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
// already in flight (same client, same URL) is shared, so it is one request.
// Otherwise the page is sent only when the caller may spend its action's
// grant (claimGooglePage); a context without a grant sends nothing. This is
// where a minimum interval between separate actions' pages would sit.
func fetchGooglePage(ctx context.Context, client *batchexec.Client, url string, stealth bool) (batchexec.FlightsPage, error) {
	key := clientKey(client) + url
	pagesMu.Lock()
	if call, ok := pagesInFlight[key]; ok {
		pagesMu.Unlock()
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

	call.page, call.err = client.FetchFlightsPageStealth(ctx, url, stealth)
	pagesMu.Lock()
	delete(pagesInFlight, key)
	pagesMu.Unlock()
	close(call.done)
	return call.page, call.err
}

// clientKey keeps two clients' identical pages apart (tests point each client
// at its own server).
func clientKey(client *batchexec.Client) string { return fmt.Sprintf("%p|", client) }
