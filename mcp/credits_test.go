package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestNearbySummaryCarriesItsAttribution(t *testing.T) {
	t.Parallel()
	r := &destinations.NearbyResult{Attribution: "credit-line-x"}
	if got := nearbyPlacesSummary(r, "all"); !strings.Contains(got, "credit-line-x") {
		t.Fatalf("summary lacks the credit: %q", got)
	}
	if got := nearbyPlacesSummary(&destinations.NearbyResult{}, "all"); strings.Contains(got, "credit") {
		t.Fatalf("no source, no credit: %q", got)
	}
}

func TestGuideSummaryCarriesItsAttribution(t *testing.T) {
	t.Parallel()
	g := &models.WikivoyageGuide{Location: "Oslo", URL: "https://example.test/Oslo", Attribution: "credit-line-y"}
	if got := travelGuideSummary(g); !strings.Contains(got, "credit-line-y") {
		t.Fatalf("summary lacks the credit: %q", got)
	}
}

func TestNearbySummaryNamesTheMapFailure(t *testing.T) {
	if got := nearbyPlacesSummary(&destinations.NearbyResult{Error: "OpenStreetMap failed: timeout"}, "all"); !strings.Contains(got, "OpenStreetMap failed: timeout") {
		t.Errorf("summary = %q", got)
	}
}
