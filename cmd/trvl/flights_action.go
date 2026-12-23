package main

import (
	"context"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// searchFlightsCommand runs the search of one `trvl flights` invocation. The
// invocation is one user action, so it carries one Google results page
// (MIK-11488 RT.7). The caller has already checked that a provider list
// comes with exactly one origin and one destination.
func searchFlightsCommand(ctx context.Context, providerList, origins, destinations []string, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
	action := flights.WithGoogleGrant(ctx)
	switch {
	case len(providerList) > 0:
		return flights.SearchProviders(action, providerList, origins[0], destinations[0], date, opts)
	case len(origins) > 1 || len(destinations) > 1:
		return flights.SearchMultiAirport(action, origins, destinations, date, opts)
	default:
		return flights.SearchFlights(action, origins[0], destinations[0], date, opts)
	}
}
