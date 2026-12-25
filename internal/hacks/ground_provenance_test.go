package hacks

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

func chMultiModalFlights(_ context.Context, origin, _, _ string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
	switch origin {
	case "HEL":
		return oneFlight(400), nil // direct
	case "TLL":
		return oneFlight(100), nil // hub->dest
	default:
		return &models.FlightSearchResult{Success: false}, nil // RIX, ARN dropped
	}
}

// TestGroundLeg_IgnoresNonLiveRoutes pins D1 through a detector that prices a
// ground leg: only a live fare counts. The same bus gives an offer with a live
// fare and none with an estimated or missing one.
func TestGroundLeg_IgnoresNonLiveRoutes(t *testing.T) {
	withConvertCurrencyFn(t, eurToUSDConvert)
	for provenance, want := range map[models.PriceProvenance]int{
		models.PriceLive: 1, models.PriceEstimated: 0, models.PriceUnavailable: 0,
	} {
		hacks := settled(context.Background(), detectMultiModalPositioning, DetectorInput{
			Origin:         "HEL",
			Destination:    "BCN",
			Date:           "2026-06-01",
			Currency:       "USD",
			SearchOverride: chMultiModalFlights,
			GroundSearchOverride: func(context.Context, string, string, string, ground.SearchOptions) (*models.GroundSearchResult, error) {
				routes := ride(10, "2026-06-01T06:00", "2026-06-01T08:00")
				routes[0].PriceProvenance = provenance
				return &models.GroundSearchResult{Success: true, Routes: routes}, nil
			},
		})
		if len(hacks) != want {
			t.Errorf("%v: got %d hacks, want %d: %+v", provenance, len(hacks), want, hacks)
		}
	}
}
