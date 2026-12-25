package ground

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// The note about reference fares goes with the fares it explains, and stays
// when they are still shown.
func TestBuiltInTimetableNoteGoesWithItsRows(t *testing.T) {
	row := func(provider, dep string, p models.PriceProvenance) models.GroundRoute {
		return models.GroundRoute{Type: "ferry", Provider: provider, PriceProvenance: p,
			Departure: models.GroundStop{City: "Helsinki", Time: dep}, Arrival: models.GroundStop{City: "Tallinn"}}
	}
	note := func() []models.ProviderStatus {
		return []models.ProviderStatus{{ID: "eckeroline", Status: models.StatusOK, FixHint: "reference price"}}
	}
	estimate := row("eckeroline", "2027-02-10T09:00:00", models.PriceEstimated)

	gone := note()
	if got := dropBuiltInTimetable([]models.GroundRoute{estimate, row("eckero line", "2027-02-10T09:00:00", models.PriceLive)}, gone); len(got) != 1 || gone[0].FixHint != "" {
		t.Errorf("with live sailings: %d rows, note %q; want 1 and none", len(got), gone[0].FixHint)
	}
	kept := note()
	if got := dropBuiltInTimetable([]models.GroundRoute{estimate}, kept); len(got) != 1 || kept[0].FixHint == "" {
		t.Errorf("without live sailings: %d rows, note %q; want the row and its note", len(got), kept[0].FixHint)
	}
}
