package hacks

import (
	"context"
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/flights"
)

// splitSearchFunc is the flight search seam (overridable in tests). Mirrors the
// railFlyFlightSearcher house pattern.
var splitSearchFunc = flights.SearchFlights

// detectSplit compares a round-trip ticket against the sum of two separate
// one-way tickets (one each direction, potentially different airlines).
//
// Only meaningful when a return date is provided.
func detectSplit(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() || in.ReturnDate == "" {
		return nil
	}

	// A failed search leaves that leg, and so the total, without a price.
	currency := in.target()
	out, _ := splitSearchFunc(ctx, in.Origin, in.Destination, in.Date, in.searchOptions(""))
	owOutPrice, _ := cheapestFlightPriceInTarget(ctx, out, currency)
	ret, _ := splitSearchFunc(ctx, in.Destination, in.Origin, in.ReturnDate, in.searchOptions(""))
	owRetPrice, _ := cheapestFlightPriceInTarget(ctx, ret, currency)

	// Only flag when split is materially cheaper (at least 15 saved).
	price := in.total([]float64{owOutPrice, owRetPrice}, nil)
	if !in.saves(price, 15) {
		return nil
	}

	return []Hack{{
		Type:     "split",
		Title:    "Split ticketing",
		Currency: currency,
		Price:    price,
		Description: fmt.Sprintf(
			"Two one-way tickets (%s %.0f out + %.0f return = %.0f total) beat the round trip at %.0f.",
			currency, owOutPrice, owRetPrice, price, in.NaivePrice,
		),
		Risks: []string{
			"If outbound flight is delayed, the return ticket is a separate contract — no rebooking obligation",
			"No guaranteed connection between independently-booked tickets",
			"Price may fluctuate; lock in both tickets at the same time",
		},
		Steps: []string{
			fmt.Sprintf("Book cheapest one-way %s→%s on %s (%s %.0f)", in.Origin, in.Destination, in.Date, currency, owOutPrice),
			fmt.Sprintf("Book cheapest one-way %s→%s on %s (%s %.0f)", in.Destination, in.Origin, in.ReturnDate, currency, owRetPrice),
			"Different airlines are fine — these are independent bookings",
		},
		Citations: []string{
			googleFlightsURL(in.Destination, in.Origin, in.Date),
			googleFlightsURL(in.Origin, in.Destination, in.ReturnDate),
		},
	}}
}
