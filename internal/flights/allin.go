package flights

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// euroAmount matches an amount the baggage package writes in euro: "€15".
var euroAmount = regexp.MustCompile(`€(\d+(?:\.\d+)?)`)

// BagsOf is what a flight's own fare says about its bags.
func BagsOf(f models.FlightResult) baggage.FareBags {
	return baggage.FareBags{CabinBag: f.CarryOnIncluded, Checked: f.CheckedBagsIncluded}
}

// AllInCostIn is baggage.AllInCost for a fare in any currency. The baggage
// package states its fees in euro, so a fare in another currency gets the
// adjustment (a fee added, or a benefit taken off) converted at the search's
// rate into the fare's currency before it is applied, and the euro amounts in
// the breakdown are written in the fare's currency too; adding euro to dollars
// would rank the fare by a number that is not a price. ok is false when the
// adjustment is not zero and cannot be put in the fare's currency (no rate, or
// the fare names no currency): the all-in cost is then unknown, and a caller
// must show it as not available, not fall back to the fare alone or to the raw
// sum. price is the total for the party; the adjustment is one traveller's, so
// it is counted once for each, in the total and in the breakdown.
func AllInCostIn(ctx context.Context, price float64, currency, airlineCode string, fare baggage.FareBags, needChecked, needCarryOn bool, ff []baggage.FFStatus, party int) (allIn float64, breakdown string, ok bool) {
	allIn, breakdown = baggage.AllInCost(price, airlineCode, fare, needChecked, needCarryOn, ff)
	adjustment := allIn - price
	if party > 1 {
		adjustment *= float64(party)
		allIn = price + adjustment
		breakdown = euroAmount.ReplaceAllStringFunc(breakdown, func(match string) string {
			amount, err := strconv.ParseFloat(match[len("€"):], 64)
			if err != nil {
				return match
			}
			return "€" + minorUnits(amount*float64(party), carryOnFeeCurrency)
		})
	}
	if adjustment == 0 || strings.EqualFold(currency, carryOnFeeCurrency) {
		return allIn, breakdown, true
	}
	if currency == "" {
		return 0, breakdown, false
	}
	sign := 1.0
	if adjustment < 0 {
		sign, adjustment = -1, -adjustment
	}
	converted, got := flightCurrencyConverter(ctx, adjustment, carryOnFeeCurrency, currency)
	if got != currency || converted <= 0 {
		return 0, breakdown, false
	}
	return price + sign*converted, breakdownIn(ctx, breakdown, currency), true
}

// breakdownIn writes the euro amounts of a baggage breakdown in currency
// ("+€15 carry-on" becomes "+USD 30 carry-on"). An amount with no rate is left
// in euro.
func breakdownIn(ctx context.Context, breakdown, currency string) string {
	return euroAmount.ReplaceAllStringFunc(breakdown, func(match string) string {
		amount, err := strconv.ParseFloat(match[len("€"):], 64)
		if err != nil {
			return match
		}
		converted, got := flightCurrencyConverter(ctx, amount, carryOnFeeCurrency, currency)
		if got != currency || converted <= 0 {
			return match
		}
		return currency + " " + minorUnits(converted, currency)
	})
}

// noDecimalCurrencies are the currencies whose smallest unit is the whole unit;
// threeDecimalCurrencies those whose smallest unit is a thousandth.
var noDecimalCurrencies = map[string]bool{"JPY": true, "KRW": true, "VND": true, "CLP": true, "ISK": true, "UGX": true}
var threeDecimalCurrencies = map[string]bool{"KWD": true, "BHD": true, "OMR": true, "JOD": true, "TND": true, "IQD": true, "LYD": true}

// minorUnits writes an amount to its currency's smallest unit: whole units where
// the currency has no decimals, thousandths where it has three, else cents, with
// no trailing zeros.
func minorUnits(amount float64, currency string) string {
	c := strings.ToUpper(currency)
	if noDecimalCurrencies[c] {
		return strconv.FormatFloat(math.Round(amount), 'f', 0, 64)
	}
	if threeDecimalCurrencies[c] {
		return strconv.FormatFloat(math.Round(amount*1000)/1000, 'f', -1, 64)
	}
	return strconv.FormatFloat(math.Round(amount*100)/100, 'f', -1, 64)
}
