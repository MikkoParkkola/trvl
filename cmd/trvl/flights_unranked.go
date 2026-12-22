package main

import (
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// cheapestPricedFlight is the index of the cheapest fare that has a price, or
// -1 when none has: an unpriced first row is not the cheapest.
func cheapestPricedFlight(list []models.FlightResult) int {
	best := -1
	for i, f := range list {
		if f.Price > 0 && (best < 0 || f.Price < list[best].Price) {
			best = i
		}
	}
	return best
}

// convertedPriceCell is the price cell of a fare. A fare converted into the
// ranking currency reads "~EUR 108 (USD 90)": the converted amount, then what
// the source quoted.
func convertedPriceCell(f models.FlightResult) string {
	cell := formatPrice(f.Price, f.Currency)
	if f.OriginalPrice > 0 && f.OriginalCurrency != "" && f.Price > 0 {
		return fmt.Sprintf("~%s (%s)", cell, formatPrice(f.OriginalPrice, f.OriginalCurrency))
	}
	return cell
}

// printUnrankedFares lists the fares a search could not put in the ranking
// currency, apart from the table and its cheapest line.
func printUnrankedFares(unranked []models.FlightResult) {
	if len(unranked) == 0 {
		return
	}
	fmt.Println()
	fmt.Println("Not compared (no currency, or no exchange rate to the ranking currency):")
	for _, f := range unranked {
		line := formatPrice(f.Price, f.Currency)
		if f.Currency == "" {
			line = fmt.Sprintf("%.0f (no currency)", f.Price)
		}
		if label := strings.TrimSpace(flightProviderLabel(f) + " " + flightRoute(f)); label != "" {
			line += "  " + label
		}
		fmt.Println("  " + line)
	}
}
