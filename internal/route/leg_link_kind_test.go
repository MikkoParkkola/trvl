package route

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11197: a planned leg that carries a link also says what the link opens.
func TestGroundLegLabelsItsLink(t *testing.T) {
	withSearchMocks(t, nil, func(context.Context, string, string, string, ground.SearchOptions) (*models.GroundSearchResult, error) {
		return &models.GroundSearchResult{Success: true, Count: 1, Routes: []models.GroundRoute{
			{Provider: "flixbus", Type: "bus", Price: 20, Currency: "EUR",
				BookingURL: "https://shop.flixbus.com/search?rideDate=2026-11-20",
				Departure:  models.GroundStop{Time: "2026-11-20T10:00:00"},
				Arrival:    models.GroundStop{Time: "2026-11-20T14:00:00"}},
		}}, nil
	}, nil)
	legs, _ := searchGroundLeg(context.Background(), Hub{City: "Prague"}, Hub{City: "Vienna"}, "2026-11-20", Options{})
	if len(legs) != 1 {
		t.Fatalf("legs = %d, want 1", len(legs))
	}
	if legs[0].BookingURLKind != models.BookingURLSearch {
		t.Errorf("kind = %q, want search for a flixbus route-and-date page", legs[0].BookingURLKind)
	}
}
