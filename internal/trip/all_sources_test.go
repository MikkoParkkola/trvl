package trip

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Google gets one page per command, so a trip can only be priced when the other
// sources are asked too. They answer only to the shared client, which
// flights.SearchFlights uses: every trip command has to search through it.
func TestTripCommandsAskEveryFlightSource(t *testing.T) {
	if reflect.ValueOf(searchLeg).Pointer() != reflect.ValueOf(flights.SearchFlights).Pointer() {
		t.Fatal("trip commands do not search with flights.SearchFlights")
	}
	saved := searchLeg
	t.Cleanup(func() { searchLeg = saved })
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the hotel search must not leave the test
	for _, c := range []struct {
		name     string
		searches int32
		run      func()
	}{
		{"multi-city", 6, func() {
			_, _ = OptimizeMultiCity(ctx, "HEL", []string{"AMS", "BCN"}, MultiCityOptions{DepartDate: "2027-03-02"})
		}},
		{"trip cost", 2, func() {
			_, _ = CalculateTripCost(ctx, TripCostInput{Origin: "HEL", Destination: "BCN", DepartDate: "2027-03-02", ReturnDate: "2027-03-09", Guests: 1})
		}},
		{"trip plan", 3, func() {
			_, _ = PlanTrip(ctx, PlanInput{Origin: "HEL", Destination: "BCN", DepartDate: "2027-03-02", ReturnDate: "2027-03-09", Guests: 1})
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var searches atomic.Int32
			searchLeg = func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
				searches.Add(1)
				return nil, errors.New("no fare")
			}
			c.run()
			if got := searches.Load(); got != c.searches {
				t.Errorf("%d searches went through searchLeg, want %d", got, c.searches)
			}
		})
	}
}

// "no fare found" is only true when every source answered.
func TestALegSaysWhenASourceDidNotAnswer(t *testing.T) {
	for status, want := range map[string]string{
		models.StatusRateLimited: "not every source answered",
		models.StatusFailed:      "not every source answered",
		models.StatusTimeout:     "not every source answered",
		"checked_no_hit":         "no fare found",
	} {
		result := &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{{ID: "skiplagged", Status: status}}}
		if _, why := cheapestLegFare(result, nil, "EUR"); why != want {
			t.Errorf("%s: %q, want %q", status, why, want)
		}
	}
}
