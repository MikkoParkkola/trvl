package flights

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A segment candidate that names no currency is not a price in the currency
// asked for: it is not summed into a book-direct total (any letter case of the
// same currency still is).
func TestMIK11533_SegmentCandidateWithNoCurrencyIsNotPriced(t *testing.T) {
	seg := flightSegment{Origin: "HEL", Dest: "IST", Date: "2026-07-01"}
	pricer := func(currency string) segmentPricer {
		return fakePricer(map[string][]models.FlightResult{"HEL-IST": {gflight("HEL", "IST", "2026-07-01T08:00", 80, currency)}})
	}
	if _, ok := priceSegment(t.Context(), pricer(""), seg, "EUR", 0, SearchOptions{}); ok {
		t.Error("a candidate with no currency was priced as if it were in EUR")
	}
	if src, ok := priceSegment(t.Context(), pricer("eur"), seg, "EUR", 0, SearchOptions{}); !ok || src.Price != 80 {
		t.Errorf("a candidate in \"eur\" was not priced as EUR: %+v ok=%v", src, ok)
	}
	if _, ok := priceSegment(t.Context(), pricer("USD"), seg, "EUR", 0, SearchOptions{}); ok {
		t.Error("a candidate in USD was priced as if it were in EUR")
	}
}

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
