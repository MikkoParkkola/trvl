package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// A round-trip search does not seed the one-way price a watch link compares.
func TestMIK11533_RoundTripSearchDoesNotSeedTheOneWayWatch(t *testing.T) {
	s := NewServer()
	s.recordSearchFromArgs(
		map[string]any{"origin": "HEL", "destination": "BCN", "departure_date": "2026-06-15", "return_date": "2026-06-22"},
		map[string]any{"flights": []any{map[string]any{"price": 500.0, "currency": "EUR"}}},
	)
	if got, ok := s.priceCache.get(watchCacheKey("", "HEL", "BCN", "2026-06-15", "EUR")); ok {
		t.Errorf("round trip seeded the one-way watch price with %v", got)
	}
}

// The watch baseline is one row's amount in that row's currency, and a row with
// no currency is not a baseline.
func TestMIK11533_WatchBaselineTakesAmountAndCurrencyFromOneRow(t *testing.T) {
	best, currency := extractBestFlightPrice(map[string]interface{}{"flights": []interface{}{
		map[string]interface{}{"price": 300.0, "currency": "EUR"},
		map[string]interface{}{"price": 100.0},
	}})
	if best != 300 || currency != "EUR" {
		t.Errorf("baseline = %v %q, want 300 EUR: the 100 has no currency", best, currency)
	}
}

// fakeWatch answers the next legacy watch searches with rows, in turn.
func fakeWatch(t *testing.T, answers ...[]models.FlightResult) {
	t.Helper()
	saved := watchSearch
	t.Cleanup(func() { watchSearch = saved })
	watchSearch = func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		rows := answers[0]
		answers = answers[1:]
		return &models.FlightSearchResult{Success: true, Count: len(rows), Flights: rows}, nil
	}
}

func readLegacyWatch(t *testing.T, s *Server) string {
	t.Helper()
	got, err := s.readWatchResource("", "trvl://watch/HEL-BCN-2026-06-15")
	if err != nil || len(got.Contents) != 1 {
		t.Fatalf("read = %+v, %v", got, err)
	}
	return got.Contents[0].Text
}

// A legacy watch check compares like with like: a first check per currency,
// then a move against the first price in that currency. A zero first row is no
// price.
func TestMIK11533_LegacyWatchCheckComparesPerCurrency(t *testing.T) {
	s := NewServer()
	fakeWatch(t,
		[]models.FlightResult{{Price: 0, Currency: "EUR"}, {Price: 100, Currency: "EUR"}},
		[]models.FlightResult{{Price: 120, Currency: "USD"}},
		[]models.FlightResult{{Price: 90, Currency: "EUR"}},
	)
	for i, want := range []string{"EUR100 (first check)", "USD120 (first check)", "EUR90 (down 10 from previous EUR100)"} {
		if got := readLegacyWatch(t, s); !strings.Contains(got, want) {
			t.Errorf("check %d = %q, want %q", i+1, got, want)
		}
	}
}

// With no priced row, the check says so and keeps no price.
func TestMIK11533_LegacyWatchCheckWithNoPricedFare(t *testing.T) {
	s := NewServer()
	fakeWatch(t, []models.FlightResult{{Price: 0, Currency: "EUR"}})
	if got := readLegacyWatch(t, s); !strings.Contains(got, "No priced fare") {
		t.Errorf("check = %q, want a no-priced-fare answer", got)
	}
	if v, ok := s.priceCache.get(watchCacheKey("", "HEL", "BCN", "2026-06-15", "EUR")); ok {
		t.Errorf("a zero fare was kept as the price: %v", v)
	}
}

// A fare with no currency is no watch price either: the reader skips it, and
// with only such fares it keeps nothing.
func TestMIK11533_LegacyWatchCheckNeedsACurrency(t *testing.T) {
	s := NewServer()
	fakeWatch(t,
		[]models.FlightResult{{Price: 50}, {Price: 100, Currency: "EUR"}},
		[]models.FlightResult{{Price: 40}},
	)
	if got := readLegacyWatch(t, s); !strings.Contains(got, "EUR100 (first check)") {
		t.Errorf("check 1 = %q, want EUR100: the 50 names no currency", got)
	}
	if got := readLegacyWatch(t, s); !strings.Contains(got, "No priced fare") {
		t.Errorf("check 2 = %q, want a no-priced-fare answer", got)
	}
	if v, ok := s.priceCache.get(watchCacheKey("", "HEL", "BCN", "2026-06-15", "")); ok {
		t.Errorf("a fare with no currency was kept: %v", v)
	}
}
