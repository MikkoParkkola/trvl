package trip

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// One multi-city optimisation is one user action, and the whole action sends
// exactly one Google page, the one for home to the first city (MIK-11488
// RT.7). Every leg goes through the production page gate against one
// recording stub, and the first leg waits for the others (primaryWaits), so a
// second grant shows up as a second request and a leg that wrongly shares the
// grant shows up as a request for another route.
func TestMultiCitySendsExactlyOneGooglePage(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		mu.Unlock()
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer stub.Close()
	google := batchexec.NewTestClient(stub.URL)
	cities := []string{"BCN", "ROM", "AMS"}
	order := newPrimaryWaits("HEL", cities)

	before := searchLeg
	t.Cleanup(func() { searchLeg = before })
	searchLeg = func(ctx context.Context, _ *batchexec.Client, from, to, day string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		order.around(ctx, from, to, func() { _, _ = flights.SearchGooglePage(ctx, google, from, to, day, flights.SearchOptions{}) })
		fare := models.FlightResult{Price: 100, Currency: "EUR"}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	}
	if _, err := OptimizeMultiCity(t.Context(), "HEL", cities, MultiCityOptions{DepartDate: "2026-07-01"}); err != nil {
		t.Fatal(err)
	}
	if order.timedOut {
		t.Fatal("the first leg waited 5 s for the other legs")
	}
	want, err := url.Parse(flights.GooglePageURL("HEL", "BCN", "2026-07-01", flights.SearchOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 || queries[0] != want.RawQuery {
		t.Fatalf("%d Google pages for one multi-city action (%v), want exactly 1, for HEL-BCN (%s)", len(queries), queries, want.RawQuery)
	}
}
