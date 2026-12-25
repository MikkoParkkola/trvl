package flights

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// listPageMax is Google's limit per side on its web interface (operator,
// 2026-12-22: "max 5 departure cities or airports and max 5 destination").
const listPageMax = 5

// metroCodes are IATA codes for a city with several airports that are not
// themselves an airport code. Source: Wikipedia, "IATA airport code",
// section "Cities with multiple commercial airports", the list of cities
// whose code is reserved for the city (read 2026-12-22). A code like BKK,
// which is both the city and an airport, is not here. Such a code is not put
// on a list page: Google answers it as a city, and M1 has no member table to
// place that city's rows (MIK-11488 M1; city lists are M2). REK is added
// because Google's own place dictionary names it "Metropolitan Area" in every
// saved page, as it does LON, MIL, PAR, ROM and STO.
var metroCodes = map[string]bool{
	"BHZ": true, "BJS": true, "BUE": true, "BUH": true, "CHI": true, "JKT": true,
	"LON": true, "MIL": true, "MOW": true, "NYC": true, "OSA": true, "PAR": true,
	"REK": true, "RIO": true, "ROM": true, "SAO": true, "SEL": true, "SPK": true, "STO": true,
	"TCI": true, "TYO": true, "WAS": true, "YMQ": true, "YTO": true,
}

// listSkip is the Google status note of a pair that the list page did not
// answer for a stated reason. It is a skip, never a failure and never an
// answer: completeness does not count it either way.
type listSkip struct{ note string }

func (s listSkip) Error() string { return s.note }

// errNoListRow: the page was served and checked, and none of its rows is for
// this pair. That says nothing about whether such flights exist.
var errNoListRow = listSkip{"no fare among the rows Google returned for this list"}

func isListSkip(err error) bool {
	var s listSkip
	return errors.As(err, &s)
}

// listPage is one action's list page, shared by its pair searches.
type listPage struct {
	date, returnDate string
	url              string // the page sent: a round-trip list fare's link
	rows             map[[2]string][]models.FlightResult
	err              error     // not served, or failed its checks: every pair on it
	retrievedAt      time.Time // set when the rows came from the store of served pages
	// Codes not on the page and why, per side: a code left off one side
	// (say a sixth origin) may still be on the page on the other.
	skippedFrom, skippedTo map[string]string
}

type listPageKey struct{}

func listPageOf(ctx context.Context) *listPage {
	p, _ := ctx.Value(listPageKey{}).(*listPage)
	return p
}

// listPageFor gives one pair search its share of the action's list page.
// ok is false outside a list action, and for a search the page did not ask
// (another date, or a leg of a composed round trip).
func listPageFor(ctx context.Context, origin, dest, date, returnDate string) (res *models.FlightSearchResult, ok bool, err error) {
	p := listPageOf(ctx)
	if p == nil || inRoundTripLeg(ctx) || date != p.date || returnDate != p.returnDate {
		return nil, false, nil
	}
	if why, isSkipped := p.skippedFrom[origin]; isSkipped {
		return nil, true, listSkip{why}
	}
	if why, isSkipped := p.skippedTo[dest]; isSkipped {
		return nil, true, listSkip{why}
	}
	if p.err != nil {
		return nil, true, p.err
	}
	rows := p.rows[[2]string{origin, dest}]
	if len(rows) == 0 {
		return nil, true, errNoListRow
	}
	return &models.FlightSearchResult{Success: true, Count: len(rows), Flights: slices.Clone(rows), PageRetrievedAt: p.retrievedAt}, true, nil
}

// onListPage splits the typed codes into those the page names (typed order,
// duplicates dropped, at most five) and notes for the rest.
func onListPage(codes []string, skipped map[string]string) []string {
	var page []string
	for _, c := range codes {
		switch {
		case slices.Contains(page, c):
		case metroCodes[c]:
			skipped[c] = fmt.Sprintf("not asked on Google's list page: %s is a city code; search it alone to ask Google", c)
		case len(page) == listPageMax:
			skipped[c] = "not asked: Google's page holds 5 airports per side"
		default:
			page = append(page, c)
		}
	}
	return page
}

// listPageClient sends the list page; tests point it at a local stub.
var listPageClient = DefaultClient

// SetListPageClientForTest points the list page at c until restore runs, so
// a test in another package (mcp) can keep a typed list offline. Tests only.
func SetListPageClientForTest(c *batchexec.Client) (restore func()) {
	before := listPageClient
	listPageClient = func() *batchexec.Client { return c }
	return func() { listPageClient = before }
}

// SearchAirportList searches the airports the user typed as a list, up to
// five per side, with ONE Google results page for the whole list (MIK-11488
// M1). Every pair is still searched by the other providers; each pair's
// Google status comes from that one page. When one side holds only city
// codes, no list page can be built and the search is SearchMultiAirport's:
// the first pair gets an ordinary page. Trip search's own expansion keeps
// SearchMultiAirport, where the first pair gets the page.
func SearchAirportList(ctx context.Context, origins, destinations []string, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	opts.defaults()
	p := &listPage{date: date, returnDate: opts.ReturnDate, skippedFrom: map[string]string{}, skippedTo: map[string]string{}}
	from := onListPage(origins, p.skippedFrom)
	to := onListPage(destinations, p.skippedTo)
	switch {
	case len(from) == 0 || len(to) == 0:
		// Nothing left for a list page (say LON,PAR to BCN): search as PR
		// 1044 does, so the first pair still gets Google's page.
		return SearchMultiAirport(ctx, origins, destinations, date, opts)
	case opts.Adults > maxPagePassengers:
		p.err = fmt.Errorf("google flights takes at most %d passengers, got %d", maxPagePassengers, opts.Adults)
	default:
		// The page gets the per-provider deadline when one is set, as a
		// single-pair search's page does (searchFlightsCore).
		pageCtx := ctx
		if d, ok := explicitProviderTimeout(opts.ProviderTimeout); ok {
			var cancel context.CancelFunc
			pageCtx, cancel = context.WithTimeout(ctx, d)
			defer cancel()
		}
		p.url = GoogleListPageURL(from, to, date, opts)
		client, key := listPageClient(), pageStoreKey(p.url)
		fromStore := func() bool {
			st, ok := storedFor(pageCtx, client, key)
			if ok && len(st.Pairs) > 0 {
				p.rows, p.retrievedAt = pairsMap(st.Pairs), st.RetrievedAt
				return true
			}
			return false
		}
		if fromStore() {
			break
		}
		pageCtx = batchexec.WithPageAdmission(pageCtx, pageAdmission(client, key, func(pg batchexec.FlightsPage) (storedPage, bool) {
			rows, err := decodeListPage(pg, from, to, date, opts)
			return storedPage{Pairs: pairsOf(rows)}, err == nil && len(rows) > 0
		}))
		page, err := fetchGooglePage(pageCtx, client, p.url, opts.Stealth)
		switch {
		case errors.Is(err, batchexec.ErrPageHeld) && fromStore():
			// A search ahead of this one kept the page while it waited.
		case pageAllowanceSpent(err):
			p.err = err // the action's one page went elsewhere: not asked
		case err != nil:
			p.err = pageError(page, err)
		default:
			p.rows, p.err = decodeListPage(page, from, to, date, opts)
		}
	}
	return SearchMultiAirport(context.WithValue(withNotPrimary(ctx), listPageKey{}, p), origins, destinations, date, opts)
}
