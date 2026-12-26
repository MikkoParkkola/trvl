package pricefeed

import (
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/watch"
)

// MIK-10963: a round-trip search must log into, and be positioned against,
// its own series, never the one-way series for its outbound date.
func TestFlightRoundTripUsesItsOwnSeries(t *testing.T) {
	store, err := watch.DefaultStore()
	if err != nil || store.Load() != nil {
		t.Fatalf("store: %v", err)
	}
	oneWay := watch.FlightRouteKey("OSL", "BCN", "2027-03-01", "", 1)
	roundTrip := watch.FlightRouteKey("OSL", "BCN", "2027-03-01", "2027-03-08", 1)
	for i := 0; i < 10; i++ {
		if err := store.RecordObservation(oneWay, float64(100+10*i), "EUR"); err != nil {
			t.Fatal(err)
		}
		if err := store.RecordObservation(roundTrip, float64(300+10*i), "EUR"); err != nil {
			t.Fatal(err)
		}
	}

	// A Store caches history after its first read; reload before every count
	// so writes made through pricefeed's own Store handle are visible.
	count := func(key string) int {
		t.Helper()
		if err := store.Load(); err != nil {
			t.Fatal(err)
		}
		return len(store.RoutePrices(key, "EUR"))
	}

	res := &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{Price: 400, Currency: "EUR"}}}
	out := Flight("OSL", "BCN", "2027-03-01", "2027-03-08", 1, res, time.Now())
	if out.Position == nil || out.Position.Observations != 11 || out.Position.Low != 300 {
		t.Fatalf("round-trip position = %+v, want 11 observations (10 seeded + this search) with low 300", out.Position)
	}
	if n := count(oneWay); n != 10 {
		t.Fatalf("one-way series has %d points, want 10 (round trip must not land there)", n)
	}

	other := watch.FlightRouteKey("OSL", "BCN", "2027-03-01", "2027-03-10", 1)
	_ = Flight("OSL", "BCN", "2027-03-01", "2027-03-10", 1, res, time.Now())
	if n := count(other); n != 1 {
		t.Fatalf("different-return series has %d points, want 1", n)
	}
	if n := count(roundTrip); n != 11 {
		t.Fatalf("first round-trip series has %d points, want 11", n)
	}

	// MIK-11941: a fare for two is a total. It starts its own series and never
	// enters, or is positioned against, the one-adult series.
	two := Flight("OSL", "BCN", "2027-03-01", "2027-03-08", 2, res, time.Now())
	if two.Position == nil || two.Position.Observations != 1 {
		t.Errorf("position for two adults = %+v, want 1 observation (its own search)", two.Position)
	}
	if n := count(roundTrip); n != 11 {
		t.Errorf("one-adult series has %d points after a search for two, want 11", n)
	}
}
