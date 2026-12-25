package hacks

import (
	"context"

	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// settled runs one detector the way DetectAll does: it searches the user's fare
// when the input has none, then lets the final step set the savings.
func settled(ctx context.Context, fn detectFn, in DetectorInput) []Hack {
	if in.NaivePrice == 0 {
		in.NaivePrice = in.fare(ctx, in.Origin, in.Destination, in.Date, in.ReturnDate)
	}
	return settle(in, fn(ctx, in))
}

// detectRailFlyArb runs the rail and fly detector against the airport's own
// fare, which the search seam supplies.
func detectRailFlyArb(ctx context.Context, origin, destination, departDate, returnDate, target string, scope ground.SearchOptions) []Hack {
	in := DetectorInput{Origin: origin, Destination: destination, Date: departDate, ReturnDate: returnDate,
		Currency: target, GroundProviders: scope.Providers, NoCache: scope.NoCache}
	r, _ := railFlyFlightSearcher(ctx, nil, origin, destination, departDate, in.searchOptions(returnDate))
	in.NaivePrice, _ = cheapestFlightPriceInTarget(ctx, r, in.target())
	return DetectRailFly(ctx, in)
}

func DetectRailFlyArbitrage(ctx context.Context, origin, destination, departDate, returnDate string) []Hack {
	return detectRailFlyArb(ctx, origin, destination, departDate, returnDate, "EUR", ground.SearchOptions{})
}

func routesThroughDestination(r *models.FlightSearchResult, city string) bool {
	return r != nil && len(FlightsStoppingAt(r.Flights, city)) > 0
}
