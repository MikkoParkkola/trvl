package hacks

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// routeType classifies the nature of a flight route for advance-purchase
// window analysis.
type routeType int

const (
	routeEuropeanShort    routeType = iota // <3h / <2500km
	routeEuropeanLong                      // transatlantic / >5h / >2500km
	routeBudgetCarrier                     // Ryanair, Wizz, easyJet served
	routeHolidaySeasonal                   // Greek islands, Canaries, ski resorts Dec-Mar
	routeWeekendCityBreak                  // Fri-Sun trip
)

// purchaseWindow defines the optimal advance-purchase range (in days) for
// a route type.
type purchaseWindow struct {
	optimalMin  int // earliest recommended booking (days ahead)
	optimalMax  int // latest recommended booking (days ahead)
	spikeInside int // prices spike when fewer than this many days ahead
	label       string
}

// optimalWindows maps route types to their optimal advance-purchase windows.
var optimalWindows = map[routeType]purchaseWindow{
	routeEuropeanShort:    {optimalMin: 21, optimalMax: 56, spikeInside: 14, label: "European short-haul"},
	routeEuropeanLong:     {optimalMin: 42, optimalMax: 112, spikeInside: 28, label: "European long-haul / transatlantic"},
	routeBudgetCarrier:    {optimalMin: 28, optimalMax: 70, spikeInside: 14, label: "budget carrier route"},
	routeHolidaySeasonal:  {optimalMin: 56, optimalMax: 112, spikeInside: 28, label: "holiday/seasonal destination"},
	routeWeekendCityBreak: {optimalMin: 21, optimalMax: 42, spikeInside: 14, label: "weekend city break"},
}

// budgetCarrierAirports lists airports heavily served by Ryanair, Wizz Air, or
// easyJet. Used for route classification when we can't identify the carrier.
var budgetCarrierAirports = map[string]bool{
	"STN": true, "LTN": true, "BVA": true, "HHN": true, "NYO": true,
	"CRL": true, "EIN": true, "GRO": true, "REU": true, "CIA": true,
	"BGY": true, "TSF": true, "WMI": true, "BUD": true, "KTW": true,
	"GDN": true, "WRO": true, "RZE": true, "SOF": true, "CLJ": true,
	"OTP": true, "BEG": true, "SKG": true, "KUN": true, "RIX": true,
	"TLL": true, "VNO": true, "DEB": true,
}

// holidayDestinations lists IATA codes for seasonal/holiday destinations where
// demand-driven pricing dominates.
var holidayDestinations = map[string]bool{
	// Greek islands
	"JMK": true, "JTR": true, "RHO": true, "CFU": true, "CHQ": true,
	"ZTH": true, "KGS": true, "HER": true, "JKH": true, "SMI": true,
	"PAS": true, "MJT": true, "SKU": true, "JSI": true,
	// Canary Islands
	"TFS": true, "LPA": true, "ACE": true, "FUE": true, "SPC": true,
	// Balearic Islands
	"PMI": true, "MAH": true, "IBZ": true,
	// Ski resort airports (Alps)
	"INN": true, "SZG": true, "GVA": true, "LYS": true, "TRN": true,
	"BRN": true, "FMM": true,
	// Turkish coast
	"AYT": true, "DLM": true, "BJV": true, "ADB": true,
	// Croatian coast
	"DBV": true, "SPU": true, "PUY": true, "ZAD": true,
}

// skiSeasonMonths defines when ski season pricing applies (December-March).
var skiSeasonMonths = map[time.Month]bool{
	time.December: true, time.January: true, time.February: true, time.March: true,
}

// skiAirports lists airports near major ski resorts.
var skiAirports = map[string]bool{
	"INN": true, "SZG": true, "GVA": true, "LYS": true, "TRN": true,
	"BRN": true, "FMM": true, "MUC": true, "ZRH": true, "BGY": true,
}

