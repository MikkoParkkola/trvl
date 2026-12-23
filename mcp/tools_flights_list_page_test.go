package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488 M1: search_flights with airports typed as a list goes through the
// list search. One tool call sends exactly one Google page, and that page
// names every typed airport except the city code (LON); every pair is still
// searched by the other sources. Offline: the page is the saved P4 page,
// served by a local stub.
func TestFlightToolSendsOneListPageForATypedList(t *testing.T) {
	fixture, err := os.ReadFile("../internal/batchexec/testdata/google_flights_page_ams_rtm_bcn_gro.html")
	if err != nil {
		t.Fatal(err)
	}
	var pages atomic.Int32
	var tfs atomic.Value
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages.Add(1)
		tfs.Store(r.URL.Query().Get("tfs"))
		_, _ = w.Write(fixture)
	}))
	defer stub.Close()
	defer flights.SetListPageClientForTest(batchexec.NewTestClient(stub.URL))()

	var mu sync.Mutex
	var pairs []string
	perPair := func(_ context.Context, from, to, _ string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		defer mu.Unlock()
		pairs = append(pairs, from+"-"+to)
		return &models.FlightSearchResult{Success: true}, nil
	}
	_, _ = dispatchFlightSearch(t.Context(), map[string]any{}, "AMS,RTM,LON", "BCN,GRO", "2027-02-10",
		flights.SearchOptions{Currency: "EUR", SearchOverride: perPair})

	if pages.Load() != 1 {
		t.Fatalf("%d Google pages for one tool call, want exactly 1", pages.Load())
	}
	want, _ := url.Parse(flights.GoogleListPageURL([]string{"AMS", "RTM"}, []string{"BCN", "GRO"}, "2027-02-10", flights.SearchOptions{Currency: "EUR", Adults: 1}))
	if got := tfs.Load(); got != want.Query().Get("tfs") {
		t.Fatalf("page tfs %v, want the AMS,RTM to BCN,GRO list without LON", got)
	}
	sort.Strings(pairs)
	if got := strings.Join(pairs, " "); got != "AMS-BCN AMS-GRO LON-BCN LON-GRO RTM-BCN RTM-GRO" {
		t.Fatalf("pairs searched %q, want all six", got)
	}
}
