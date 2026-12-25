package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/trip"
)

// The text summary an assistant reads first names each leg with the date it
// was priced for.
func TestMIK11533_MultiCitySummaryNamesLegDates(t *testing.T) {
	got := multiCitySummary(&trip.MultiCityResult{
		Success: true, HomeAirport: "HEL", OptimalOrder: []string{"BCN"},
		Segments: []trip.Segment{
			{From: "HEL", To: "BCN", Date: "2027-07-01", Price: 90, Currency: "EUR"},
			{From: "BCN", To: "HEL", Date: "2027-07-21", Price: 80, Currency: "EUR"},
		},
		TotalCost: 170, Currency: "EUR",
	})
	for _, want := range []string{"HEL->BCN on 2027-07-01 (EUR 90)", "BCN->HEL on 2027-07-21 (EUR 80)"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary = %q, want %q", got, want)
		}
	}
}

// When some legs had no price, the summary calls the route the best among the
// priced ones and names those legs.
func TestMIK11533_MultiCitySummarySaysCoverageIsPartial(t *testing.T) {
	got := multiCitySummary(&trip.MultiCityResult{
		Success: true, HomeAirport: "HEL", OptimalOrder: []string{"BCN", "ROM"}, TotalCost: 300, Currency: "EUR",
		UnpricedLegs: []string{"BCN->ROM (search failed)"},
	})
	if !strings.Contains(got, "best among priced routes") || !strings.Contains(got, "BCN->ROM (search failed)") {
		t.Errorf("summary = %q, want it to say best among priced routes and name BCN->ROM", got)
	}
}

// One search asks Google for one leg, so the summary names the legs whose
// price could still fall, and says nothing when Google answered for all.
func TestMultiCitySummaryNamesTheLegsGoogleWasNotAskedFor(t *testing.T) {
	result := &trip.MultiCityResult{
		Success: true, HomeAirport: "HEL", OptimalOrder: []string{"BCN"}, TotalCost: 170, Currency: "EUR",
		GoogleNotAsked: []string{"BCN->HEL"},
	}
	const note = "No Google Flights fare yet for: "
	if got := multiCitySummary(result); !strings.Contains(got, note+"BCN->HEL;") {
		t.Errorf("summary = %q, want it to name BCN->HEL", got)
	}
	result.GoogleNotAsked = nil
	if got := multiCitySummary(result); strings.Contains(got, note) {
		t.Errorf("summary = %q, want no Google note", got)
	}
}
