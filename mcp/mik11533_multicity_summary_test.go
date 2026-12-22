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
