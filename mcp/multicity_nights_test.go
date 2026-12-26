package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/trip"
)

// MIK-11661: nights reach the search as a list or as text, and wrong ones are
// refused in words before any search.
func TestOptimizeMultiCityRefusesWrongNights(t *testing.T) {
	const notNumbers = "give one whole number per city"
	for _, tc := range []struct {
		nights any
		want   string
	}{
		{[]any{float64(3)}, "one number for each of the 2 cities"},
		{"3,2", "add up to 5, but there are 7 nights"},
		{"three", notNumbers},
		{"3,two,4", notNumbers},
		{[]any{"three", "four"}, notNumbers},
		{[]any{3.5, 3.5}, notNumbers},
		{map[string]any{"BCN": float64(4)}, notNumbers},
		{float64(4), notNumbers},
	} {
		nights, want := tc.nights, tc.want
		_, _, err := handleOptimizeMultiCity(t.Context(), map[string]any{
			"home_airport": "HEL", "cities": "BCN,PRG", "depart_date": "2027-07-01", "return_date": "2027-07-08", "nights": nights,
		}, nil, nil, nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("nights %v: error %v, want %q", nights, err, want)
		}
	}
}

func TestMultiCitySummaryPassesTheNotesOn(t *testing.T) {
	r := &trip.MultiCityResult{Success: true, HomeAirport: "HEL", Currency: "EUR", Notes: []string{"Nights spread evenly: 4 in BCN, 3 in PRG."}}
	if got := multiCitySummary(r); !strings.Contains(got, r.Notes[0]) {
		t.Errorf("summary %q leaves out the note", got)
	}
}
