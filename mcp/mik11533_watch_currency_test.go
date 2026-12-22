package mcp

import "testing"

// The price a watch compares is kept per currency: a later check that answers in
// another currency does not overwrite, or get compared with, the first one's
// number.
func TestMIK11533_WatchPricesAreKeptPerCurrency(t *testing.T) {
	s := NewServer()
	record := func(currency string, price float64) {
		s.recordSearchFromArgs(
			map[string]any{"origin": "HEL", "destination": "BCN", "departure_date": "2026-06-15"},
			map[string]any{"flights": []any{map[string]any{"price": price, "currency": currency}}},
		)
	}
	record("EUR", 350)
	record("USD", 100)

	if got, ok := s.priceCache.get(watchCacheKey("", "HEL", "BCN", "2026-06-15", "EUR")); !ok || got != 350 {
		t.Errorf("EUR price = %v (found %v), want 350 kept after a USD check", got, ok)
	}
	if got, ok := s.priceCache.get(watchCacheKey("", "HEL", "BCN", "2026-06-15", "USD")); !ok || got != 100 {
		t.Errorf("USD price = %v (found %v), want 100", got, ok)
	}
}
