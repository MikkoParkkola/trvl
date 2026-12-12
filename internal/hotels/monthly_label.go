package hotels

import (
	"fmt"
	"strings"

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

// MaxPlausibleNightlyPrice is the EUR-equivalent price above which a row is a
// data error. It targets errors, not luxury: real suites above 10,000 EUR a
// night exist and must stay.
const MaxPlausibleNightlyPrice = 100_000

// dropImplausiblePrices removes rows whose price is a data error and counts
// them. A negative price is wrong in any currency. The ceiling applies only to
// a known euro figure: a row in another currency has no EUR-equivalent here
// (2,000,000 yen is a real price), so it skips the ceiling. A monthly rent is
// judged by its per-night figure (annotateMonthlyRows sets it), never as a
// night's price. A zero price means unpriced and stays; it is shown as such.
func dropImplausiblePrices(in []models.HotelResult) ([]models.HotelResult, int) {
	kept := make([]models.HotelResult, 0, len(in))
	for _, h := range in {
		if h.Price < 0 {
			continue
		}
		nightly := h.Price
		if h.PerNightKey > 0 {
			nightly = h.PerNightKey
		}
		if strings.EqualFold(strings.TrimSpace(h.Currency), "EUR") && nightly > MaxPlausibleNightlyPrice {
			continue
		}
		kept = append(kept, h)
	}
	return kept, len(in) - len(kept)
}

// ImplausibleOmittedNote says how many hotels a list left out for a price that
// is a data error; empty when none.
func ImplausibleOmittedNote(n int) string {
	if n <= 0 {
		return ""
	}
	noun := "hotels"
	if n == 1 {
		noun = "hotel"
	}
	return fmt.Sprintf("Left out %d %s with an implausible price (negative or above %d EUR a night), which is a data error.", n, noun, MaxPlausibleNightlyPrice)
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
