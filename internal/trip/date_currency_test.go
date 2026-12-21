package trip

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11523: a date range priced day by day can quote days in different
// currencies. Smart dates and the trip optimizer compare one currency only:
// a day in another currency is converted, or left out and named, and a fare
// is never relabelled without being converted. The range's note (Google not
// asked) reaches both results.

// stubConvert converts USD to EUR at 0.5 and EUR to USD at 2; anything else
// cannot be converted.
func stubConvert(t *testing.T) {
	t.Helper()
	prev := convertCurrency
	t.Cleanup(func() { convertCurrency = prev })
	convertCurrency = func(_ context.Context, amount float64, from, to string) (float64, string) {
		switch {
		case from == to:
			return amount, to
		case from == "USD" && to == "EUR":
			return amount * 0.5, "EUR"
		case from == "EUR" && to == "USD":
			return amount * 2, "USD"
		}
		return amount, from
	}
}

var mixedRange = &models.DateSearchResult{Success: true, Count: 4, Note: "sweep note",
	Dates: []models.DatePriceResult{
		{Date: "2027-03-01", Price: 100, Currency: "EUR"},
		{Date: "2027-03-02", Price: 120, Currency: "EUR"},
		{Date: "2027-03-03", Price: 160, Currency: "USD"}, // 80 EUR, the cheapest once converted
		{Date: "2027-03-04", Price: 10, Currency: "GBP"},  // cannot be converted
		{Date: "2027-03-05", Price: 5},                    // currency unknown: never compared
	}}

func TestSmartDatesCompareOneCurrency(t *testing.T) {
	stubConvert(t)
	stubCalendar(t, mixedRange)
	r, err := SuggestDates(context.Background(), "HEL", "BCN", SmartDateOptions{TargetDate: "2027-03-02", FlexDays: 2})
	if err != nil || !r.Success || len(r.CheapestDates) == 0 {
		t.Fatalf("smart dates: %+v, err %v", r, err)
	}
	best := r.CheapestDates[0]
	if best.Date != "2027-03-03" || best.Price != 80 || best.Currency != "EUR" || r.Currency != "EUR" {
		t.Fatalf("cheapest %+v (currency %s); want 2027-03-03 at 80 EUR", best, r.Currency)
	}
	for _, d := range r.CheapestDates {
		if d.Currency != "EUR" {
			t.Fatalf("a cheapest date kept another currency: %+v", d)
		}
	}
	if !strings.Contains(r.Note, "sweep note") || !strings.Contains(r.Note, "2027-03-04") || !strings.Contains(r.Note, "2027-03-05") {
		t.Fatalf("note %q: want the range's note and the unconverted day named", r.Note)
	}
}

func TestTripOptimizerConvertsBeforeLabelling(t *testing.T) {
	stubConvert(t)
	stubCalendar(t, mixedRange)
	in := OptimizeTripDatesInput{Origin: "HEL", Destination: "BCN", FromDate: "2027-03-01", ToDate: "2027-03-04", TripLength: 7, Guests: 1, Currency: "USD"}
	r, err := OptimizeTripDates(context.Background(), in)
	if err != nil || !r.Success || r.BestDate == nil {
		t.Fatalf("trip optimizer: %+v, err %v", r, err)
	}
	for _, o := range r.Options {
		if o.Currency != "USD" {
			t.Fatalf("option %+v not in the requested currency", o)
		}
	}
	if r.BestDate.DepartDate != "2027-03-03" || r.BestDate.FlightCost != 160 {
		t.Fatalf("best %+v; want 2027-03-03 at 160 USD (100 EUR is 200 USD)", r.BestDate)
	}
	if !strings.Contains(r.Note, "sweep note") || !strings.Contains(r.Note, "2027-03-04") || !strings.Contains(r.Note, "2027-03-05") {
		t.Fatalf("note %q: want the range's note and the unconverted day named", r.Note)
	}
}
