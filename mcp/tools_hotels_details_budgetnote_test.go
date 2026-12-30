package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// The per-hotel cap notice is folded into the details summary text, named by
// hotel, skipping hotels that carry no notice.
func TestDetailsSummaryBudgetNotes(t *testing.T) {
	resp := hotelDetailsSearchResponse{
		Success:        true,
		Count:          3,
		TotalAvailable: 3,
		Hotels: []hotelWithDetails{
			{HotelResult: models.HotelResult{Name: "A", BudgetNotice: "No room could be confirmed within your limit of 100 USD/night."}},
			{HotelResult: models.HotelResult{Name: "B"}}, // no notice
			{HotelResult: models.HotelResult{Name: "C", BudgetNotice: "The cap could not be checked for these rooms."}},
		},
	}
	got := hotelDetailsSummaryText(resp, "Vienna")
	for _, want := range []string{
		" A: No room could be confirmed within your limit of 100 USD/night.",
		" C: The cap could not be checked for these rooms.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("summary missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, " B:") {
		t.Fatalf("hotel with no notice must not appear:\n%s", got)
	}
}
