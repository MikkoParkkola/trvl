package hacks

import (
	"context"
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/baggage"
)

// detectThrowaway finds a round-trip ticket that costs less than the user's
// one-way fare, so the traveller can book it and skip the return leg. Not with
// a checked bag: the ticket is only used half.
func detectThrowaway(ctx context.Context, in DetectorInput) []Hack {
	returnDate := addDays(in.Date, 7)
	if !in.priceable() || in.checkedBag() || returnDate == "" {
		return nil
	}

	r := in.searchFlights(ctx, in.Origin, in.Destination, in.Date, returnDate)
	fare, _ := cheapestFlightPriceInTarget(ctx, r, in.target())
	price := in.total([]float64{fare}, nil)
	if !in.saves(price, 0) {
		return nil
	}

	risks := []string{
		"Violates most airline contracts of carriage — airline may cancel return leg without refund",
		"Frequent-flyer account may be penalised or closed",
		"If you miss the outbound leg, the return is void automatically",
		"Do not check bags — luggage is tagged to the final destination",
	}
	if note := baggage.BaggageNote(primaryAirlineCode(r)); note != "" {
		risks = append(risks, note)
	}

	return []Hack{{
		Type:     "throwaway",
		Title:    "Throwaway ticketing",
		Currency: in.target(),
		Price:    price,
		Description: fmt.Sprintf(
			"Round-trip %s→%s costs %s %.0f (vs %.0f one-way). Book round-trip and skip the return leg.",
			in.Origin, in.Destination, in.target(), price, in.NaivePrice,
		),
		Risks: risks,
		Steps: []string{
			fmt.Sprintf("Search round-trip %s→%s (depart %s, return %s)", in.Origin, in.Destination, in.Date, returnDate),
			"Book the cheapest round-trip option",
			"Only board the outbound leg — discard or ignore the return",
		},
		Citations: []string{
			googleFlightsURL(in.Destination, in.Origin, in.Date),
		},
	}}
}
