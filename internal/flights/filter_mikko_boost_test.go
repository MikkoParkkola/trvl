package flights

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// filter_mikko_boost_test.go — hits FilterByAamuyo (alias, was 0%), more branches in
// FilterByLoungeAccess / loungeOKForFlight (no-layover pass, zero-min layover, empty airport code, etc).

func TestFilterByAamuyo_IsAlias(t *testing.T) {
	// overnight layover (660m >= 480) + early dep 09:00 < default floor "10:00" -> REJECTED
	reject := mkFlightMikko(100,
		[4]any{"HEL", "AMS", "2026-06-01T22:00", 0},
		[4]any{"AMS", "PRG", "2026-06-02T09:00", 660})
	got := FilterByAamuyo([]models.FlightResult{reject}, "")
	if len(got) != 0 {
		t.Errorf("early 09:00 after overnight layover should be filtered, got %d", len(got))
	}

	// overnight + dep at or after 10:00 -> legitimately PASSES the rule
	pass := mkFlightMikko(110,
		[4]any{"HEL", "AMS", "2026-06-01T22:00", 0},
		[4]any{"AMS", "PRG", "2026-06-02T10:30", 660})
	got = FilterByAamuyo([]models.FlightResult{pass}, "")
	if len(got) != 1 {
		t.Errorf("10:30 after overnight should be kept, got %d", len(got))
	}

	// non-overnight (<480m) should always pass regardless of time (other branch)
	shortLay := mkFlightMikko(120,
		[4]any{"HEL", "AMS", "2026-06-01T22:00", 0},
		[4]any{"AMS", "PRG", "2026-06-02T08:00", 300})
	got = FilterByAamuyo([]models.FlightResult{shortLay}, "")
	if len(got) != 1 {
		t.Errorf("short layover should be kept (no overnight rule), got %d", len(got))
	}
}
