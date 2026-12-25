package hacks

import (
	"context"
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// ferryRoute describes a known ferry connection useful for positioning.
type ferryRoute struct {
	FerryFrom string  // city name (for ground search)
	FerryTo   string  // city name (for ground search)
	AirportTo string  // IATA code of the arrival-side airport to fly from
	FerryEUR  float64 // approximate minimum ferry fare (EUR)
	Overnight bool    // true if this is typically an overnight ferry
	Notes     string  // e.g. provider name, duration
}

// ferryPositioningRoutes maps an IATA origin airport code to viable ferry
// positioning routes. Each route: take ferry, then fly from AirportTo.
var ferryPositioningRoutes = map[string][]ferryRoute{
	"HEL": {
		{
			FerryFrom: "Helsinki", FerryTo: "Tallinn",
			AirportTo: "TLL", FerryEUR: 19, Overnight: false,
			Notes: "Eckerö Line or Tallink (~2.5h); airport 10 min from port",
		},
		{
			FerryFrom: "Helsinki", FerryTo: "Stockholm",
			AirportTo: "ARN", FerryEUR: 35, Overnight: true,
			Notes: "Tallink/Viking Line (~16h overnight); Arlanda 40 min from Värtahamnen",
		},
		{
			FerryFrom: "Helsinki", FerryTo: "Riga",
			AirportTo: "RIX", FerryEUR: 45, Overnight: true,
			Notes: "Tallink (~27h, 2 nights); check schedule before booking",
		},
	},
	"TLL": {
		{
			FerryFrom: "Tallinn", FerryTo: "Helsinki",
			AirportTo: "HEL", FerryEUR: 19, Overnight: false,
			Notes: "Eckerö/Tallink (~2.5h)",
		},
		{
			FerryFrom: "Tallinn", FerryTo: "Stockholm",
			AirportTo: "ARN", FerryEUR: 30, Overnight: true,
			Notes: "Tallink (~18h overnight)",
		},
	},
	"ARN": {
		{
			FerryFrom: "Stockholm", FerryTo: "Tallinn",
			AirportTo: "TLL", FerryEUR: 30, Overnight: true,
			Notes: "Tallink (~18h overnight); TLL often cheaper for European LCCs",
		},
		{
			FerryFrom: "Stockholm", FerryTo: "Helsinki",
			AirportTo: "HEL", FerryEUR: 35, Overnight: true,
			Notes: "Viking Line/Tallink (~16h overnight)",
		},
		{
			FerryFrom: "Stockholm", FerryTo: "Riga",
			AirportTo: "RIX", FerryEUR: 40, Overnight: true,
			Notes: "Tallink (~17h overnight); Riga has Ryanair/Wizz coverage",
		},
	},
	"CPH": {
		{
			FerryFrom: "Copenhagen", FerryTo: "Oslo",
			AirportTo: "OSL", FerryEUR: 45, Overnight: true,
			Notes: "DFDS overnight (~16h)",
		},
	},
	"OSL": {
		{
			FerryFrom: "Oslo", FerryTo: "Copenhagen",
			AirportTo: "CPH", FerryEUR: 45, Overnight: true,
			Notes: "DFDS overnight (~16h); CPH often cheaper for intercontinental",
		},
	},
}

// ferryCandidate is a ferry with a connecting flight, priced for the party.
type ferryCandidate struct {
	route  ferryRoute
	ferry  tripLeg
	flight tripLeg
	price  float64
}

// detectFerryPositioning checks whether taking a ferry to a nearby port and
// then flying from there is cheaper than flying directly, even after adding
// the ferry cost.
func detectFerryPositioning(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() {
		return nil
	}

	// Respect PreferDirect preference.
	prefs, _ := preferences.Load()
	if prefs != nil && prefs.PreferDirect {
		return nil
	}

	routes, ok := ferryPositioningRoutes[in.Origin]
	if !ok {
		return nil
	}

	currency := in.target()
	ch := make(chan ferryCandidate, len(routes))

	for _, r := range routes {
		r := r
		go func() {
			ferry, flight, price := in.groundThenFly(ctx, r.FerryFrom, r.FerryTo, "ferry", r.AirportTo)
			ch <- ferryCandidate{route: r, ferry: ferry, flight: flight, price: price}
		}()
	}

	var hacks []Hack
	for range routes {
		c := <-ch
		if !in.saves(c.price, 10) {
			continue
		}

		overnightNote := ""
		if c.route.Overnight {
			overnightNote = " (overnight ferry — no hotel needed)"
		}

		ferry, who := in.groundFare(c.ferry.price)
		hacks = append(hacks, Hack{
			Type:     "ferry_positioning",
			Title:    fmt.Sprintf("Ferry to %s then fly to %s", c.route.FerryTo, in.Destination),
			Currency: currency,
			Price:    c.price,
			Description: fmt.Sprintf(
				"Ferry %s→%s (%.0f %s%s%s) + flight %s→%s (%.0f %s) = %.0f %s in total; the fare from %s is %.0f %s.",
				c.route.FerryFrom, c.route.FerryTo, ferry, currency, who, overnightNote,
				c.route.AirportTo, in.Destination, c.flight.price, currency,
				c.price, currency, in.Origin, in.NaivePrice, currency,
			),
			Risks: []string{
				"Ferry schedule must align with your flight — check departure times carefully",
				"Overnight ferries add travel time; factor in cabin costs if sleeping onboard",
				"Ferry may be delayed; book a flight with a buffer of at least 3 hours after ferry arrival",
				"Two separate tickets — no through-check protection",
			},
			Steps: []string{
				fmt.Sprintf("Book ferry %s→%s on %s (%s: %.0f %s%s)", c.route.FerryFrom, c.route.FerryTo, in.Date, c.route.Notes, ferry, currency, who),
				fmt.Sprintf("Transfer from %s port to %s airport (see notes: %s)", c.route.FerryTo, c.route.AirportTo, c.route.Notes),
				fmt.Sprintf("Book flight %s→%s on %s (%s %.0f)", c.route.AirportTo, in.Destination, c.flight.date(), currency, c.flight.price),
				"Allow at least 3 hours between ferry arrival and flight departure",
			},
			Citations: []string{
				googleFlightsURL(in.Destination, c.route.AirportTo, c.flight.date()),
			},
		})
	}

	return hacks
}
