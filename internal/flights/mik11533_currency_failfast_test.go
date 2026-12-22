package flights

import (
	"context"
	"encoding/json"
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

// failFastResult is failFastSearch with the whole answer, so a test can read
// the fares shown apart as well.
func failFastResult(t *testing.T, fares map[string]models.FlightResult, opts SearchOptions) *models.FlightSearchResult {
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
	opts.ProviderTimeout = time.Second
	answer, err := SearchProviders(context.Background(), names, "AMS", "LIS", "2027-04-02", opts)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

// A fare in a currency with no rate cannot be compared with the rest: it is
// shown apart, never mixed into the ranked list as a bare number.
func TestMIK11533_FareWithNoRateIsShownApart(t *testing.T) {
	answer := failFastResult(t, map[string]models.FlightResult{
		"easyjet": {Price: 100, Currency: "EUR"},
		"vueling": {Price: 90, Currency: "XYZ"},
	}, SearchOptions{Currency: "EUR"})
	if len(answer.Flights) != 1 || answer.Flights[0].Currency != "EUR" {
		t.Errorf("ranked flights = %+v, want only the 100 EUR fare", answer.Flights)
	}
	if len(answer.UnrankedFares) != 1 || answer.UnrankedFares[0].Currency != "XYZ" {
		t.Errorf("unranked fares = %+v, want the one XYZ fare", answer.UnrankedFares)
	}
}

// A reply whose fares all lack a rate (in two currencies, so none is the one to
// rank in) keeps them apart and still reports the search as answered.
func TestMIK11533_AnUnrankedOnlyReplyKeepsItsFare(t *testing.T) {
	answer := failFastResult(t, map[string]models.FlightResult{
		"vueling": {Price: 90, Currency: "XYZ"},
		"easyjet": {Price: 70, Currency: "ABC"},
	}, SearchOptions{Currency: "EUR"})
	if len(answer.Flights) != 0 {
		t.Errorf("ranked flights = %+v, want none", answer.Flights)
	}
	if len(answer.UnrankedFares) != 2 {
		t.Errorf("unranked fares = %+v, want the XYZ and the ABC fare", answer.UnrankedFares)
	}
	if !answer.Success {
		t.Errorf("the search answered; Success = false")
	}
}

// With no currency asked for the ranking currency is EUR, not whichever row
// came back first: the providers answer in a random order.
func TestMIK11533_NoCurrencyRanksInEuroWhateverComesFirst(t *testing.T) {
	for range 12 {
		shown := failFastResult(t, map[string]models.FlightResult{
			"easyjet": {Price: 100, Currency: "EUR"},
			"vueling": {Price: 90, Currency: "USD"},
		}, SearchOptions{}).Flights
		for _, f := range shown {
			if f.Currency != "EUR" {
				t.Fatalf("fare %.0f %s is not in EUR: %+v", f.Price, f.Currency, shown)
			}
		}
	}
}

// A converted fare says what it was: the public JSON carries the original
// amount and currency next to the converted ones.
func TestMIK11533_ConvertedFareKeepsItsOriginalInTheReply(t *testing.T) {
	shown := failFastSearch(t, map[string]models.FlightResult{
		"vueling": {Price: 90, Currency: "USD"},
	}, 0)
	if len(shown) != 1 {
		t.Fatalf("flights = %+v, want the one fare", shown)
	}
	raw, err := json.Marshal(shown[0])
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["original_price"] != float64(90) || fields["original_currency"] != "USD" {
		t.Errorf("reply fields = %v, want original_price 90 and original_currency USD", fields)
	}
}

// The carry-on fee is in euro; a fare in another currency gets the fee in its
// own currency, at the same rate, before the two are added.
func TestMIK11533_CarryOnFeeIsConvertedToTheFareCurrency(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	// 1 EUR = 2 USD.
	flightCurrencyConverter = func(_ context.Context, amount float64, from, to string) (float64, string) {
		if from == "EUR" && to == "USD" {
			return amount * 2, to
		}
		return amount, from
	}
	fare := models.FlightResult{Price: 100, Currency: "USD", Legs: []models.FlightLeg{{AirlineCode: "FR"}}}
	merged, _ := mergeRankedFlights(t.Context(), []models.FlightResult{fare}, nil, nil, SearchOptions{Currency: "USD"})
	if len(merged) != 1 {
		t.Fatalf("merged = %+v, want the one fare", merged)
	}
	if got := merged[0].ComparablePrice; got != 130 {
		t.Errorf("comparable price = %.0f, want 130 (100 USD + a 15 EUR carry-on fee at 2 USD per EUR)", got)
	}
}

// A fee that cannot be converted leaves the fare out of the ranked list, shown
// apart, instead of adding 15 of one currency to another.
func TestMIK11533_FareWhoseFeeCannotBeConvertedIsNotRanked(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, _ string) (float64, string) {
		return amount, from
	}
	fare := models.FlightResult{Price: 100, Currency: "USD", Legs: []models.FlightLeg{{AirlineCode: "FR"}}}
	merged, unranked := mergeRankedFlights(t.Context(), []models.FlightResult{fare}, nil, nil, SearchOptions{Currency: "USD"})
	for _, f := range merged {
		if f.ComparablePrice == 115 {
			t.Errorf("fare ranked with a raw 15 added to 100 USD: %+v", f)
		}
	}
	if len(merged) != 0 || len(unranked) != 1 {
		t.Errorf("merged = %+v, unranked = %+v, want the fare shown apart", merged, unranked)
	}
}
