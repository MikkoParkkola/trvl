package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// The destination facts do not depend on the results, so each search loads
// them meanwhile: a slow fact must not be added to the search time (MIK-11819).
func TestSearchesLoadDestinationFactsMeanwhile(t *testing.T) {
	origFlights, origGround, origHotels := dispatchFlightSearchFunc, searchGroundByNameFunc, searchHotelsFunc
	t.Cleanup(func() {
		dispatchFlightSearchFunc, searchGroundByNameFunc, searchHotelsFunc = origFlights, origGround, origHotels
	})

	stop := errors.New("stop here")
	var asked chan string
	// search stands in for each search: it ends only once the facts were asked for.
	searched := false
	search := func() error {
		searched = true
		select {
		case <-asked:
			return stop
		case <-time.After(5 * time.Second):
			t.Error("the destination facts were not asked for while the search ran")
			return stop
		}
	}
	dispatchFlightSearchFunc = func(context.Context, map[string]any, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return nil, search()
	}
	searchGroundByNameFunc = func(context.Context, string, string, string, ground.SearchOptions) (*models.GroundSearchResult, error) {
		return nil, search()
	}
	searchHotelsFunc = func(context.Context, string, hotels.HotelSearchOptions) (*models.HotelSearchResult, error) {
		return nil, search()
	}

	from, to := time.Now().AddDate(0, 2, 0).Format(time.DateOnly), time.Now().AddDate(0, 2, 3).Format(time.DateOnly)
	for _, tc := range []struct {
		name, place string
		handle      ToolHandler
		args        map[string]any
	}{
		{"flights", "Barcelona", handleSearchFlights, map[string]any{"origin": "HEL", "destination": "Barcelona", "departure_date": from}},
		{"ground", "Vienna", handleSearchGround, map[string]any{"from": "Prague", "to": "Vienna", "date": from}},
		{"accommodations", "Lisbon", handleSearchAccommodations, map[string]any{"location": "Lisbon", "check_in": from, "check_out": to}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked = make(chan string, 1)
			got := make(chan string, 1)
			ask := asked
			withStubEnricher(t, func(_ context.Context, place string, _ models.DateRange) (*models.DestinationInfo, error) {
				got <- place
				ask <- place
				return nil, nil
			})
			searched = false
			_, _, _ = tc.handle(context.Background(), tc.args, nil, nil, nil)
			if !searched {
				t.Fatal("the handler never searched")
			}
			select {
			case place := <-got:
				if place != tc.place {
					t.Errorf("facts asked for %q, want %q", place, tc.place)
				}
			default:
				t.Error("no facts were asked for")
			}
		})
	}
}
