package main

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// searchFlightsCommand runs the search of one `trvl flights` invocation. The
// invocation is one user action, so it carries one Google results page
// (MIK-11488 RT.7). The caller has already checked that a provider list
// comes with exactly one origin and one destination.
func searchFlightsCommand(ctx context.Context, providerList, origins, destinations []string, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
	// The command shows what a savings pass finds (the JSON carries the saving,
	// and the fares it promotes join the list), so its search asks for one
	// (MIK-11544).
	action := flights.WithGoogleGrant(searchctx.WantSavings(ctx))
	switch {
	case len(providerList) > 0:
		return flights.SearchProviders(action, providerList, origins[0], destinations[0], date, opts)
	case len(origins) > 1 || len(destinations) > 1:
		return flights.SearchAirportList(action, origins, destinations, date, opts)
	default:
		return flights.SearchFlights(action, origins[0], destinations[0], date, opts)
	}
}

// printLateFares waits for the source the shown table left behind and prints
// what it adds. When it fails, the table and its source notes stand on their own.
func printLateFares(ctx context.Context, shown *models.FlightSearchResult, origin, destination, date string, opts flights.SearchOptions, prefs *preferences.Preferences, explicitMaxPrice, explain bool) error {
	fmt.Fprintln(os.Stderr, "Skiplagged is still answering; a cheaper fare from it is added here.")
	late, err := flights.LateFares(ctx, origin, destination, date, opts)
	if err != nil {
		return nil
	}
	flights.ApplySharedFlightPolicy(ctx, late, prefs, explicitMaxPrice)
	title := addedLater(shown, late)
	if title == "" {
		return nil
	}
	fmt.Println("\n" + title)
	return printFlightsTable(ctx, origin, destination, late, explain, opts.Party())
}

// addedLater cuts late to the fares, up to three, below the cheapest one shown,
// or to its first three when no price was shown. It returns their heading, empty
// when late adds nothing.
func addedLater(shown, late *models.FlightSearchResult) string {
	title := "Skiplagged answered later:"
	if best := models.CheapestPriced(shown.Flights); best >= 0 {
		title = "Skiplagged answered later and is cheaper:"
		late.Flights = slices.DeleteFunc(late.Flights, func(f models.FlightResult) bool {
			return f.Price <= 0 || f.Currency != shown.Flights[best].Currency || f.Price >= shown.Flights[best].Price
		})
	}
	late.Flights = late.Flights[:min(3, len(late.Flights))]
	late.Count = len(late.Flights)
	if late.Count == 0 {
		return ""
	}
	return title
}
