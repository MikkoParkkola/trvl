package destinations

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// EnrichBestEffort must never call the network for a blank location — it is the
// context-gate that keeps enrichment additive and free on the default paths.
func TestEnrichBestEffort_BlankLocationReturnsNil(t *testing.T) {
	for _, loc := range []string{"", "   ", "\t"} {
		if got := EnrichBestEffort(context.Background(), loc, models.DateRange{}); got != nil {
			t.Errorf("location %q: expected nil (no enrichment, no network), got %+v", loc, got)
		}
	}
}

// A cancelled context makes geocoding fail; EnrichBestEffort must not fail the search, and must say so
// in the open: a placeholder with a Note and no data, never a silently missing section.
func TestEnrichBestEffort_PlaceholderWithNoteOnFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := EnrichBestEffort(ctx, "Paris", models.DateRange{})
	if got == nil || got.Note != "Destination info unavailable right now." || got.Location != "Paris" {
		t.Fatalf("expected a placeholder with the unavailable note, got %+v", got)
	}
	if got.Weather.Current.Description != "" || len(got.Holidays) != 0 {
		t.Errorf("the placeholder must carry no data: %+v", got)
	}
}
