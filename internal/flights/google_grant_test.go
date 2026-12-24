package flights

// MIK-11488 RT.7, design rev 2: one grant per user action, claimed only by
// the action's primary query, checked where the page request is sent.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// searchGoogleFlightsWithClient is, for the older page tests, one Google page
// search as its own user action: each call gets a fresh grant, as a separate
// CLI command or tool call would.
func searchGoogleFlightsWithClient(base context.Context, cl *batchexec.Client, from, to, day string, o SearchOptions) (*models.FlightSearchResult, error) {
	own := context.WithValue(base, googleGrantKey{}, newGoogleGrant())
	return SearchGooglePage(own, cl, from, to, day, o)
}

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
	res, _ := SearchFlightsWithClient(t.Context(), client, "HEL", "NRT", "2026-06-15", SearchOptions{NoHacks: true})
	if got := pages.Load(); got != 0 {
		t.Fatalf("a search with no grant sent %d Google pages, want 0", got)
	}
	// Not silently: the Google status that every output prints says so.
	said := false
	for _, st := range res.ProviderStatuses {
		said = said || (st.ID == "google_flights" && st.Error == noGrantNote)
	}
	if !said {
		t.Fatalf("no Google status says %q: %+v", noGrantNote, res.ProviderStatuses)
	}
}

// The one request is the user's own route, and its fare reaches the result.
func TestThePrimaryRouteGetsThePage(t *testing.T) {
	client, pages := pageCounter(t, oneWayPage(t))
	passes := nestedSearches(t, client, [2]string{"TKU", "NRT"}, [2]string{"HEL", "NRT"})
	res, err := SearchFlightsWithClient(WithGoogleGrant(savingsAsked()), client, "HEL", "NRT", "2026-06-15", SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if passes.Load() == 0 {
		t.Fatal("the savings pass did not run, so the test checks nothing")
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
	var asked atomic.Int32
	refuse := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		http.Redirect(rw, r, target.URL+"/sorry/index", http.StatusFound)
	}))
	t.Cleanup(refuse.Close)
	client := batchexec.NewTestClient(refuse.URL)
	_, _ = SearchFlightsWithClient(WithGoogleGrant(t.Context()), client, "HEL", "NRT", "2026-06-15", SearchOptions{NoHacks: true})
	if asked.Load() != 1 || followed.Load() != 0 {
		t.Fatalf("refusing server asked %d times, redirect target %d; want 1 and 0", asked.Load(), followed.Load())
	}
}

// Two separate actions asking the same page at the same moment send it once:
// the second waits for the first's request instead of sending its own.
func TestTwoActionsShareOnePageInFlight(t *testing.T) {
	var pages atomic.Int32
	firstIn, secondIn, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	page := oneWayPage(t)
	slow := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/travel/flights" {
			_, _ = rw.Write(page)
			return
		}
		switch pages.Add(1) {
		case 1:
			close(firstIn)
			<-release
		case 2:
			close(secondIn)
		}
		_, _ = rw.Write(page)
	}))
	t.Cleanup(slow.Close)
	joined := make(chan struct{})
	real := pageJoined
	t.Cleanup(func() { pageJoined = real })
	pageJoined = func() { close(joined) }
	client := batchexec.NewTestClient(slow.URL)
	var wg sync.WaitGroup
	actions := []context.Context{WithGoogleGrant(t.Context()), WithGoogleGrant(t.Context())}
	results := make([]*models.FlightSearchResult, len(actions))
	ask := func(i int) <-chan struct{} {
		done := make(chan struct{})
		wg.Go(func() {
			defer close(done)
			results[i], _ = SearchGooglePage(actions[i], client, "HEL", "NRT", "2026-06-15", SearchOptions{})
		})
		return done
	}
	// Every wait also ends when the search it waits on returns, so a search
	// that never reaches its signal fails the test instead of hanging it.
	firstDone := ask(0)
	select {
	case <-firstIn: // the first request is held upstream
	case <-firstDone:
		close(release)
		wg.Wait()
		t.Fatal("the first action returned without sending its page")
	}
	secondDone := ask(1)
	// A second request instead of a join also releases the first, so a
	// broken share fails on the count below instead of hanging.
	select {
	case <-joined:
	case <-secondIn:
	case <-secondDone:
	}
	close(release)
	wg.Wait()
	if got := pages.Load(); got != 1 {
		t.Fatalf("two actions asking one page at once sent %d requests, want 1", got)
	}
	// Sharing loses no fares: both actions get the page's Google rows.
	for i, res := range results {
		if googleRows(res) == 0 {
			t.Fatalf("action %d got no Google rows from the shared page: %+v", i, res)
		}
	}
	// The action that joined spent its grant too: nothing later in it, a
	// cross-shop segment say, may send a page of its own.
	for i, action := range actions {
		if claimGooglePage(action) {
			t.Fatalf("action %d still had an unspent grant after its page was answered", i)
		}
	}
	if claimGooglePage(withNotPrimary(WithGoogleGrant(t.Context()))) {
		t.Fatal("a non-primary search (cross-shop's segments) claimed a fresh grant")
	}
}

