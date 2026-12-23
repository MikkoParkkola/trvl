package trip

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A destination placeholder (Note set, no data) must leave weather and holidays "unavailable":
// an empty holiday list there is a failed lookup, not "fetched cleanly, nothing in the window".
func TestClassifyEnrichmentTreatsAPlaceholderAsUnavailable(t *testing.T) {
	t.Parallel()
	got := classifyEnrichment(&models.DestinationInfo{Location: "Oslo", Note: "Destination info unavailable right now."}, nil, false)
	if got.WeatherStatus != enrichUnavailable || got.HolidayStatus != enrichUnavailable {
		t.Fatalf("statuses = weather %q holiday %q, want both %q", got.WeatherStatus, got.HolidayStatus, enrichUnavailable)
	}
	real := classifyEnrichment(&models.DestinationInfo{Location: "Oslo"}, nil, false)
	if real.HolidayStatus != enrichNone {
		t.Fatalf("a real answer with no holidays must stay %q, got %q", enrichNone, real.HolidayStatus)
	}
}
