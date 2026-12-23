package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// P4, served 2026-12-22T23:50Z for AMS,RTM to BCN,GRO one way asked in EUR,
// is the fixture: one typed list sends exactly one page, that page names the
// typed airports except the city code, no pair search may ask Google itself,
// and each pair gets its own share: AMS-BCN 9 fares and RTM-BCN 1, all in EUR,
// the GRO pairs the no-row note, the LON pairs the city-code note.
func TestATypedListSendsOneListPage(t *testing.T) {
	fixture, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_rtm_bcn_gro.html")
	if err != nil {
		t.Fatal(err)
	}
	var sent atomic.Int32
	var gotQuery atomic.Value
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		gotQuery.Store(r.URL.RawQuery)
		_, _ = w.Write(fixture)
	}))
	defer stub.Close()
	before := listPageClient
	listPageClient = func() *batchexec.Client { return batchexec.NewTestClient(stub.URL) }
	defer func() { listPageClient = before }()

	var mu sync.Mutex
	got := map[string]string{}
	perPair := func(ctx context.Context, from, to, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		defer mu.Unlock()
		if googleEligible(ctx) {
			t.Errorf("pair %s-%s could ask Google on its own", from, to)
		}
		res, ok, err := listPageFor(ctx, from, to, date, opts.ReturnDate)
		switch {
		case !ok:
			got[from+"-"+to] = "none"
		case err != nil:
			got[from+"-"+to] = err.Error()
		default:
			cur := map[string]bool{}
			for _, f := range res.Flights {
				cur[f.Currency] = true
			}
			got[from+"-"+to] = strings.Repeat("x", res.Count) + map[bool]string{true: " EUR"}[len(cur) == 1 && cur["EUR"]]
		}
		return &models.FlightSearchResult{Success: true}, nil
	}
	_, _ = SearchAirportList(WithGoogleGrant(t.Context()), []string{"AMS", "RTM", "LON"}, []string{"BCN", "GRO"}, "2027-02-10",
		SearchOptions{Currency: "EUR", SearchOverride: perPair})

	if sent.Load() != 1 {
		t.Fatalf("%d pages sent, want exactly 1", sent.Load())
	}
	wantURL := GoogleListPageURL([]string{"AMS", "RTM"}, []string{"BCN", "GRO"}, "2027-02-10", SearchOptions{Currency: "EUR", Adults: 1})
	if !strings.HasSuffix(wantURL, "?"+gotQuery.Load().(string)) {
		t.Fatalf("page query %v, want the one of %s", gotQuery.Load(), wantURL)
	}
	cityNote := "not asked on Google's list page: LON is a city code; search it alone to ask Google"
	want := map[string]string{
		"AMS-BCN": "xxxxxxxxx EUR", "RTM-BCN": "x EUR",
		"AMS-GRO": errNoListRow.Error(), "RTM-GRO": errNoListRow.Error(),
		"LON-BCN": cityNote, "LON-GRO": cityNote,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: %q, want %q", k, got[k], w)
		}
	}
}
