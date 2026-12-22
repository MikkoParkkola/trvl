package flights

import (
	"context"

	"github.com/MikkoParkkola/trvl/internal/baggage"
)

// AllInCostIn is baggage.AllInCost for a fare in any currency. The baggage
// package states its fees in euro, so a fare in another currency gets the fee
// converted at the search's rate into the fare's currency before the two are
// added; adding euro to dollars would rank the fare by a number that is not a
// price. ok is false when the fee has no rate into the fare's currency: the
// all-in cost is then unknown, and a caller must show it as not available, not
// fall back to the fare alone or to the raw sum.
func AllInCostIn(ctx context.Context, price float64, currency, airlineCode string, needChecked, needCarryOn bool, ff []baggage.FFStatus) (allIn float64, breakdown string, ok bool) {
	allIn, breakdown = baggage.AllInCost(price, airlineCode, needChecked, needCarryOn, ff)
	fee := allIn - price
	if fee <= 0 || currency == "" || currency == carryOnFeeCurrency {
		return allIn, breakdown, true
	}
	converted, got := flightCurrencyConverter(ctx, fee, carryOnFeeCurrency, currency)
	if got != currency || converted <= 0 {
		return 0, breakdown, false
	}
	return price + converted, breakdown, true
}