// Multi-airport: the one page goes to the first pair the fan-out actually
// searches, in input order (BCN-BCN is discarded, so HEL-BCN); the other pair
// is not eligible and its Google status says why.
func TestMultiAirportGivesThePageToTheFirstSearchedPair(t *testing.T) {
	var mu sync.Mutex
	eligible := map[string]bool{}
	note := ""
	record := func(ctx context.Context, origin, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		defer mu.Unlock()
		eligible[origin] = googleEligible(ctx)
		if origin == "TLL" {
			note = googleSkipNote(ctx, nil)
		}
		return &models.FlightSearchResult{Success: true}, nil
	}
	_, _ = SearchMultiAirport(WithGoogleGrant(t.Context()), []string{"BCN", "HEL", "TLL"}, []string{"BCN"}, "2027-03-01", SearchOptions{SearchOverride: record})
	if !eligible["HEL"] || eligible["TLL"] || len(eligible) != 2 {
		t.Fatalf("eligible per origin %v, want only HEL", eligible)
	}
	if note != errGoogleNotAsked.Error() {
		t.Fatalf("the other pair's Google note is %q, want %q", note, errGoogleNotAsked)
	}
}

// The search that starts a shared page request keeps its own deadline: a slow
// page does not hold it past the time its caller gave it.
func TestThePageStarterKeepsItsOwnDeadline(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { <-release }))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) }) // runs first: frees the handler so Close can return
	short, cancel := context.WithTimeout(WithGoogleGrant(t.Context()), 100*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, err := SearchGooglePage(short, batchexec.NewTestClient(slow.URL), "HEL", "NRT", "2026-06-15", SearchOptions{})
	if took := time.Since(began); err == nil || took > 2*time.Second {
		t.Fatalf("returned after %v with %v; want its own deadline's error within about 100 ms", took, err)
	}
}

// Joining a page in flight is the same rule as sending one: a search that
// may not ask Google (no grant, not primary, its grant spent, inside a
// savings pass of another action) gets "not asked" at once, and never the
// page another action started. Signalled, not timed: a join calls pageJoined.
func TestAnIneligibleSearchDoesNotJoinAPageInFlight(t *testing.T) {
	arrived, release := make(chan struct{}), make(chan struct{})
	var first sync.Once
	held := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/travel/flights" {
			first.Do(func() { close(arrived) })
			<-release
		}
	}))
	t.Cleanup(held.Close)
	joins := make(chan struct{}, 8)
	before := pageJoined
	pageJoined = func() { joins <- struct{}{} }
	client := batchexec.NewTestClient(held.URL)
	starterDone := make(chan struct{})
	starter := WithGoogleGrant(t.Context())
	go func() {
		defer close(starterDone)
		_, _ = SearchGooglePage(starter, client, "HEL", "NRT", "2026-06-15", SearchOptions{})
	}()
	// The body ends with the starter released and returned, so the hook is
	// restored with no search left that could read it.
	defer func() { close(release); <-starterDone; pageJoined = before }()
	select {
	case <-arrived:
	case <-starterDone:
		t.Fatal("the starting search returned without sending its page")
	}
	spent := WithGoogleGrant(t.Context())
	claimGooglePage(spent)
	for _, tc := range []struct {
		name string
		ctx  context.Context
	}{
		{"no grant", t.Context()},
		{"non-primary", withNotPrimary(WithGoogleGrant(t.Context()))},
		{"spent grant", spent},
		{"another action's savings pass", searchctx.StartSavingsPass(WithGoogleGrant(t.Context()))},
		// The starting action's own marked searches are not asked either:
		// sharing its grant does not make them eligible.
		{"the same action's savings pass", searchctx.StartSavingsPass(starter)},
		{"the same action's non-primary search", withNotPrimary(starter)},
	} {
		answer := make(chan error, 1)
		go func() {
			_, err := SearchGooglePage(tc.ctx, client, "HEL", "NRT", "2026-06-15", SearchOptions{})
			answer <- err
		}()
		select {
		case err := <-answer:
			if !pageAllowanceSpent(err) {
				t.Errorf("%s: got %v, want %v", tc.name, err, errGoogleNotAsked)
			}
		case <-joins:
			t.Errorf("%s: joined another action's page in flight", tc.name)
		}
	}
}

// A granted search inside a savings pass that skipped Google says why in
// its Google status, like every other skip.
func TestASavingsPassSearchSaysGoogleWasNotAsked(t *testing.T) {
	pass := searchctx.StartSavingsPass(WithGoogleGrant(t.Context()))
	if got := googleSkipNote(pass, nil); got != errGoogleNotAsked.Error() {
		t.Fatalf("savings-pass Google note %q, want %q", got, errGoogleNotAsked)
	}
}

// A search whose caller has already given up sends no page and keeps its
// grant: the request would run detached, for nobody.
func TestACancelledSearchSendsNoPage(t *testing.T) {
	client, pages := pageCounter(t, oneWayPage(t))
	action := WithGoogleGrant(t.Context())
	gone, cancel := context.WithCancel(action)
	cancel()
	_, _ = SearchGooglePage(gone, client, "HEL", "NRT", "2026-06-15", SearchOptions{})
	if n := pages.Load(); n != 0 {
		t.Fatalf("a cancelled search sent %d Google pages, want 0", n)
	}
	if !claimGooglePage(action) {
		t.Fatal("the cancelled search spent the action's grant")
	}
}

// A context with no grant can never claim, so no page in flight is ever
// recorded with a nil grant that a no-grant caller would then match.
func TestNoGrantNeverClaims(t *testing.T) {
	if claimGooglePage(t.Context()) || claimGooglePage(withNotPrimary(t.Context())) {
		t.Fatal("a context without a grant claimed a Google page")
	}
}

// Two actions never share an id, also after the first grant is gone: the
// id is a counter, not an address the runtime may hand out again.
func TestGrantIDsAreNeverReused(t *testing.T) {
	a, b := grantID(WithGoogleGrant(t.Context())), grantID(WithGoogleGrant(t.Context()))
	if a == "" || a == b || strings.HasPrefix(a, "0x") {
		t.Fatalf("grant ids %q and %q; want two distinct counter values", a, b)
	}
}
