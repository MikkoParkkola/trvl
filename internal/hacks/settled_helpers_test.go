package hacks

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// settled runs one detector the way DetectAll does: it searches the user's fare
// when the input has none, then lets the final step set the savings.
func settled(ctx context.Context, fn detectFn, in DetectorInput) []Hack {
	if in.NaivePrice == 0 {
		in.NaivePrice = in.baseline(ctx, in.searchFlights(ctx, in.Origin, in.Destination, in.Date, in.ReturnDate))
	}
	return settle(in, fn(ctx, in))
}

// settledSplit and settledReturnSplit take the round-trip fare from the search
// seam of their detector.
func settledSplit(ctx context.Context, in DetectorInput) []Hack {
	return settledFrom(ctx, splitSearchFunc, detectSplit, in)
}

func settledReturnSplit(ctx context.Context, in DetectorInput) []Hack {
	return settledFrom(ctx, returnSplitFlightSearch, detectMultiModalReturnSplit, in)
}

func settledFrom(ctx context.Context, search flights.SearchFunc, fn detectFn, in DetectorInput) []Hack {
	r, _ := search(ctx, in.Origin, in.Destination, in.Date, in.searchOptions(in.ReturnDate))
	in.NaivePrice = in.baseline(ctx, r)
	return settle(in, fn(ctx, in))
}

// withoutRates leaves only prices already in the target currency usable, and
// keeps the test from asking for exchange rates.
func withoutRates(t *testing.T) {
	t.Helper()
	swapCurrencyConverter(t, func(_ context.Context, amount float64, from, _ string) (float64, string) {
		return amount, from
	})
}

// oneFlight is a search result with one EUR flight that leaves at 14:00.
func oneFlight(price float64) *models.FlightSearchResult {
	return &models.FlightSearchResult{Success: true, Flights: fly(price, "2026-06-01T14:00", "2026-06-01T17:00", "AAA", "BBB")}
}

// oneRide answers every ground search with one live EUR fare.
func oneRide(price float64, dep, arr string) ground.SearchFunc {
	return func(context.Context, string, string, string, ground.SearchOptions) (*models.GroundSearchResult, error) {
		return &models.GroundSearchResult{Success: true, Routes: ride(price, dep, arr)}, nil
	}
}

// morningRide arrives in time for oneFlight; nightRide leaves after it lands.
func morningRide(price float64) ground.SearchFunc {
	return oneRide(price, "2026-06-01T06:00", "2026-06-01T08:00")
}

func nightRide(price float64) ground.SearchFunc {
	return oneRide(price, "2026-06-01T22:00", "2026-06-02T06:00")
}

// detectRailFlyArb runs the rail and fly detector against the airport's own
// fare, which the search seam supplies.
func detectRailFlyArb(ctx context.Context, origin, destination, departDate, returnDate, target string, scope ground.SearchOptions) []Hack {
	in := DetectorInput{Origin: origin, Destination: destination, Date: departDate, ReturnDate: returnDate,
		Currency: target, GroundProviders: scope.Providers, NoCache: scope.NoCache}
	r, _ := railFlyFlightSearcher(ctx, nil, strings.ToUpper(origin), strings.ToUpper(destination), departDate, in.searchOptions(returnDate))
	in.NaivePrice, _ = cheapestFlightPriceInTarget(ctx, r, in.target())
	return DetectRailFly(ctx, in)
}

func DetectRailFlyArbitrage(ctx context.Context, origin, destination, departDate, returnDate string) []Hack {
	return detectRailFlyArb(ctx, origin, destination, departDate, returnDate, "EUR", ground.SearchOptions{})
}

func routesThroughDestination(r *models.FlightSearchResult, city string) bool {
	return r != nil && len(FlightsStoppingAt(r.Flights, city)) > 0
}
