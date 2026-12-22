package flights

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A book-direct alternative is converted like every fare, held to the budget
// and sorted in with the rest; before, it was appended after the merge in the
// number its pricer gave.
func TestMIK11533_BookDirectAlternativesAreConvertedBudgetedAndSorted(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = failFastRate // 1 USD = 1.2 EUR
	merged := []models.FlightResult{{Price: 95, Currency: "EUR"}}
	alts := []models.FlightResult{
		{Price: 90, Currency: "USD", BookDirect: true}, // 108 EUR: over the limit
		{Price: 70, Currency: "USD", BookDirect: true}, // 84 EUR
	}
	opts := SearchOptions{MaxPrice: 100}
	intake := newFareIntake(t.Context(), "EUR")

	got := appendBookDirect(merged, alts, intake, opts)

	if len(got) != 2 || got[0].Price != 84 || got[0].Currency != "EUR" || !got[0].BookDirect || got[1].Price != 95 {
		t.Errorf("fares = %+v, want the 84 EUR alternative, then the 95 EUR fare; the 108 EUR one left out", got)
	}
}
