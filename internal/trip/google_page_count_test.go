package trip

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// One multi-city optimisation is one user action, and the whole action sends
// exactly one Google page (MIK-11488 RT.7, review improvement of #1046). Every
// leg the optimiser prices goes through the production page gate against one
// counting stub, so a second grant or an unmarked leg anywhere in the call
// tree shows up as a second request.
func TestMultiCitySendsExactlyOneGooglePage(t *testing.T) {
	var pages atomic.Int32
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		pages.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer stub.Close()
	google := batchexec.NewTestClient(stub.URL)

	before := searchLeg
	t.Cleanup(func() { searchLeg = before })
	searchLeg = func(ctx context.Context, _ *batchexec.Client, from, to, day string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		_, _ = flights.SearchGooglePage(ctx, google, from, to, day, flights.SearchOptions{})
		fare := models.FlightResult{Price: 100, Currency: "EUR"}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	}
	if _, err := OptimizeMultiCity(t.Context(), "HEL", []string{"BCN", "ROM", "AMS"}, MultiCityOptions{DepartDate: "2026-07-01"}); err != nil {
		t.Fatal(err)
	}
	if got := pages.Load(); got != 1 {
		t.Fatalf("%d Google pages for one multi-city action, want exactly 1", got)
	}
}
