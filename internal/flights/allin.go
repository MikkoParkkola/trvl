package flights

import (
	"context"

	"github.com/MikkoParkkola/trvl/internal/baggage"
)

// AllInCostIn is baggage.AllInCost for a fare in any currency. The baggage
// package states its fees in euro, so a fare in another currency gets the
// adjustment (a fee added, or a benefit taken off) converted at the search's
// rate into the fare's currency before it is applied; adding euro to dollars
// would rank the fare by a number that is not a price. ok is false when the
// adjustment is not zero and cannot be put in the fare's currency (no rate, or
// the fare names no currency): the all-in cost is then unknown, and a caller
// must show it as not available, not fall back to the fare alone or to the raw
// sum.
func AllInCostIn(ctx context.Context, price float64, currency, airlineCode string, needChecked, needCarryOn bool, ff []baggage.FFStatus) (allIn float64, breakdown string, ok bool) {
	allIn, breakdown = baggage.AllInCost(price, airlineCode, needChecked, needCarryOn, ff)
	adjustment := allIn - price
	if adjustment == 0 || currency == carryOnFeeCurrency {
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
	return price + sign*converted, breakdown, true
}
