package mcp

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/watch"
)

// MIK-10963: search_flights must log a round trip under its own history key,
// and a multi-airport search must log nothing (its cheapest fare may belong to
// any of the listed airports).
func TestSearchFlights_HistoryKeyFollowsTheSearch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	orig := dispatchFlightSearchFunc
	t.Cleanup(func() { dispatchFlightSearchFunc = orig })
	dispatchFlightSearchFunc = func(context.Context, map[string]any, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 420, Currency: "EUR"}}}, nil
	}
	out := time.Now().AddDate(0, 2, 0).Format("2006-01-02")
	back := time.Now().AddDate(0, 2, 7).Format("2006-01-02")
	store := watch.NewStore(filepath.Join(home, ".trvl"))
	count := func(key string) int {
		t.Helper()
		if err := store.Load(); err != nil {
			t.Fatal(err)
		}
		return len(store.RoutePrices(key, "EUR"))
	}

	search := func(origin, dest, ret string) {
		t.Helper()
		args := map[string]any{"origin": origin, "destination": dest, "departure_date": out}
		if ret != "" {
			args["return_date"] = ret
		}
		if _, _, err := handleSearchFlights(context.Background(), args, nil, nil, nil); err != nil {
			t.Fatalf("search %s-%s: %v", origin, dest, err)
		}
	}

	search("HEL", "LIS", back)
	if n := count(watch.FlightRouteKey("HEL", "LIS", out, back, 1)); n != 1 {
		t.Fatalf("round-trip series has %d points, want 1", n)
	}
	if n := count(watch.FlightRouteKey("HEL", "LIS", out, "", 1)); n != 0 {
		t.Fatalf("one-way series has %d points after a round-trip search, want 0", n)
	}

	search("HEL,TLL", "LIS", "")
	if n := count(watch.FlightRouteKey("HEL", "LIS", out, "", 1)); n != 0 {
		t.Fatalf("multi-airport search logged %d points under HEL-LIS, want 0", n)
	}
	search("HEL", "LIS,OPO", "")
	if n := count(watch.FlightRouteKey("HEL", "LIS", out, "", 1)); n != 0 {
		t.Fatalf("multi-destination search logged %d points under HEL-LIS, want 0", n)
	}
	search("HEL", "LIS", "")
	if n := count(watch.FlightRouteKey("HEL", "LIS", out, "", 1)); n != 1 {
		t.Fatalf("single-airport one-way search logged %d points, want 1", n)
	}
}
