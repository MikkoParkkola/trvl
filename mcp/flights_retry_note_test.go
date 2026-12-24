package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A Google row without fares tells the MCP client when Google can be asked
// again and gives the page to open (MIK-11488 parts 1 and 5).
func TestFlightSummaryNamesGoogleRetryAndLink(t *testing.T) {
	res := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{{
		ID: "google_flights", Name: "Google Flights", Status: models.StatusError,
		FixHintCode: models.FixHintGoogleRetryLink,
		FixHint:     "Google can be asked again after 14:32 UTC (the time Google named); open this search in your browser: https://www.google.com/travel/flights?tfs=x",
		RetryAfter:  "2026-12-24T14:32:00Z",
	}}}
	got := rowsLeftOutText(res)
	for _, want := range []string{"Google Flights: Google can be asked again after 14:32 UTC", "https://www.google.com/travel/flights?tfs=x"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary %q lacks %q", got, want)
		}
	}
}
