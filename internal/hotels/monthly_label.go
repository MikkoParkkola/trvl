package hotels

import (
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MonthlyPriceLabel renders a monthly rental's price for a hotel list: the
// rent itself, never a nightly rate, plus the nightly equivalent where the
// provider prorates part-months by day. ok is false for any other row.
func MonthlyPriceLabel(h models.HotelResult) (label string, ok bool) {
	if h.PriceBasis != models.PriceBasisMonthly || h.Price <= 0 {
		return "", false
	}
	period := "/month"
	for _, w := range h.PriceWarnings {
		if w == models.PriceWarningFirstMonthRent {
			period = " first month"
		}
	}
	label = fmt.Sprintf("%.0f %s%s", h.Price, h.Currency, period)
	if h.NightlyEquivalent > 0 {
		label += fmt.Sprintf(" (≈%.0f/night)", h.NightlyEquivalent)
	}
	return label, true
}

// MonthlyRowsNote explains the monthly rentals a hotel list shows; empty when
// it shows none.
func MonthlyRowsNote(hotels []models.HotelResult) string {
	for _, h := range hotels {
		if h.PriceBasis == models.PriceBasisMonthly && h.Price > 0 {
			return "Monthly rentals show their monthly rent. ≈/night is rent × 12 ÷ 365, given only where the provider charges part-months by the day; other listings may bill a part-month as a fortnight or a whole month, so check the listing."
		}
	}
	return ""
}

// MonthlyOmittedNote says how many monthly rentals a hotel list left out and
// why; empty when none.
func MonthlyOmittedNote(n int) string {
	if n <= 0 {
		return ""
	}
	noun := "monthly rentals"
	if n == 1 {
		noun = "monthly rental"
	}
	return fmt.Sprintf("Left out %d %s: their prices are monthly rents, not nightly rates. They are listed for stays of a month or more that meet the listing's minimum stay.", n, noun)
}
