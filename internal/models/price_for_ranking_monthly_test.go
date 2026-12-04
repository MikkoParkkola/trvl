package models

import "testing"

// A monthly rental in a month-long hotel list ranks by its per-night key;
// every other row ranks as before (#802).
func TestPriceForRankingPrefersPerNightKey(t *testing.T) {
	if got := (HotelResult{Price: 1200, ComparablePrice: 1100, PerNightKey: 36.16}).PriceForRanking(); got != 36.16 {
		t.Fatalf("got %v, want the per-night key 36.16", got)
	}
	if got := (HotelResult{Price: 120, ComparablePrice: 110}).PriceForRanking(); got != 110 {
		t.Fatalf("got %v, want ComparablePrice 110", got)
	}
	if got := (HotelResult{Price: 120}).PriceForRanking(); got != 120 {
		t.Fatalf("got %v, want Price 120", got)
	}
}