// detectAdvancePurchase checks if the booking timing is optimal for the route type.
func detectAdvancePurchase(_ context.Context, in DetectorInput) []Hack {
	if !in.valid() || in.Date == "" {
		return nil
	}

	depart, err := parseDate(in.Date)
	if err != nil {
		return nil
	}

	daysAhead := int(time.Until(depart).Hours() / 24)
	if daysAhead < 0 {
		return nil // departure is in the past
	}

	rt := classifyRoute(in.Origin, in.Destination, depart, in.ReturnDate)
	window := optimalWindows[rt]

	// Timing is optimal — nothing to report.
	if daysAhead >= window.optimalMin && daysAhead <= window.optimalMax {
		return nil
	}

	currency := in.currency()

	if daysAhead > window.optimalMax {
		// Booking too early.
		weeksUntilOptimal := (daysAhead - window.optimalMax + 6) / 7 // ceiling weeks
		optimalDate := time.Now().AddDate(0, 0, daysAhead-window.optimalMax)

		return []Hack{{
			Type:     "advance_purchase",
			Title:    fmt.Sprintf("Too early to book — wait %d more weeks", weeksUntilOptimal),
			Currency: currency,
			Savings:  0, // advisory, no concrete savings estimate
			Description: fmt.Sprintf(
				"For %s routes, the optimal booking window is %d-%d weeks before departure. "+
					"Booking now (%d weeks ahead) is too early — prices may not reflect final availability. "+
					"Wait until around %s for the best fares.",
				window.label, window.optimalMin/7, window.optimalMax/7,
				daysAhead/7, optimalDate.Format("2006-01-02"),
			),
			Risks: []string{
				"Waiting risks prices rising if demand is unusually high",
				"Popular routes may sell out of cheap fare buckets early",
			},
			Steps: []string{
				fmt.Sprintf("Set a reminder to search %s→%s around %s",
					in.Origin, in.Destination, optimalDate.Format("2006-01-02")),
				"Use Google Flights price tracking to monitor fare trends",
				"Book when the price enters your target range within the optimal window",
			},
		}}
	}

	// Booking too late.
	if daysAhead < window.spikeInside {
		// Very late — prices are likely inflated.
		return []Hack{{
			Type:     "advance_purchase",
			Title:    "Last-minute booking — prices likely inflated",
			Currency: currency,
			Savings:  0,
			Description: fmt.Sprintf(
				"For %s routes, prices typically spike inside %d weeks of departure. "+
					"At %d days out, you're in the most expensive booking window. "+
					"Book now if you must travel, or consider alternative dates/routes.",
				window.label, window.spikeInside/7, daysAhead,
			),
			Risks: []string{
				"Prices will likely only increase from here",
				"Fewer seat options remaining",
			},
			Steps: []string{
				"Book now if this date is fixed — waiting further will not help",
				"Check nearby airports for potentially cheaper last-minute fares",
				"Consider flexible dates ±1-2 days for lower prices",
				fmt.Sprintf("For future trips, aim to book %s routes %d-%d weeks ahead",
					window.label, window.optimalMin/7, window.optimalMax/7),
			},
		}}
	}

	// Late but not yet in spike zone.
	return []Hack{{
		Type:     "advance_purchase",
		Title:    fmt.Sprintf("Book soon — only %d days until departure", daysAhead),
		Currency: currency,
		Savings:  0,
		Description: fmt.Sprintf(
			"For %s routes, the optimal booking window is %d-%d weeks ahead. "+
				"At %d days out, you're past the sweet spot. Prices may still be reasonable "+
				"but will spike inside %d weeks. Book within the next few days.",
			window.label, window.optimalMin/7, window.optimalMax/7,
			daysAhead, window.spikeInside/7,
		),
		Risks: []string{
			"Prices increase as departure approaches",
			"Cheap fare buckets may already be sold out",
		},
		Steps: []string{
			fmt.Sprintf("Search %s→%s now and compare current prices", in.Origin, in.Destination),
			"Book within the next 2-3 days to avoid further price increases",
			"Check nearby dates — midweek departures may still have good availability",
		},
	}}
}

// classifyRoute determines the route type based on origin, destination,
// distance, and travel dates.
func classifyRoute(origin, destination string, depart time.Time, returnDate string) routeType {
	// Check for weekend city break (Fri-Sun).
	if returnDate != "" {
		ret, err := parseDate(returnDate)
		if err == nil {
			if depart.Weekday() == time.Friday && ret.Weekday() == time.Sunday {
				return routeWeekendCityBreak
			}
		}
	}

	// Check for holiday/seasonal destinations.
	if holidayDestinations[destination] {
		// Ski resorts are seasonal only in Dec-Mar.
		if skiAirports[destination] && !skiSeasonMonths[depart.Month()] {
			// Not ski season — fall through to distance-based classification.
		} else {
			return routeHolidaySeasonal
		}
	}

	// Check for budget carrier airports.
	if budgetCarrierAirports[origin] || budgetCarrierAirports[destination] {
		return routeBudgetCarrier
	}

	// Distance-based classification.
	dist := airportDistanceKm(origin, destination)
	if dist > 0 && dist > 2500 {
		return routeEuropeanLong
	}

	return routeEuropeanShort
}

// airportDistanceKm returns the great-circle distance between two airports
// in kilometres. Returns 0 if either airport is unknown.
func airportDistanceKm(a, b string) float64 {
	lat1, lon1, okA := models.AirportCoords(a)
	lat2, lon2, okB := models.AirportCoords(b)
	if !okA || !okB {
		return 0
	}
	return haversineKm(lat1, lon1, lat2, lon2)
}

// haversineKm returns the great-circle distance in kilometres between two
// lat/lon points (degrees).
func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKm = 6371.0
	dLat := (lat2 - lat1) * math.Pi / 180
	dLon := (lon2 - lon1) * math.Pi / 180
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180)*math.Cos(lat2*math.Pi/180)*
			math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusKm * c
}

// isUpperIATA returns true if s is a 3-letter uppercase string (IATA code format).
func isUpperIATA(s string) bool {
	if len(s) != 3 {
		return false
	}
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}
