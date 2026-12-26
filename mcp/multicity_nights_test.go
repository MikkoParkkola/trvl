package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/trip"
)

// MIK-11661: nights reach the search as a list or as text, and wrong ones are
// refused in words before any search.
func TestOptimizeMultiCityRefusesWrongNights(t *testing.T) {
	for want, nights := range map[string]any{
		"one number for each of the 2 cities": []any{float64(3)},
		"add up to 5, but there are 7 nights": "3,2",
		"give one whole number per city":      "three",
	} {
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
