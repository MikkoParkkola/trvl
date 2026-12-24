package flights

// MIK-11488 RT.7: Google is asked only by the user's top-level search, and at
// most once. On 2026-12-22 one one-way search sent 8 Google pages (the route
// three times, three nearby origins, the route once more) and the 8th met
// Google's bot check.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// pageCounter answers each Google results-page request with page and counts
// them.
func pageCounter(t *testing.T, page []byte) (*batchexec.Client, *atomic.Int32) {
	t.Helper()
	var pages atomic.Int32
	count := func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/travel/flights" {
			pages.Add(1)
		}
		_, _ = rw.Write(page)
	}
	stub := httptest.NewServer(http.HandlerFunc(count))
	t.Cleanup(stub.Close)
	return batchexec.NewTestClient(stub.URL), &pages
}

// nestedSearches wires a savings engine that, like the real detectors, runs
// nested flight searches on the pass's context, one per route given. It
// returns how many passes ran, so a test can show it checked a pass.
func nestedSearches(t *testing.T, client *batchexec.Client, routes ...[2]string) *atomic.Int32 {
	t.Helper()
	var passes atomic.Int32
	before := composeHackSaving
	t.Cleanup(func() { composeHackSaving = before })
	composeHackSaving = func(passCtx context.Context, req HackComposeRequest) *models.HackSaving {
		passes.Add(1)
		for i, r := range routes {
			order := models.SortCheapest
			if i%2 == 1 {
				order = models.SortDuration // ignored by the page, so a separate memo entry on main
			}
			_, _ = SearchFlightsWithClient(passCtx, client, r[0], r[1], req.Date, SearchOptions{SortBy: order})
		}
		return nil
	}
	return &passes
}

func oneWayPage(t *testing.T) []byte {
	t.Helper()
	return rpcBodyAsPage(makeFlightResponseBodyFor(t, "HEL", "NRT", 2026, 6, 15))
}

// A one-way search with its savings pass asks Google one page: the pass's
// nested searches, for nearby origins or the same route, ask Google nothing.
func TestOneWayWithSavingsPassSendsOnePage(t *testing.T) {
	client, pages := pageCounter(t, oneWayPage(t))
	passes := nestedSearches(t, client, [2]string{"TKU", "NRT"}, [2]string{"HEL", "HND"}, [2]string{"TMP", "NRT"})
	if _, err := SearchFlightsWithClient(WithGoogleGrant(savingsAsked()), client, "HEL", "NRT", "2026-06-15", SearchOptions{}); err != nil {
		t.Fatal(err)
	}
	if passes.Load() == 0 {
		t.Fatal("the savings pass did not run, so the test checks nothing")
	}
	if got := pages.Load(); got != 1 {
		t.Fatalf("one one-way search sent %d Google pages, want 1", got)
	}
}

// One URL, one request: nested searches of the user's own route that differ
// only in options the page ignores send no second, identical page.
func TestOneURLOneRequest(t *testing.T) {
	client, pages := pageCounter(t, oneWayPage(t))
	passes := nestedSearches(t, client, [2]string{"HEL", "NRT"}, [2]string{"HEL", "NRT"})
	if _, err := SearchFlightsWithClient(WithGoogleGrant(savingsAsked()), client, "HEL", "NRT", "2026-06-15", SearchOptions{}); err != nil {
		t.Fatal(err)
	}
	if passes.Load() == 0 {
		t.Fatal("the savings pass did not run, so the test checks nothing")
	}
	if got := pages.Load(); got != 1 {
		t.Fatalf("the same page was requested %d times, want 1", got)
	}
}

// A round trip asks its one native page, nothing more.
func TestRoundTripSendsOnePageCounted(t *testing.T) {
	rt := roundTripTestServer(t)
	t.Cleanup(rt.Close)
	var pages atomic.Int32
	count := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/travel/flights" {
			pages.Add(1)
		}
		rt.Config.Handler.ServeHTTP(rw, r)
	}))
	t.Cleanup(count.Close)
	client := batchexec.NewTestClient(count.URL)
	passes := nestedSearches(t, client, [2]string{"HEL", "NRT"}, [2]string{"TKU", "NRT"})
	if _, err := SearchFlightsWithClient(WithGoogleGrant(savingsAsked()), client, "HEL", "NRT", "2026-06-15", SearchOptions{ReturnDate: "2026-06-22"}); err != nil {
		t.Fatal(err)
	}
	if passes.Load() == 0 {
		t.Fatal("the savings pass did not run, so the test checks nothing")
	}
	if got := pages.Load(); got != 1 {
		t.Fatalf("one round trip sent %d Google pages, want 1", got)
	}
}

