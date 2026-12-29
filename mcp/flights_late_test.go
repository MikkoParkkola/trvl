package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// The reply says how to get the fares of a source that was still answering.
func TestFlightReply_NamesLateFares(t *testing.T) {
	late := models.ProviderStatus{ID: "skiplagged", Name: "Skiplagged", Status: models.StatusTimeout,
		FixHintCode: models.FixHintLateFares, FixHint: "still answering; search again with provider=skiplagged"}
	if got := rowsLeftOutText(&models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{late}}); !strings.Contains(got, "provider=skiplagged") {
		t.Errorf("%q does not say how to get the late fares", got)
	}
	late.FixHintCode = ""
	if got := rowsLeftOutText(&models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{late}}); got != "" {
		t.Errorf("%q, want nothing when no source was left behind", got)
	}
}
