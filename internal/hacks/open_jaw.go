package hacks

import (
	"context"
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// openJawAlternates lists nearby airports that are reasonable alternate return
// points for an open-jaw itinerary. Keyed by the destination airport: if
// you fly OUT→DEST, you could return from one of these instead.
var openJawAlternates = map[string][]string{
	"PRG": {"BRU", "AMS", "FRA", "VIE", "MUC"},
	"AMS": {"BRU", "FRA", "CDG", "DUS"},
	"CDG": {"BRU", "AMS", "FRA"},
	"BCN": {"MAD", "GRO", "REU"},
	"MAD": {"BCN", "LIS", "VLC"},
	"LIS": {"OPO", "MAD"},
	"FCO": {"MXP", "CIA", "NAP"},
	"MXP": {"FCO", "BGY", "TRN"},
	"MUC": {"NUE", "FMM", "FRA"},
	"FRA": {"MUC", "DUS", "CGN"},
	"BER": {"HAM", "FRA"},
	"VIE": {"PRG", "BUD", "BRN"},
	"BUD": {"VIE", "PRG", "KRK"},
	"WAW": {"KRK", "WRO", "GDN"},
	"CPH": {"GOT", "ARN", "MMX"},
	"ARN": {"CPH", "GOT"},
	"OSL": {"BGO", "SVG"},
	"ATH": {"SKG", "HER"},
	"IST": {"SAW", "ESB"},
	"DUB": {"ORK", "SNN"},
}

// detectOpenJaw detects open-jaw opportunities: fly into city A, return from
// city B. When one end is the user's home airport this is particularly powerful
// because the return ticket from home is not needed.
func detectOpenJaw(ctx context.Context, in DetectorInput) []Hack {
	if !in.priceable() || in.ReturnDate == "" {
		return nil
	}

	prefs, _ := preferences.Load()

	// Check if origin is a home airport — the strongest open-jaw signal.
	isHome := isHomeAirport(in.Origin, prefs)

	// Require at least 20 saved, or strong home-airport signal.
	minSaving := 20.0
	if isHome {
		minSaving = 10.0
	}

	alts := openJawAlternates[in.Destination]
	if len(alts) == 0 {
		return nil
	}
	currency := in.target()

	// One-way outbound (origin → destination).
	owOutPrice := in.fare(ctx, in.Origin, in.Destination, in.Date, "")
	if !in.saves(owOutPrice, minSaving) {
		return nil
	}

	type candidate struct {
		alt            string
		ground, flight tripLeg
		price          float64
	}
	results := make(chan candidate, len(alts))

	// Each alternate return city: ground transport there and a connecting
	// flight home, both on the return date.
	for _, alt := range alts {
		alt := alt
		go func() {
			c := candidate{alt: alt}
			defer func() { results <- c }()
			// Ground fares are asked only where the flights alone already save.
			if alt == in.Origin || !in.saves(in.total([]float64{owOutPrice, in.fare(ctx, alt, in.Origin, in.ReturnDate, "")}, nil), minSaving) {
				return
			}
			rides := in.groundLegs(ctx, cityFromCode(in.Destination), cityFromCode(alt), in.ReturnDate, "")
			c.ground, c.flight, _ = in.connect(rides, func(day string) []tripLeg {
				if day != in.ReturnDate {
					return nil
				}
				return in.flightLegs(ctx, alt, in.Origin, day)
			})
			c.price = in.total([]float64{owOutPrice, c.flight.price}, []float64{c.ground.price})
		}()
	}

	var hacks []Hack
	for range alts {
		res := <-results
		if !in.saves(res.price, minSaving) {
			continue
		}

		transit, who := in.groundFare(res.ground.price)
		h := Hack{
			Type:     "open_jaw",
			Title:    fmt.Sprintf("Open-jaw: fly into %s, return from %s", in.Destination, res.alt),
			Currency: currency,
			Price:    res.price,
			Description: fmt.Sprintf(
				"Fly %s→%s one-way (%.0f) + travel to %s (%.0f%s) + fly %s→%s (%.0f) = %s %.0f in total; the round trip is %.0f. Lets you visit two areas.",
				in.Origin, in.Destination, owOutPrice,
				res.alt, transit, who, res.alt, in.Origin, res.flight.price,
				currency, res.price, in.NaivePrice,
			),
			Risks: []string{
				"You must make your own way from " + in.Destination + " to " + res.alt + " (train/bus)",
				"One-way tickets may have different fare conditions than round-trips",
				"Prices are for separate bookings — lock in both at the same time",
			},
			Steps: []string{
				fmt.Sprintf("Book one-way %s→%s on %s (%s %.0f)", in.Origin, in.Destination, in.Date, currency, owOutPrice),
				fmt.Sprintf("Travel from %s to %s by ground transport on %s, arriving at least 3 hours before the flight", in.Destination, res.alt, in.ReturnDate),
				fmt.Sprintf("Book one-way %s→%s on %s (%s %.0f)", res.alt, in.Origin, in.ReturnDate, currency, res.flight.price),
			},
			Citations: []string{
				googleFlightsURL(in.Destination, in.Origin, in.Date),
				googleFlightsURL(in.Origin, res.alt, in.ReturnDate),
			},
		}
		hacks = append(hacks, h)
	}

	return hacks
}

// isHomeAirport returns true when the given airport code is in the user's home airports.
func isHomeAirport(code string, prefs *preferences.Preferences) bool {
	if prefs == nil {
		return false
	}
	for _, ha := range prefs.HomeAirports {
		if ha == code {
			return true
		}
	}
	return false
}

// groundCostBetween returns a conservative estimate (EUR) of ground transport
// cost between two nearby airports/cities.
func groundCostBetween(from, to string) float64 {
	// Known short ground connections.
	pairs := map[[2]string]float64{
		{"PRG", "BRN"}: 10,
		{"PRG", "VIE"}: 15,
		{"VIE", "BUD"}: 15,
		{"AMS", "BRU"}: 20,
		{"AMS", "FRA"}: 25,
		{"AMS", "DUS"}: 20,
		{"BCN", "MAD"}: 30,
		{"FCO", "MXP"}: 30,
		{"CPH", "ARN"}: 30,
		{"CPH", "GOT"}: 20,
	}
	if v, ok := pairs[[2]string{from, to}]; ok {
		return v
	}
	if v, ok := pairs[[2]string{to, from}]; ok {
		return v
	}
	// Default: assume EUR 25 for any nearby pair.
	return 25
}