// A date sweep's days ask Google nothing.
func TestDateSweepSendsNoPage(t *testing.T) {
	client, pages := pageCounter(t, oneWayPage(t))
	sweep := withDateSweep(WithGoogleGrant(t.Context()))
	for _, day := range []string{"2026-06-15", "2026-06-16", "2026-06-17"} {
		_, _ = SearchFlightsWithClient(sweep, client, "HEL", "NRT", day, SearchOptions{NoHacks: true})
	}
	if got := pages.Load(); got != 0 {
		t.Fatalf("a date sweep sent %d Google pages, want 0", got)
	}
}

// A refused first page spends the search's one page: nothing is asked again.
func TestARefusalSpendsThePage(t *testing.T) {
	var pages atomic.Int32
	refuse := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/travel/flights" {
			pages.Add(1)
		}
		http.Redirect(rw, r, "https://www.google.com/sorry/index", http.StatusFound)
	}))
	t.Cleanup(refuse.Close)
	client := batchexec.NewTestClient(refuse.URL)
	nestedSearches(t, client, [2]string{"HEL", "NRT"}, [2]string{"TKU", "NRT"})
	_, _ = SearchFlightsWithClient(WithGoogleGrant(savingsAsked()), client, "HEL", "NRT", "2026-06-15", SearchOptions{})
	if got := pages.Load(); got != 1 {
		t.Fatalf("a refused search sent %d Google pages, want 1", got)
	}
}

// Book-direct re-pricing priced every segment on Google, which a search can
// no longer ask (MIK-11488 RT.7). Switched on, it says up front it did not
// run: skipped, no retry hint, completeness untouched.
func TestCrossShopSaysUpFrontItDidNotRun(t *testing.T) {
	t.Setenv("TRVL_CROSSSHOP_ENRICH", "1")
	stub, sent := pageCounter(t, oneWayPage(t))
	noSavings := SearchOptions{NoHacks: true}
	action := WithGoogleGrant(t.Context())
	out, err := SearchFlightsWithClient(action, stub, "HEL", "NRT", "2026-06-15", noSavings)
	if err != nil {
		t.Fatal(err)
	}
	var xshop *models.ProviderStatus
	for i, st := range out.ProviderStatuses {
		if st.ID == crossShopProviderID {
			xshop = &out.ProviderStatuses[i]
		}
	}
	if xshop == nil || xshop.Status != models.StatusSkipped || xshop.Error != crossShopNotRunNote || xshop.FixHint != "" {
		t.Fatalf("cross-shop status %+v; want skipped with %q and no hint", xshop, crossShopNotRunNote)
	}
	if n := sent.Load(); n != 1 {
		t.Fatalf("Google pages sent: %d, want 1", n)
	}
}

// A search whose savings pass ran says Google was not asked for the
// alternatives, in the "Not covered by this search" lines, without changing
// the completeness count. With the pass off, no such line.
func TestSavingsPassSaysGoogleWasNotAskedForAlternatives(t *testing.T) {
	client, _ := pageCounter(t, oneWayPage(t))
	passes := nestedSearches(t, client, [2]string{"TKU", "NRT"})
	res, err := SearchFlightsWithClient(WithGoogleGrant(savingsAsked()), client, "HEL", "NRT", "2026-06-15", SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if passes.Load() == 0 {
		t.Fatal("the savings pass did not run, so the test checks nothing")
	}
	want := "Alternatives: " + alternativesNotAskedNote
	if lines := models.ProviderNoteLines(res.ProviderStatuses); !strings.Contains(lines, want) {
		t.Fatalf("note lines %q do not contain %q", lines, want)
	}
	before := res.Completeness
	if got := models.ComputeCompleteness(res.ProviderStatuses); got.Queried != before.Queried || got.State != before.State {
		t.Fatalf("the disclosure changed completeness: %+v, want %+v", got, before)
	}
	off, _ := SearchFlightsWithClient(WithGoogleGrant(savingsAsked()), client, "HEL", "NRT", "2026-06-16", SearchOptions{NoHacks: true})
	if lines := models.ProviderNoteLines(off.ProviderStatuses); strings.Contains(lines, "Alternatives") {
		t.Fatalf("no savings pass, yet the note lines say %q", lines)
	}
}
