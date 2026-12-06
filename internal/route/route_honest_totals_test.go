package route

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11054: a plain flight search took 13-18 s in the 2026-12-06 collection,
// so a 10 s segment budget cut every flight leg off. The budget each leg search
// receives must cover that. Measured: 60 s returned itineraries on 5 of 5
// routes, 10 s on 2 of 5.
func TestSegmentSearchesGetTimeToAnswer(t *testing.T) {
	var mu sync.Mutex
	budgets := map[string][]time.Duration{}
	record := func(kind string, ctx context.Context) {
		var b time.Duration // a leg search without any budget fails the check
		if dl, ok := ctx.Deadline(); ok {
			b = time.Until(dl)
		}
		mu.Lock()
		defer mu.Unlock()
		budgets[kind] = append(budgets[kind], b)
	}
	withSearchMocks(t,
		func(ctx context.Context, _, _, _ string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
			record("flights", ctx)
			return &models.FlightSearchResult{Success: true}, nil
		},
		func(ctx context.Context, _, _, _ string, _ ground.SearchOptions) (*models.GroundSearchResult, error) {
			record("ground", ctx)
			return &models.GroundSearchResult{Success: true}, nil
		}, nil)

	if _, err := SearchRoute(context.Background(), "AMS", "PRG", "2027-01-21", Options{}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"flights", "ground"} {
		if len(budgets[kind]) == 0 {
			t.Errorf("no %s leg search ran", kind)
		}
		for _, b := range budgets[kind] {
			if b < 55*time.Second || b > 60*time.Second {
				t.Errorf("a %s leg search gets %v, want 60 s", kind, b)
			}
		}
	}
}

// Through the whole pipeline: a priced flight and a fare-less train between
// the same cities. The fare-less itinerary exists, ranks after the priced
// one, carries no partial total, and is dropped by a price cap.
func TestSearchRoute_FarelessLegsAreHonest(t *testing.T) {
	routes := []models.GroundRoute{
		{Provider: "transitous", Type: "train", Price: 0, Duration: 480,
			Departure: models.GroundStop{City: "Amsterdam", Time: "2027-01-21T07:00:00"},
			Arrival:   models.GroundStop{City: "Prague", Time: "2027-01-21T15:00:00"}},
	}
	withSearchMocks(t,
		func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
			return &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{
				Price: 129, Currency: "EUR", Duration: 90,
				Legs: []models.FlightLeg{{Airline: "KLM", DepartureTime: "2027-01-21T09:00:00", ArrivalTime: "2027-01-21T10:30:00"}},
			}}}, nil
		},
		groundStub(&models.GroundSearchResult{Success: true, Routes: routes}, nil), nil)

	res, err := SearchRoute(context.Background(), "AMS", "PRG", "2027-01-21", Options{Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	fareless := 0
	for _, it := range res.Itineraries {
		if it.PriceProvenance == models.PriceUnavailable {
			fareless++
			if it.TotalPrice != 0 {
				t.Errorf("fare-less itinerary carries a partial total %v", it.TotalPrice)
			}
		}
	}
	if fareless == 0 || len(res.Itineraries) < 2 {
		t.Fatalf("want a priced and a fare-less itinerary, got %+v", res.Itineraries)
	}
	if res.Itineraries[0].PriceProvenance == models.PriceUnavailable {
		t.Errorf("a fare-less itinerary ranks first: %+v", res.Itineraries[0])
	}

	capped, _ := SearchRoute(context.Background(), "AMS", "PRG", "2027-01-21", Options{Currency: "EUR", MaxPrice: math.Inf(1)})
	if len(capped.Itineraries) == 0 {
		t.Fatalf("price cap dropped the priced itinerary too")
	}
	for _, it := range capped.Itineraries {
		if it.PriceProvenance == models.PriceUnavailable {
			t.Errorf("a price cap kept an itinerary whose total is not known")
		}
	}
}

// A caller that has already given up gets statuses, and no provider is called.
func TestSearchRoute_CancelledCallerStartsNoSearch(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	count := func() { mu.Lock(); calls++; mu.Unlock() }
	withSearchMocks(t,
		func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
			count()
			return &models.FlightSearchResult{Success: true}, nil
		},
		func(context.Context, string, string, string, ground.SearchOptions) (*models.GroundSearchResult, error) {
			count()
			return &models.GroundSearchResult{Success: true}, nil
		}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := SearchRoute(ctx, "AMS", "PRG", "2027-01-21", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Errorf("%d provider searches started after cancellation", calls)
	}
	if len(res.ProviderStatuses) == 0 || res.Success {
		t.Errorf("cancelled search reported %+v", res)
	}
}

// A search queued behind a full slot pool gives up when its caller cancels,
// and leaves the pool as it found it.
func TestAcquire_QueuedSearchGivesUpOnCancel(t *testing.T) {
	sem := make(chan struct{}, 1)
	sem <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan bool)
	go func() { got <- acquire(ctx, sem) }()
	cancel()
	if <-got {
		t.Fatal("acquired a slot after cancellation")
	}
	if len(sem) != 1 {
		t.Errorf("slot pool holds %d, want 1", len(sem))
	}
}

func TestWithTotals_MixedCurrenciesAreNotSummed(t *testing.T) {
	it := withTotals(models.RouteItinerary{Currency: "GBP", Legs: []models.RouteLeg{
		{Price: 40, Currency: "EUR"}, {Price: 30, Currency: "GBP"},
	}})
	if it.PriceProvenance != models.PriceUnavailable || it.TotalPrice != 0 || it.Currency != "" {
		t.Errorf("EUR+GBP = %v %q %q", it.TotalPrice, it.Currency, it.PriceProvenance)
	}
	if it := withTotals(models.RouteItinerary{Legs: []models.RouteLeg{{Price: 12.346, Currency: "KWD"}}}); it.TotalPrice != 12.346 {
		t.Errorf("a single fare lost precision: %v", it.TotalPrice)
	}
	it = withTotals(models.RouteItinerary{Legs: []models.RouteLeg{
		{Price: 40, Currency: "EUR"}, {Price: 30, Currency: "EUR"},
	}})
	if it.TotalPrice != 70 || it.Currency != "EUR" || it.PriceProvenance != "" {
		t.Errorf("EUR+EUR = %v %s %q", it.TotalPrice, it.Currency, it.PriceProvenance)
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
