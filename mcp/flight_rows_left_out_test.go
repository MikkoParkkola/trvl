package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// An empty table still names the rows left out: "no flights" alone would
// hide that every fare was left out.
func TestEmptyFlightSummaryNamesRowsLeftOut(t *testing.T) {
	res := &models.FlightSearchResult{Success: true,
		ProviderStatuses: []models.ProviderStatus{{ID: "roundtrip_composer", Name: "Round-trip composer", Status: models.StatusOK,
			FixHintCode: models.FixHintRowsLeftOut, FixHint: "12 of 12 Google round-trip rows left out of the result"}}}
	if s := flightSummary(res, "AMS", "BCN"); !strings.Contains(s, "12 of 12 Google round-trip rows left out") {
		t.Fatalf("empty summary %q does not name the rows left out", s)
	}
}

// MIK-11488 RT.2: Google round-trip rows the result leaves out are named in
// the text an agent reads, not only in the structured status.
func TestFlightSummaryNamesRowsLeftOut(t *testing.T) {
	res := &models.FlightSearchResult{Success: true, Count: 1,
		Flights: []models.FlightResult{{Price: 171, Currency: "USD", Provider: "skiplagged"}},
		ProviderStatuses: []models.ProviderStatus{{ID: "native_roundtrip:google_flights", Name: "Google Flights (native round-trip)", Status: models.StatusOK,
			FixHintCode: models.FixHintRowsLeftOut, FixHint: "12 of 12 Google round-trip rows left out of the result"}}}
	if s := flightSummary(res, "AMS", "BCN"); !strings.Contains(s, "12 of 12 Google round-trip rows left out") {
		t.Fatalf("summary %q does not name the rows left out", s)
	}
}
