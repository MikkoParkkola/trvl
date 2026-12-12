package deals

import (
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11342: a Google deal carries the source key, so the flights output can
// name where it came from instead of printing a blank label. The deal is built
// by the same conversion the live Explore fetch uses.
func TestGoogleDealsCarryTheSourceKey(t *testing.T) {
	got := googleDealsFrom("HEL", []models.ExploreDestination{
		{CityName: "Barcelona", Country: "Spain", AirportCode: "BCN", Price: 85, AirlineName: "Norwegian", Stops: 0},
		{CityName: "Rome", AirportCode: "FCO", Price: 0}, // no price: no deal
	}, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	if len(got) != 1 {
		t.Fatalf("deals = %d, want 1", len(got))
	}
	if got[0].Source != "google" {
		t.Errorf("Source = %q, want the key google", got[0].Source)
	}
	if name := SourceNames[got[0].Source]; name != "Google Flights" {
		t.Errorf("SourceNames[%q] = %q, want Google Flights", got[0].Source, name)
	}
	if got[0].Title != "Norwegian nonstop to Barcelona, Spain from €85" || got[0].Stops != "nonstop" {
		t.Errorf("deal = %+v", got[0])
	}
}
