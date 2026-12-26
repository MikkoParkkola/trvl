package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/watch"
)

// MIK-10963: the flights command files a round-trip fare under the round-trip
// series and a multi-airport search under nothing.
func TestSearchPriceFeed_FilesByTripShape(t *testing.T) {
	home := t.TempDir()
	setTestHome(t, home)
	out := time.Now().UTC().AddDate(0, 2, 0).Format("2006-01-02")
	back := time.Now().UTC().AddDate(0, 2, 7).Format("2006-01-02")
	res := &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 420, Currency: "EUR"}}}
	store := watch.NewStore(filepath.Join(home, ".trvl"))
	count := func(key string) int {
		t.Helper()
		if err := store.Load(); err != nil {
			t.Fatal(err)
		}
		return len(store.RoutePrices(key, "EUR"))
	}

	if _, ok := searchPriceFeed([]string{"HEL"}, []string{"LIS"}, out, back, 1, res, time.Now()); !ok {
		t.Fatal("single-route round trip was not logged")
	}
	if n := count(watch.FlightRouteKey("HEL", "LIS", out, back, 1)); n != 1 {
		t.Fatalf("round-trip series has %d points, want 1", n)
	}
	if n := count(watch.FlightRouteKey("HEL", "LIS", out, "", 1)); n != 0 {
		t.Fatalf("one-way series has %d points after a round trip, want 0", n)
	}

	if _, ok := searchPriceFeed([]string{"HEL", "TLL"}, []string{"LIS"}, out, "", 1, res, time.Now()); ok {
		t.Fatal("multi-airport search was logged")
	}
	if _, ok := searchPriceFeed([]string{"HEL"}, []string{"LIS"}, out, "", 1, res, time.Now()); !ok {
		t.Fatal("single-route one-way search was not logged")
	}
	if n := count(watch.FlightRouteKey("HEL", "LIS", out, "", 1)); n != 1 {
		t.Fatalf("one-way series has %d points, want 1 (only the single-route search)", n)
	}
}
