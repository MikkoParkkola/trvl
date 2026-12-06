package route

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11054: a plain flight search took 13-18 s in the 2026-12-06 collection,
// so a 10 s segment budget cut every flight leg off. The budget each leg search
// receives must cover that. Measured: 60 s returned itineraries on 5 of 5
// routes, 10 s on 2 of 5.
func TestSegmentSearchesGetTimeToAnswer(t *testing.T) {
	var budget time.Duration
	withSearchMocks(t,
		func(ctx context.Context, _, _, _ string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
			if dl, ok := ctx.Deadline(); ok {
				budget = time.Until(dl)
			}
			return &models.FlightSearchResult{Success: true}, nil
		},
		groundStub(&models.GroundSearchResult{Success: true}, nil), nil)

	if _, err := SearchRoute(context.Background(), "AMS", "PRG", "2027-01-21", Options{}); err != nil {
		t.Fatal(err)
	}
	if budget < 30*time.Second {
		t.Fatalf("a flight leg search gets %v; observed searches need 13-18 s plus margin", budget)
	}
}

// MIK-11055: a timetable-only leg (price 0) must not make the trip look cheap.
func TestUnpricedLegMakesTheTotalUnknown(t *testing.T) {
	priced := models.RouteLeg{Mode: "train", Price: 40, Currency: "EUR", Departure: "2027-01-21T08:00", Arrival: "2027-01-21T10:00", Duration: 120}
	timetable := models.RouteLeg{Mode: "bus", Price: 0, Departure: "2027-01-21T11:00", Arrival: "2027-01-21T13:00", Duration: 120}

	it := singleLegItinerary(timetable)
	if it.PriceProvenance != models.PriceUnavailable || it.TotalPrice != 0 {
		t.Errorf("single unpriced leg: total %v provenance %q", it.TotalPrice, it.PriceProvenance)
	}
	if it := singleLegItinerary(priced); it.PriceProvenance != "" || it.TotalPrice != 40 {
		t.Errorf("single priced leg: total %v provenance %q", it.TotalPrice, it.PriceProvenance)
	}

	full := models.RouteItinerary{Legs: []models.RouteLeg{priced}, TotalPrice: 90, TotalDuration: 300}
	partial := withTotals(models.RouteItinerary{Legs: []models.RouteLeg{priced, timetable}, TotalDuration: 240})
	if partial.PriceProvenance != models.PriceUnavailable || partial.TotalPrice != 0 {
		t.Fatalf("partial itinerary: total %v provenance %q", partial.TotalPrice, partial.PriceProvenance)
	}

	its := []models.RouteItinerary{partial, full}
	sortItineraries(its, Options{SortBy: "price"})
	if its[0].PriceProvenance == models.PriceUnavailable {
		t.Errorf("an itinerary with an unknown total ranks first on price")
	}
	kept := paretoFilter([]models.RouteItinerary{partial, full})
	if len(kept) != 2 {
		t.Errorf("unknown total dominated or was dominated on price: kept %d", len(kept))
	}
	if r := rankPrice(partial); !math.IsInf(r, 1) {
		t.Errorf("rankPrice(unknown) = %v, want +Inf", r)
	}
}
