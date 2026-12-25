package flights

import (
	"testing"
)

// TestBuildKiwiSearchArgs_AdvancedOptions verifies trvl passes Kiwi's advanced
// search options (round-trip + flexible date ranges) — previously ignored.
// MIK-4956.XSHOP.1.
func TestBuildKiwiSearchArgs_AdvancedOptions(t *testing.T) {
	// One-way, exact dates: no returnDate / flex keys present.
	base := buildKiwiSearchArgs("HEL", "CDG", "15/06/2026", "EUR", SearchOptions{Adults: 1})
	if _, ok := base["returnDate"]; ok {
		t.Error("one-way search should not set returnDate")
	}
	if _, ok := base["departureDateFlexDays"]; ok {
		t.Error("exact-date search should not set departureDateFlexDays")
	}
	if base["flyFrom"] != "HEL" || base["currency"] != "EUR" {
		t.Errorf("base args wrong: %v", base)
	}

	// Names Kiwi no longer knows are ignored: two people would get one fare.
	two := buildKiwiSearchArgs("HEL", "CDG", "15/06/2026", "SEK", SearchOptions{Adults: 2})
	if two["adults"] != 2 || two["currency"] != "SEK" {
		t.Errorf("adults and currency = %v, %v; want 2, SEK", two["adults"], two["currency"])
	}
	if base["adults"] != 1 || buildKiwiSearchArgs("HEL", "CDG", "15/06/2026", "EUR", SearchOptions{})["adults"] != 1 {
		t.Error("a search for nobody in particular is for one adult")
	}

	// Round-trip with flexible dates.
	rt := buildKiwiSearchArgs("HEL", "CDG", "15/06/2026", "EUR", SearchOptions{
		Adults:            1,
		ReturnDate:        "2026-06-22",
		DepartureFlexDays: 2,
		ReturnFlexDays:    5, // clamps to 3
	})
	if rt["returnDate"] != "22/06/2026" {
		t.Errorf("returnDate = %v, want 22/06/2026", rt["returnDate"])
	}
	if rt["departureDateFlexDays"] != 2 {
		t.Errorf("departureDateFlexDays = %v, want 2", rt["departureDateFlexDays"])
	}
	if rt["returnDateFlexDays"] != 3 {
		t.Errorf("returnDateFlexDays = %v, want 3 (clamped)", rt["returnDateFlexDays"])
	}

	// Return flex without a return date must be ignored (no one-way flex-return).
	noRet := buildKiwiSearchArgs("HEL", "CDG", "15/06/2026", "EUR", SearchOptions{Adults: 1, ReturnFlexDays: 3})
	if _, ok := noRet["returnDateFlexDays"]; ok {
		t.Error("returnDateFlexDays set without a returnDate")
	}
}

func TestClampFlexDays(t *testing.T) {
	for in, want := range map[int]int{-5: 0, 0: 0, 2: 2, 3: 3, 9: 3} {
		if got := clampFlexDays(in); got != want {
			t.Errorf("clampFlexDays(%d) = %d, want %d", in, got, want)
		}
	}
}
