package hacks

import (
	"context"
	"fmt"
)

// nearbyAirports lists airports within ~500 km of a given origin, together
// with an estimated ground-transit cost (EUR) and travel time (minutes).
// Only airports where the positioning benefit is plausibly significant are listed.
var nearbyAirports = map[string][]nearbyEntry{
	// New York and the Bay Area: the operators' one-way fares of January 2027
	// (AirTrain, MTA, NJ Transit, BART), in euros.
	"JFK": {
		{"EWR", "Newark", 27, 120, "AirTrain, subway and NJ Transit JFK→EWR"},
		{"LGA", "New York LaGuardia", 11, 75, "AirTrain, subway and the free LaGuardia Link bus JFK→LGA"},
	},
	"LGA": {
		{"JFK", "New York JFK", 11, 75, "AirTrain, subway and the free LaGuardia Link bus LGA→JFK"},
		{"EWR", "Newark", 19, 105, "LaGuardia Link bus, subway and NJ Transit LGA→EWR"},
	},
	"EWR": {
		{"JFK", "New York JFK", 27, 120, "AirTrain, subway and NJ Transit EWR→JFK"},
		{"LGA", "New York LaGuardia", 19, 105, "LaGuardia Link bus, subway and NJ Transit EWR→LGA"},
	},
	"SFO": {
		{"OAK", "Oakland", 20, 75, "BART SFO→OAK"},
	},
	"OAK": {
		{"SFO", "San Francisco", 20, 75, "BART OAK→SFO"},
	},
	"HEL": {
		{"TLL", "Tallinn", 30, 90, "Ferry HEL→TLL (~2.5h) + bus to airport"},
		{"RIX", "Riga", 55, 210, "Bus/ferry HEL→TLL→RIX (~4h total)"},
		{"VNO", "Vilnius", 70, 360, "Bus HEL→TLL→RIX→VNO (~7h total)"},
	},
	"AMS": {
		{"EIN", "Eindhoven", 20, 75, "Train AMS Centraal→Eindhoven (1h15)"},
		{"BRU", "Brussels", 25, 90, "Train AMS→BRU (1h45)"},
		{"DUS", "Dusseldorf", 20, 120, "Train AMS→DUS (2h)"},
		{"ANR", "Antwerp", 15, 60, "Train AMS→ANR (1h)"},
		{"MST", "Maastricht", 15, 90, "Bus AMS→MST (1h30)"},
	},
	"LHR": {
		{"STN", "London Stansted", 10, 60, "National Express bus LHR→STN (1h)"},
		{"LGW", "London Gatwick", 10, 60, "Bus/train LHR→LGW (1h)"},
		{"LTN", "London Luton", 10, 60, "Bus LHR→LTN (1h)"},
		{"SEN", "Southend", 10, 90, "Bus LHR→SEN (1h30)"},
		{"BRS", "Bristol", 25, 120, "Coach LHR→BRS (2h)"},
	},
	"CDG": {
		{"ORY", "Paris Orly", 10, 60, "RER B + Orlyval CDG→ORY (1h)"},
		{"BVA", "Beauvais", 20, 90, "Shuttle bus CDG→BVA (1h30)"},
	},
	"BCN": {
		{"GRO", "Girona", 15, 90, "Bus BCN→Girona (1h30)"},
		{"REU", "Reus", 15, 90, "Bus BCN→Reus (1h30)"},
	},
	"MAD": {
		{"VLL", "Valladolid", 20, 90, "Train/bus MAD→VLL (1h30)"},
	},
	"FCO": {
		{"CIA", "Rome Ciampino", 0, 40, "Bus FCO→CIA (40 min)"},
		{"NAP", "Naples", 25, 120, "Train FCO→NAP (2h)"},
	},
	"MUC": {
		{"NUE", "Nuremberg", 20, 90, "Train MUC→NUE (1h15)"},
		{"FMM", "Memmingen", 15, 75, "Bus MUC→FMM (1h15)"},
	},
	"CPH": {
		{"MMX", "Malmo", 10, 40, "Train CPH→MMX (35 min; cross the Oresund)"},
		{"GOT", "Gothenburg", 20, 180, "Train CPH→GOT (3h)"},
		{"ARN", "Stockholm", 30, 300, "Train CPH→ARN (5h)"},
	},
	"ARN": {
		{"CPH", "Copenhagen", 30, 300, "Train ARN→CPH (5h)"},
		{"GOT", "Gothenburg", 20, 180, "Train ARN→GOT (3h)"},
	},
	"OSL": {
		{"TRF", "Sandefjord (Torp)", 15, 90, "Bus OSL→TRF (1h30)"},
	},
}

type nearbyEntry struct {
	Code        string
	City        string
	GroundCost  float64 // EUR
	GroundMins  int
	Description string
}

// detectPositioning checks whether flying from a nearby airport is cheaper
// even after adding ground-transit costs.
func detectPositioning(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() {
		return nil
	}

	var hacks []Hack
	for _, entry := range nearbyAirports[in.Origin] {
		// Ground fares are asked only where the flight alone already saves.
		if !in.saves(in.fare(ctx, entry.Code, in.Destination, in.Date, ""), 10) {
			continue
		}
		g, f, price := in.groundThenFly(ctx, cityFromCode(in.Origin), entry.City, "", entry.Code)
		if !in.saves(price, 10) { // require at least 10 units net saving
			continue
		}

		transit, who := in.groundFare(g.price)
		hacks = append(hacks, Hack{
			Type:     "positioning",
			Title:    "Positioning flight via " + entry.City,
			Currency: in.target(),
			Price:    price,
			Description: fmt.Sprintf(
				"Fly from %s (%s) instead of %s: flight %.0f + transit %.0f%s = %s %.0f in total; the fare from %s is %.0f.",
				entry.Code, entry.City, in.Origin,
				f.price, transit, who, in.target(), price, in.Origin, in.NaivePrice,
			),
			Risks: []string{
				"Ground transit adds travel time — budget extra time to reach " + entry.City,
				"Ground transit schedules may not align perfectly with flight times",
				"Ground transport disruptions (strikes, traffic) may cause you to miss the flight",
			},
			Steps: []string{
				fmt.Sprintf("Travel from %s to %s on %s: %s", in.Origin, entry.City, in.Date, entry.Description),
				fmt.Sprintf("Search flights %s→%s on %s", entry.Code, in.Destination, f.date()),
				"Allow at least 3 hours between arrival and the flight",
			},
			Citations: []string{
				googleFlightsURL(in.Destination, entry.Code, f.date()),
			},
		})
	}

	return hacks
}
