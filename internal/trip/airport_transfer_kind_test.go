package trip

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11197: every transfer route that has a link says what the link opens.
func TestAirportTransferRoutesLabelTheirLinks(t *testing.T) {
	deps := airportTransferDeps{
		geocode: func(context.Context, string) (destinations.GeoResult, error) {
			return destinations.GeoResult{Locality: "Paris"}, nil
		},
		searchTransitous: func(context.Context, float64, float64, float64, float64, string) ([]models.GroundRoute, error) {
			return []models.GroundRoute{
				{Provider: "transitous", Type: "train", Departure: models.GroundStop{Time: "2026-07-01T10:00:00Z"}},
				{Provider: "transitous", Type: "bus", Departure: models.GroundStop{Time: "2026-07-01T11:00:00Z"}, BookingURL: "https://flixbus.com/x"},
			}, nil
		},
	}
	res, err := searchAirportTransfers(context.Background(), AirportTransferInput{
		AirportCode: "CDG", Destination: "Hotel Lutetia Paris", Date: "2026-07-01",
		Providers: []string{"transitous"},
	}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Routes) != 2 {
		t.Fatalf("routes = %d, want 2", len(res.Routes))
	}
	for _, r := range res.Routes {
		if r.BookingURL == "" {
			t.Fatalf("route %+v has no link; the test needs one", r)
		}
		if r.BookingURLKind == "" {
			t.Errorf("route %s link %q has no booking_url_kind", r.Type, r.BookingURL)
		}
	}
}
