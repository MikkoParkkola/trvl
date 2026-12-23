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

// recordWatchSearch records a one-way HEL-BCN search with extra arguments and
// a 400 EUR fare, and reports whether it seeded the watch price.
func recordWatchSearch(extra map[string]any) bool {
	s := NewServer()
	args := map[string]any{"origin": "HEL", "destination": "BCN", "departure_date": "2026-06-15"}
	for k, v := range extra {
		args[k] = v
	}
	s.recordSearchFromArgs(args, map[string]any{"flights": []any{map[string]any{"price": 400.0, "currency": "EUR"}}})
	_, ok := s.priceCache.get(watchCacheKey("", "HEL", "BCN", "2026-06-15", "EUR"))
	return ok
}

// The watch link checks with no filters, so only a search with none seeds its
// price: a business-class or two-bag fare is no baseline for it.
func TestMIK11533_FilteredSearchDoesNotSeedTheWatch(t *testing.T) {
	for _, c := range []struct {
		extra map[string]any
		seeds bool
	}{
		{map[string]any{"cabin_class": "business"}, false},
		{map[string]any{"checked_bags": 2.0}, false},
		{map[string]any{"max_price": 300.0}, false},
		{map[string]any{"sort_by": "cheapest"}, true},
		{map[string]any{"cabin_class": "economy"}, true},
		{map[string]any{"adults": 1.0}, true},
		{map[string]any{"travelers": 1.0}, true},
		{map[string]any{"passengers": 2.0}, false},
		{map[string]any{"seat_preference": "window"}, true},
	} {
		if got := recordWatchSearch(c.extra); got != c.seeds {
			t.Errorf("%v: seeded = %v, want %v", c.extra, got, c.seeds)
		}
	}
}

// A check whose fares were all listed apart says none is comparable, not that
// there are no flights.
func TestMIK11533_LegacyWatchSaysFaresWereNotComparable(t *testing.T) {
	saved := watchSearch
	t.Cleanup(func() { watchSearch = saved })
	watchSearch = func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, UnrankedFares: []models.FlightResult{{Price: 80, Currency: "USD"}}}, nil
	}
	if got := readLegacyWatch(t, NewServer()); !strings.Contains(got, "none is comparable") {
		t.Errorf("check = %q, want fares found but none comparable", got)
	}
}

// A round-trip search's watch link, in the reply and in the resource list,
// says it checks the one-way outbound fare.
func TestMIK11533_RoundTripWatchLinkSaysItIsOneWay(t *testing.T) {
	s := NewServer()
	trip := map[string]any{"origin": "HEL", "destination": "BCN", "departure_date": "2026-06-15", "return_date": "2026-06-22"}
	var descriptions []string
	for _, c := range s.addResourceLinks(nil, trip) {
		if strings.HasPrefix(c.URI, "trvl://watch/") {
			descriptions = append(descriptions, c.Description)
		}
	}
	s.recordSearchFromArgs(trip, map[string]any{"flights": []any{map[string]any{"price": 500.0, "currency": "EUR"}}})
	for _, r := range s.listResources() {
		if strings.HasPrefix(r.URI, "trvl://watch/HEL-BCN") {
			descriptions = append(descriptions, r.Description)
		}
	}
	if len(descriptions) != 2 {
		t.Fatalf("watch links = %v, want one in the reply and one listed", descriptions)
	}
	for _, d := range descriptions {
		if !strings.Contains(d, "one-way outbound") {
			t.Errorf("description = %q, want it to say it checks the one-way outbound fare", d)
		}
	}
}

// One description for every legacy watch link: it checks the one-way fare, so
// a link first listed by a one-way search does not hide that from a later
// round-trip search with the same link.
func TestMIK11533_EveryLegacyWatchLinkSaysItIsOneWay(t *testing.T) {
	s := NewServer()
	for _, c := range s.addResourceLinks(nil, map[string]any{"origin": "HEL", "destination": "BCN", "departure_date": "2026-06-15"}) {
		if strings.HasPrefix(c.URI, "trvl://watch/") && !strings.Contains(c.Description, "one-way outbound") {
			t.Errorf("one-way search link description = %q, want the one-way wording", c.Description)
		}
	}
}
