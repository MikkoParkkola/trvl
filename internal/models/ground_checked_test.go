package models

import "testing"

// TestPriceCheckedNote pins the suffix every estimated price with a provider
// check time shows: the check date, or nothing without a readable time.
func TestPriceCheckedNote(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-22T10:00:00+07:00": ", checked 2026-12-22",
		"":                          "",
		"yesterday":                 "",
	} {
		if got := (GroundRoute{PriceCheckedAt: in}).PriceCheckedNote(); got != want {
			t.Errorf("PriceCheckedNote(%q) = %q, want %q", in, got, want)
		}
	}
}
