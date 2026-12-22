package main

import (
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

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

// printUnrankedFares prints the fares that had no usable rate, below the
// table; omitted is how many more the bounded list holds back.
func printUnrankedFares(unranked []models.FlightResult, omitted int) {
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
	if omitted > 0 {
		fmt.Printf("  ... and %d more not listed\n", omitted)
	}
}
