package hacks

import (
	"context"
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// hubsFor returns a set of common airline hub cities that typically route through
// a given airport. Used to seed the hidden-city candidate search.
//
// For the hidden-city hack we want: "find a city C such that the cheapest
// flight O→C routes through D, and O→C < O→D".
//
// We approximate this by searching nearby hub airports that are likely to have
// connections through the destination.
var hiddenCityExtensions = map[string][]string{
	// If destination is an intermediate hub, list cities one step beyond it.
	"AMS": {"ARN", "CPH", "HEL", "OSL", "WAW", "BUD", "PRG"},
	"FRA": {"ARN", "CPH", "HEL", "OSL", "WAW", "ATH", "IST"},
	"MUC": {"ARN", "CPH", "HEL", "OSL", "WAW", "ATH", "IST"},
	"CDG": {"ARN", "CPH", "HEL", "OSL", "WAW", "ATH"},
	"LHR": {"ARN", "CPH", "HEL", "OSL", "WAW", "ATH", "IST"},
	"MAD": {"MIA", "BOG", "SCL", "LIM", "GRU"},
	"LIS": {"GRU", "OPO", "LAD", "CPT"},
	"IST": {"TAS", "ALA", "TBS", "EVN", "BAK"},
	"DXB": {"CMB", "BOM", "DEL", "KHI", "DAC"},
	"DOH": {"CMB", "BOM", "DEL", "KHI"},
	"SIN": {"KUL", "CGK", "MNL", "BKK"},
}

// detectHiddenCity searches for flights where the origin→hub+extension ticket
// is cheaper than a direct origin→hub ticket, meaning the traveller can get
// off at the hub (the actual destination) and skip the final leg.
//
// Only suggested when carry-on only is set or CarryOnOnly flag is true,
// because checked bags are routed to the final destination.
func detectHiddenCity(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() || in.checkedBag() {
		return nil
	}

	bestPrice := in.NaivePrice
	var best []Hack
	for _, beyond := range hiddenCityExtensions[in.Destination] {
		if beyond == in.Origin {
			continue
		}
		r := in.searchFlights(ctx, in.Origin, beyond, in.Date, "")
		if r == nil {
			continue
		}
		passing := *r
		passing.Flights = FlightsStoppingAt(r.Flights, in.Destination)
		fare, _ := cheapestFlightPriceInTarget(ctx, &passing, in.target())
		if price := in.total([]float64{fare}, nil); isMoney(price) && price < bestPrice {
			bestPrice = price
			best = []Hack{buildHiddenCityHack(in, beyond, price, primaryAirlineCode(&passing))}
		}
	}
	return best
}

// FlightsStoppingAt returns the flights that land at city before their last
// leg. A flight without leg data is left out: nothing shows that it stops there.
func FlightsStoppingAt(found []models.FlightResult, city string) []models.FlightResult {
	var out []models.FlightResult
	for _, f := range found {
		for i := 0; i < len(f.Legs)-1; i++ {
			if f.Legs[i].ArrivalAirport.Code == city {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

func buildHiddenCityHack(in DetectorInput, beyond string, price float64, airlineCode string) Hack {
	bagsWarning := "Book carry-on only — checked bags are routed to the final destination and cannot be retrieved at the intermediate stop"

	risks := []string{
		"Violates airline contracts of carriage — airline may ban your account or take legal action",
		bagsWarning,
		"Cannot use return leg on a round-trip ticket (airline will cancel it)",
		"Flight path may change; always verify the layover airport before booking",
		"Not feasible for last-minute schedule changes or irregular operations",
	}

	// Add baggage-specific note for the detected airline.
	if note := baggage.BaggageNote(airlineCode); note != "" {
		risks = append(risks, note)
	}

	return Hack{
		Type:     "hidden_city",
		Title:    "Hidden city ticketing",
		Currency: in.target(),
		Price:    price,
		Description: fmt.Sprintf(
			"A ticket %s→%s (via %s) costs %s %.0f; the fare %s→%s is %.0f. Disembark at %s and skip the final leg. "+
				"Airline hub cities (AMS, FRA, MUC, CDG, CPH, ZRH) are prime candidates — they are expensive as destinations but cheap as connections because connecting fares are discounted vs direct.",
			in.Origin, beyond, in.Destination, in.target(), price,
			in.Origin, in.Destination, in.NaivePrice, in.Destination,
		),
		Risks: risks,
		Steps: []string{
			fmt.Sprintf("Search flights %s→%s on %s", in.Origin, beyond, in.Date),
			fmt.Sprintf("Confirm the routing stops at %s", in.Destination),
			"Book a carry-on-only ticket",
			fmt.Sprintf("Disembark at %s; do not board the onward connection to %s", in.Destination, beyond),
			"Tip: booking from Eastern European origins (PRG, KRK, BUD, WAW) to hub cities via cheap beyond-destinations leverages lower market pricing",
		},
		Citations: []string{
			googleFlightsURL(beyond, in.Origin, in.Date),
		},
	}
}

// primaryAirlineCode extracts the IATA code of the first airline from flight results.
func primaryAirlineCode(result *models.FlightSearchResult) string {
	if result == nil || !result.Success {
		return ""
	}
	for _, f := range result.Flights {
		for _, leg := range f.Legs {
			if leg.AirlineCode != "" {
				return leg.AirlineCode
			}
		}
	}
	return ""
}
