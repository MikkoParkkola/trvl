package hacks

import (
	"context"
	"fmt"
	"sync"
)

// nearbyHub describes a major airport near a regional destination. Flying into
// the hub and taking ground transport to the final destination is often cheaper
// than flying directly to the regional airport.
type nearbyHub struct {
	// HubCode is the IATA code of the larger/cheaper hub airport.
	HubCode string
	// HubCity is the city name used for display and ground search.
	HubCity string
	// DestCity is the city name of the final destination for ground search.
	DestCity string
	// StaticGroundEUR is a conservative estimate of ground cost (EUR).
	StaticGroundEUR float64
	// Overnight is true when the ground leg is typically overnight; the
	// description then mentions the hotel night it avoids (never added to
	// the saving).
	Overnight bool
	// Notes describes the ground connection.
	Notes string
}

// nearbyHubs maps a destination IATA code to hub airports from which ground
// transport can complete the journey more cheaply.
var nearbyHubs = map[string][]nearbyHub{
	// Croatia
	"DBV": {
		{
			HubCode: "ZAG", HubCity: "Zagreb", DestCity: "Dubrovnik",
			StaticGroundEUR: 15, Overnight: true,
			Notes: "FlixBus ZAG→DBV (~8h overnight; departs ~22:00 arrives ~06:00)",
		},
		{
			HubCode: "SPU", HubCity: "Split", DestCity: "Dubrovnik",
			StaticGroundEUR: 10, Overnight: false,
			Notes: "FlixBus SPU→DBV (~4.5h)",
		},
	},
	"SPU": {
		{
			HubCode: "ZAG", HubCity: "Zagreb", DestCity: "Split",
			StaticGroundEUR: 12, Overnight: false,
			Notes: "FlixBus ZAG→SPU (~5.5h)",
		},
	},
	// Czech Republic / Slovakia
	"OSR": {
		{
			HubCode: "BTS", HubCity: "Bratislava", DestCity: "Ostrava",
			StaticGroundEUR: 10, Overnight: false,
			Notes: "Bus BTS→OSR (~3h)",
		},
		{
			HubCode: "KRK", HubCity: "Krakow", DestCity: "Ostrava",
			StaticGroundEUR: 8, Overnight: false,
			Notes: "Bus KRK→OSR (~2h)",
		},
	},
	// Portugal
	"FAO": {
		{
			HubCode: "LIS", HubCity: "Lisbon", DestCity: "Faro",
			StaticGroundEUR: 20, Overnight: false,
			Notes: "Bus/train LIS→FAO (~3.5h)",
		},
	},
	// Greece
	"JMK": {
		{
			HubCode: "ATH", HubCity: "Athens", DestCity: "Mykonos",
			StaticGroundEUR: 30, Overnight: false,
			Notes: "Ferry ATH (Piraeus)→JMK (~5h)",
		},
	},
	"JSI": {
		{
			HubCode: "ATH", HubCity: "Athens", DestCity: "Skiathos",
			StaticGroundEUR: 35, Overnight: false,
			Notes: "Ferry ATH (Piraeus)→JSI (~4h)",
		},
	},
	// Italy
	"BRI": {
		{
			HubCode: "NAP", HubCity: "Naples", DestCity: "Bari",
			StaticGroundEUR: 20, Overnight: false,
			Notes: "FlixBus NAP→BRI (~4h)",
		},
	},
	// Germany
	"NUE": {
		{
			HubCode: "MUC", HubCity: "Munich", DestCity: "Nuremberg",
			StaticGroundEUR: 15, Overnight: false,
			Notes: "Train MUC→NUE (~1h10)",
		},
	},
}

// openJawGroundCandidate is a flight to a hub with a connecting ground leg,
// priced for the party.
type openJawGroundCandidate struct {
	hub    nearbyHub
	flight tripLeg
	ground tripLeg
	price  float64
}

// detectMultiModalOpenJawGround checks whether flying to a nearby hub airport
// and completing the journey by ground transport is cheaper than flying directly
// to the destination.
//
// An overnight leg's hotel night is mentioned, never priced (#819).
// Threshold: at least 50 in the requested currency.
func detectMultiModalOpenJawGround(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() {
		return nil
	}

	hubs, ok := nearbyHubs[in.Destination]
	if !ok {
		return nil
	}

	currency := in.target()
	ch := make(chan openJawGroundCandidate, len(hubs))
	var wg sync.WaitGroup

	for _, h := range hubs {
		h := h
		wg.Add(1)
		go func() {
			defer wg.Done()

			f, g, price := in.connect(in.flightLegs(ctx, in.Origin, h.HubCode, in.Date), func(day string) []tripLeg {
				return in.groundLegs(ctx, h.HubCity, h.DestCity, day, "")
			})
			ch <- openJawGroundCandidate{hub: h, flight: f, ground: g, price: price}
		}()
	}

	wg.Wait()
	close(ch)

	var hacks []Hack
	for c := range ch {
		if !in.saves(c.price, 50) {
			continue
		}

		overnightNote := ""
		if c.hub.Overnight {
			overnightNote = " (the overnight leg also skips a hotel night)"
		}

		ground, who := in.groundFare(c.ground.price)
		hacks = append(hacks, Hack{
			Type:     "multimodal_open_jaw_ground",
			Title:    fmt.Sprintf("Fly to %s, complete journey to %s by ground", c.hub.HubCity, cityFromCode(in.Destination)),
			Currency: currency,
			Price:    c.price,
			Description: fmt.Sprintf(
				"Flight %s→%s (%.0f %s) + ground %s→%s (%.0f %s%s) =%.0f %s in total%s; the fare %s→%s is %.0f %s.",
				in.Origin, c.hub.HubCode, c.flight.price, currency,
				c.hub.HubCity, c.hub.DestCity, ground, currency, who,
				c.price, currency, overnightNote,
				in.Origin, in.Destination, in.NaivePrice, currency,
			),
			Risks: []string{
				"Two separate bookings — if the flight is delayed you may miss your ground connection",
				"Ground leg adds travel time; plan accordingly",
				"Checked luggage complicates ground connections — prefer carry-on",
			},
			Steps: []string{
				fmt.Sprintf("Book flight %s→%s on %s (%s %.0f)", in.Origin, c.hub.HubCode, in.Date, currency, c.flight.price),
				fmt.Sprintf("Ground transfer on %s, at least 3 hours after landing: %s", c.ground.date(), c.hub.Notes),
				fmt.Sprintf("Arrive at %s (%s %.0f%s for the ground leg)", c.hub.DestCity, currency, ground, who),
			},
			Citations: []string{
				googleFlightsURL(c.hub.HubCode, in.Origin, in.Date),
			},
		})
	}

	return hacks
}
