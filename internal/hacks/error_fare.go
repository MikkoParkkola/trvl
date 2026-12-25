package hacks

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// expectedPriceRange is the lowest EUR price one traveller normally pays for a
// route class. A price below it suggests a flash sale, below half an error fare.
type expectedPriceRange struct {
	floorEUR float64
	label    string
}

// routePriceRanges maps route distance brackets to expected price ranges.
// Based on European market data (EUR, economy, round-trip).
var routePriceRanges = []struct {
	maxDistKm int
	oneway    expectedPriceRange
	roundtrip expectedPriceRange
}{
	{maxDistKm: 1000, // short-haul (HEL→ARN, AMS→LHR)
		oneway:    expectedPriceRange{floorEUR: 15, label: "short-haul"},
		roundtrip: expectedPriceRange{floorEUR: 25, label: "short-haul"},
	},
	{maxDistKm: 2500, // medium-haul (HEL→BCN, AMS→ATH)
		oneway:    expectedPriceRange{floorEUR: 30, label: "medium-haul"},
		roundtrip: expectedPriceRange{floorEUR: 50, label: "medium-haul"},
	},
	{maxDistKm: 5000, // long-haul European (HEL→IST, LHR→TLV)
		oneway:    expectedPriceRange{floorEUR: 60, label: "long-haul"},
		roundtrip: expectedPriceRange{floorEUR: 100, label: "long-haul"},
	},
	{maxDistKm: 10000, // intercontinental (HEL→JFK, AMS→BKK)
		oneway:    expectedPriceRange{floorEUR: 150, label: "intercontinental"},
		roundtrip: expectedPriceRange{floorEUR: 250, label: "intercontinental"},
	},
	{maxDistKm: math.MaxInt32, // ultra-long-haul (HEL→SYD, AMS→NRT)
		oneway:    expectedPriceRange{floorEUR: 200, label: "ultra-long-haul"},
		roundtrip: expectedPriceRange{floorEUR: 350, label: "ultra-long-haul"},
	},
}

// CheckErrorFare is an exported lightweight check for use by the optimizer.
// price is for one traveller. It returns the hack type ("error_fare" or "flash_sale") and ok=true when
// the price is anomalously low for the route distance. Returns "", false
// when the price is normal or the airports are unknown.
func CheckErrorFare(origin, dest string, price float64, isRoundTrip bool) (hackType string, ok bool) {
	if origin == "" || dest == "" || price <= 0 {
		return "", false
	}

	origin = strings.ToUpper(origin)
	dest = strings.ToUpper(dest)

	lat1, lon1, ok1 := models.AirportCoords(origin)
	lat2, lon2, ok2 := models.AirportCoords(dest)
	if !ok1 || !ok2 {
		return "", false
	}

	dist := haversineKm(lat1, lon1, lat2, lon2)

	var expected expectedPriceRange
	for _, r := range routePriceRanges {
		if int(dist) <= r.maxDistKm {
			if isRoundTrip {
				expected = r.roundtrip
			} else {
				expected = r.oneway
			}
			break
		}
	}

	if expected.floorEUR <= 0 {
		return "", false
	}

	errorThreshold := expected.floorEUR * 0.5
	flashThreshold := expected.floorEUR

	if price >= flashThreshold {
		return "", false
	}
	if price <= errorThreshold {
		return "error_fare", true
	}
	return "flash_sale", true
}

