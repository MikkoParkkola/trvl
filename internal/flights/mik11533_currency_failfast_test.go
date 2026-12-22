package flights

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11533 fail-fast: a EUR fare and a numerically cheaper USD fare must be
// compared, filtered and shown in one currency. The USD fare is 90, the EUR
// fare 100; at 1 USD = 1.2 EUR the USD fare is really 108 EUR, so it is the
// dearer one and it is over a 105 EUR budget. The stub rate and the stub
// providers keep the test offline. Each case fails on main when the raw number
// decides.

// failFastRates are the stub exchange rates, as multipliers into EUR.
var failFastRates = map[string]float64{"USD": 1.2}

// failFastRate applies failFastRates for conversions into EUR; any other
// conversion is reported as not done.
func failFastRate(_ context.Context, amount float64, from, to string) (float64, string) {
	if rate, ok := failFastRates[from]; ok && to == "EUR" {
		return amount * rate, to
	}
	return amount, from
}

// failFastAnswers returns what each stub provider says: its own fare, in its
// own currency, unless the price ceiling it was given already excludes it.
func failFastAnswers(fares map[string]models.FlightResult) func(context.Context, string, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
	return func(_ context.Context, provider, _, _, _ string, limits SearchOptions) (*models.FlightSearchResult, error) {
		fare := fares[provider]
		if limits.MaxPrice > 0 && fare.Price > float64(limits.MaxPrice) {
			return &models.FlightSearchResult{Success: true}, nil
		}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	}
}

// failFastSearch runs the named stub providers for a EUR search with a
// ceiling of `ceiling` (0 = none) and returns what the caller would show.
func failFastSearch(t *testing.T, fares map[string]models.FlightResult, ceiling int) []models.FlightResult {
	t.Helper()
	savedSolo, savedRate := soloSearch, flightCurrencyConverter
	t.Cleanup(func() {
		soloSearch = savedSolo
		flightCurrencyConverter = savedRate
	})
	flightCurrencyConverter = failFastRate
	soloSearch = failFastAnswers(fares)
	var names []string
	for name := range fares {
		names = append(names, name)
	}
	answer, err := SearchProviders(context.Background(), names, "AMS", "LIS", "2027-04-02",
		SearchOptions{Currency: "EUR", MaxPrice: ceiling, ProviderTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return answer.Flights
}

// Two providers: the merge converts the USD fare to EUR, but nothing applies
// the 105 EUR budget to the converted fare. The provider read the ceiling as
// 105 USD, so the 90 USD fare (108 EUR) comes through.
func TestMIK11533_BudgetIsAppliedToTheConvertedFare(t *testing.T) {
	shown := failFastSearch(t, map[string]models.FlightResult{
		"easyjet": {Price: 100, Currency: "EUR"},
		"vueling": {Price: 90, Currency: "USD"},
	}, 105)
	for _, f := range shown {
		if f.Currency != "EUR" {
			t.Errorf("fare %.0f %s was left in its own currency in a EUR search", f.Price, f.Currency)
		}
		if f.Price > 105 {
			t.Errorf("fare %.0f %s is over the 105 EUR budget and was kept", f.Price, f.Currency)
		}
	}
	if len(shown) != 1 || shown[0].Price != 100 {
		t.Errorf("flights = %+v, want only the 100 EUR fare", shown)
	}
}

// A single named provider takes a different return path that skips the
// currency step, so its USD fare stays USD in a EUR search.
func TestMIK11533_SingleProviderFareIsConvertedToTheSearchCurrency(t *testing.T) {
	shown := failFastSearch(t, map[string]models.FlightResult{
		"vueling": {Price: 90, Currency: "USD"},
	}, 0)
	if len(shown) != 1 {
		t.Fatalf("flights = %+v, want the one fare", shown)
	}
	if got := shown[0]; got.Currency != "EUR" || got.Price != 108 {
		t.Errorf("fare = %.0f %s, want 108 EUR (90 USD at 1.2)", got.Price, got.Currency)
	}
}
