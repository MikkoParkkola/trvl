package flights

// MIK-11488 RT.7, design rev 2: one grant per user action, claimed only by
// the action's primary query, checked where the page request is sent.

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

func googleRows(res *models.FlightSearchResult) int {
	if res == nil {
		return 0
	}
	return countProvider(res.Flights, googleProvider)
}

// A context with no grant sends nothing: a search started from a bare
// context (a detector on context.Background, say) gets no Google.
func TestNoGrantSendsNothing(t *testing.T) {
	client, pages := pageCounter(t, oneWayPage(t))
	_, _ = SearchFlightsWithClient(t.Context(), client, "HEL", "NRT", "2026-06-15", SearchOptions{NoHacks: true})
	if got := pages.Load(); got != 0 {
		t.Fatalf("a search with no grant sent %d Google pages, want 0", got)
	}
}

// The one request is the user's own route, and its fare reaches the result.
func TestThePrimaryRouteGetsThePage(t *testing.T) {
	client, pages := pageCounter(t, oneWayPage(t))
	nestedSearches(t, client, [2]string{"TKU", "NRT"}, [2]string{"HEL", "NRT"})
	res, err := SearchFlightsWithClient(WithGoogleGrant(t.Context()), client, "HEL", "NRT", "2026-06-15", SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if pages.Load() != 1 || googleRows(res) == 0 {
		t.Fatalf("pages %d, Google rows %d; want 1 page and the fixture's rows in the result", pages.Load(), googleRows(res))
	}
}

// One user action calling the public search entry several times (the
// optimizer's shape) sends one page in all.
func TestOneActionSeveralSearchesOnePage(t *testing.T) {
	client, pages := pageCounter(t, oneWayPage(t))
	action := WithGoogleGrant(t.Context())
	for _, from := range []string{"HEL", "TKU", "TMP"} {
		_, _ = SearchFlightsWithClient(action, client, from, "NRT", "2026-06-15", SearchOptions{NoHacks: true})
	}
	if got := pages.Load(); got != 1 {
		t.Fatalf("one action of three searches sent %d Google pages, want 1", got)
	}
}

// Parallel searches under one grant send one page (CI runs it with -race).
func TestParallelSearchesShareOneGrant(t *testing.T) {
	client, pages := pageCounter(t, oneWayPage(t))
	action := WithGoogleGrant(t.Context())
	var wg sync.WaitGroup
	for i := range 6 {
		order := []models.SortBy{models.SortCheapest, models.SortDuration}[i%2]
		wg.Go(func() {
			_, _ = SearchFlightsWithClient(action, client, "HEL", "NRT", "2026-06-15", SearchOptions{NoHacks: true, SortBy: order})
		})
	}
	wg.Wait()
	if got := pages.Load(); got != 1 {
		t.Fatalf("six parallel searches under one grant sent %d Google pages, want 1", got)
	}
}

// A nested search for the same route never serves the primary a result that
// skipped Google, whichever of the two runs first.
func TestNestedSearchNeverStarvesThePrimary(t *testing.T) {
	for _, nestedFirst := range []bool{true, false} {
		client, _ := pageCounter(t, oneWayPage(t))
		action := WithGoogleGrant(t.Context())
		nested := func() {
			_, _ = SearchFlightsWithClient(searchctx.StartSavingsPass(action), client, "HEL", "NRT", "2026-06-15", SearchOptions{NoHacks: true})
		}
		if nestedFirst {
			nested()
		}
		res, _ := SearchFlightsWithClient(action, client, "HEL", "NRT", "2026-06-15", SearchOptions{NoHacks: true})
		if !nestedFirst {
			nested()
		}
		if googleRows(res) == 0 {
			t.Fatalf("nested first=%v: the primary's result has no Google rows", nestedFirst)
		}
	}
}

// A refusal redirect is not followed: its target receives nothing.
func TestARefusalRedirectIsNotFollowed(t *testing.T) {
	var followed atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { followed.Add(1) }))
	t.Cleanup(target.Close)
	refuse := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		http.Redirect(rw, r, target.URL+"/sorry/index", http.StatusFound)
	}))
	t.Cleanup(refuse.Close)
	client := batchexec.NewTestClient(refuse.URL)
	_, _ = SearchFlightsWithClient(WithGoogleGrant(t.Context()), client, "HEL", "NRT", "2026-06-15", SearchOptions{NoHacks: true})
	if got := followed.Load(); got != 0 {
		t.Fatalf("the redirect target received %d requests, want 0", got)
	}
}