// detectErrorFare fires when the NaivePrice is significantly below the
// expected floor for the route distance. Error fares are mispriced tickets
// that airlines sometimes honour — they should be booked immediately.
// Purely advisory — zero API calls.
func detectErrorFare(ctx context.Context, in DetectorInput) []Hack {
	if !in.valid() || in.NaivePrice <= 0 {
		return nil
	}

	origin := strings.ToUpper(in.Origin)
	dest := strings.ToUpper(in.Destination)

	// Calculate great-circle distance.
	lat1, lon1, ok1 := models.AirportCoords(origin)
	lat2, lon2, ok2 := models.AirportCoords(dest)
	if !ok1 || !ok2 {
		return nil // unknown airports — can't classify route
	}

	dist := haversineKm(lat1, lon1, lat2, lon2)

	isRoundTrip := in.ReturnDate != ""

	// Find the matching price range.
	var expected expectedPriceRange
	for _, r := range routePriceRanges {
		if int(dist) <= r.maxDistKm {
			if isRoundTrip {
				expected = r.roundtrip
			} else {
				expected = r.oneway
			}
			break
		}
	}

	if expected.floorEUR <= 0 {
		return nil
	}

	// The limits are for one traveller, NaivePrice is for the whole party.
	price := in.NaivePrice / float64(in.party())

	// price is already denominated in the caller's
	// requested currency (see DetectorInput.NaivePrice / DetectorInput.Currency
	// contract) — it must NOT be converted again from EUR, or every non-EUR
	// request would show a double-converted figure. But the classification
	// thresholds below (errorThreshold/flashThreshold) start out as fixed EUR
	// constants, so THEY must be converted into the target currency before
	// being compared against price — otherwise a target-currency price is
	// compared against a raw EUR threshold, and for e.g. JPY (large nominal
	// values) the detector silently never fires.
	target := strings.ToUpper(strings.TrimSpace(in.currency()))
	if target == "" {
		target = "EUR"
	}

	// Convert the fixed EUR classification constants into the target
	// currency before any comparison against price. If we can't honestly
	// convert, suppress the whole detector rather than compare a
	// target-currency price against a mislabeled EUR threshold.
	convFloor, fok := convertCurrency(ctx, expected.floorEUR, "EUR", target)
	if !fok {
		return nil
	}

	// Error fare threshold: price is below 50% of the floor for this route class.
	// This is aggressive — we want to catch genuine anomalies, not just sales.
	errorThreshold := convFloor * 0.5
	// Flash sale threshold: price is below the floor but above the error threshold.
	flashThreshold := convFloor

	if price >= flashThreshold {
		return nil // price is normal
	}

	tripType := "one-way"
	if isRoundTrip {
		tripType = "round-trip"
	}
	// Only the fare itself was seen. The limits are table values, so the text
	// names no typical price and no percentage.
	fare := fmt.Sprintf("%s %.0f", target, in.NaivePrice)
	if in.party() > 1 {
		fare += fmt.Sprintf(" in total for %d travellers", in.party())
	}
	seen := fmt.Sprintf("%s, unusually low for this %s %s route (%.0f km)", fare, expected.label, tripType, dist)

	if price <= errorThreshold {
		// Likely error fare — book immediately.
		return []Hack{{
			Type:  "error_fare",
			Title: "Possible error fare: " + seen,
			Description: seen + ". " +
				"This may be an error fare — airlines sometimes honour mispriced tickets. Book immediately if interested.",
			Currency: target,
			Steps: []string{
				"Book immediately — error fares get corrected within hours",
				"Pay with a card that has travel protection (chargeback if cancelled)",
				"Do not call the airline to ask about the price — they may cancel",
				"Book directly on the airline website for better protection",
			},
			Risks: []string{
				"Airline may cancel the ticket and refund within 24-48h",
				"Some airlines have 'obvious error' clauses in their ToS",
				"EU regulation 261/2004 may protect you if the airline cancels",
			},
		}}
	}

	// Flash sale — unusually cheap but not error-level.
	return []Hack{{
		Type:  "flash_sale",
		Title: "Flash sale: " + seen,
		Description: seen + ". " +
			"This is likely a legitimate flash sale or promotional fare — good deal, book soon.",
		Currency: target,
		Steps: []string{
			"Book soon — flash sale inventory is limited",
			"Check if the fare includes baggage or is basic economy",
			"Compare with nearby dates — the sale may apply to a date range",
		},
		Risks: []string{
			"Basic economy fares may exclude seat selection and carry-on",
			"Flash sales are often non-refundable and non-changeable",
		},
	}}
}
