package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// searchUSDFares runs two providers whose fares are both in USD, with no
// currency named, under the given display currency, exchange rates and price
// limit (0 = none).
func searchUSDFares(t *testing.T, display string, conv currencyConverter, limit int) *models.FlightSearchResult {
	t.Helper()
	savedSolo, savedConv, savedDisplay := soloSearch, flightCurrencyConverter, displayCurrency
	t.Cleanup(func() { soloSearch, flightCurrencyConverter, displayCurrency = savedSolo, savedConv, savedDisplay })
	flightCurrencyConverter = conv
	displayCurrency = func() string { return display }
	soloSearch = failFastAnswers(map[string]models.FlightResult{
		"easyjet": {Price: 90, Currency: "USD"},
		"vueling": {Price: 80, Currency: "USD"},
	})
	answer, err := SearchProviders(t.Context(), []string{"easyjet", "vueling"}, "AMS", "LIS", "2027-04-02", SearchOptions{MaxPrice: limit})
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

// The ranking currency is the user's display currency: USD fares are shown
// converted, and they say what they were quoted as.
func TestMIK11533_FaresAreShownInTheDisplayCurrency(t *testing.T) {
	answer := searchUSDFares(t, "EUR", failFastRate, 0) // 1 USD = 1.2 EUR
	if len(answer.Flights) != 2 || answer.Flights[0].Currency != "EUR" || answer.Flights[0].Price != 96 ||
		answer.Flights[0].OriginalPrice != 80 || answer.Flights[0].OriginalCurrency != "USD" {
		t.Errorf("flights = %+v, want 96 EUR quoted as 80 USD first", answer.Flights)
	}
	if answer.CurrencyNote != "" {
		t.Errorf("a rate existed, but the note is %q", answer.CurrencyNote)
	}
}

// A fare already in the display currency is never converted: same price,
// no original, whatever the rates.
func TestMIK11533_FaresInTheDisplayCurrencyAreReturnedByteForByte(t *testing.T) {
	answer := searchUSDFares(t, "USD", failFastRate, 0)
	if len(answer.Flights) != 2 || answer.Flights[0].Price != 80 || answer.Flights[1].Price != 90 ||
		answer.Flights[0].Currency != "USD" || answer.Flights[0].OriginalCurrency != "" {
		t.Errorf("flights = %+v, want 80 USD then 90 USD, unchanged", answer.Flights)
	}
}

// With no exchange rate to the ranking currency a fare is listed apart, never
// ranked in its own currency (which a limit in the ranking currency could not
// judge), and the result says why. The budget is not applied to them.
func TestMIK11533_NoRateListsTheFaresApartWithTheReason(t *testing.T) {
	noRate := func(_ context.Context, amount float64, from, _ string) (float64, string) { return amount, from }
	answer := searchUSDFares(t, "EUR", noRate, 50) // a 50 EUR limit
	if len(answer.Flights) != 0 {
		t.Errorf("flights = %+v, want none ranked", answer.Flights)
	}
	if len(answer.UnrankedFares) != 2 || answer.UnrankedFares[0].Currency != "USD" {
		t.Errorf("unranked fares = %+v, want both USD fares listed apart, the limit not applied", answer.UnrankedFares)
	}
	if !answer.Success {
		t.Error("the search answered; Success = false")
	}
	if answer.CurrencyNote != "no exchange rate from USD to EUR: fares listed apart, not ranked" {
		t.Errorf("note = %q", answer.CurrencyNote)
	}
	if answer.BudgetNote != "" {
		t.Errorf("budget note = %q, want none: nothing was ranked against the limit", answer.BudgetNote)
	}
}

// Two searches of one command (the outbound and the return of a trip) rank in
// the same currency whatever each answered in.
func TestMIK11533_TwoSearchesOfOneCommandRankInTheSameCurrency(t *testing.T) {
	savedSolo, savedConv := soloSearch, flightCurrencyConverter
	t.Cleanup(func() { soloSearch, flightCurrencyConverter = savedSolo, savedConv })
	flightCurrencyConverter = failFastRate
	run := func(fares map[string]models.FlightResult) []models.FlightResult {
		soloSearch = failFastAnswers(fares)
		var names []string
		for name := range fares {
			names = append(names, name)
		}
		answer, err := SearchProviders(t.Context(), names, "AMS", "LIS", "2027-04-02", SearchOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return answer.Flights
	}
	outbound := run(map[string]models.FlightResult{"easyjet": {Price: 100, Currency: "USD"}})
	back := run(map[string]models.FlightResult{"vueling": {Price: 100, Currency: "EUR"}})
	if outbound[0].Currency != "EUR" || back[0].Currency != "EUR" {
		t.Errorf("outbound %s, return %s: want both in EUR", outbound[0].Currency, back[0].Currency)
	}
}

// The price limit of a round trip is its total: a native fare of another source
// above it is not returned (the legs were searched one-way, so each leg alone
// was within it).
func TestMIK11533_RoundTripBudgetHoldsForNativeFares(t *testing.T) {
	stubRate(t, 1)        // 1 USD = 1 EUR
	usdStandIn(t, 3, 480) // Skiplagged answers 480, 483 and 486 USD, which are 480 to 486 EUR
	inner := searchSkiplaggedNativeRT
	searchSkiplaggedNativeRT = func(ctx context.Context, c *batchexec.Client, from, to, out, back string, o SearchOptions, cur string) ([]models.FlightResult, []models.ProviderStatus) {
		fares, st := inner(ctx, c, from, to, out, back, o, cur)
		dear := fares[0]
		dear.Price, dear.ComparablePrice = 700, 710 // one fare above the limit
		return append(fares, dear), st
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	result, err := SearchFlightsWithClient(t.Context(), batchexec.NewTestClient(srv.URL), "AMS", "BCN", "2027-04-08",
		SearchOptions{ReturnDate: "2027-04-15", MaxPrice: 500, afklmNewProvider: noAFKLM})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Flights) != 3 {
		t.Errorf("flights = %d, want the 3 fares within 500", len(result.Flights))
	}
	for _, f := range result.Flights {
		if f.Price > 500 {
			t.Errorf("round trip of %.0f %s is above the 500 limit", f.Price, f.Currency)
		}
	}
}

// A provider's own fares shown apart are carried into the merged result, not
// dropped.
func TestMIK11533_ProviderOwnUnrankedFaresSurviveTheMerge(t *testing.T) {
	saved := soloSearch
	t.Cleanup(func() { soloSearch = saved })
	soloSearch = func(_ context.Context, provider, _, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		if provider == "vueling" {
			return &models.FlightSearchResult{Success: true, UnrankedFares: []models.FlightResult{{Price: 90, Currency: "XYZ"}}}, nil
		}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 100, Currency: "EUR"}}}, nil
	}
	answer, err := SearchProviders(t.Context(), []string{"easyjet", "vueling"}, "AMS", "LIS", "2027-04-02", SearchOptions{Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.UnrankedFares) != 1 || answer.UnrankedFares[0].Currency != "XYZ" {
		t.Errorf("unranked fares = %+v, want the vueling XYZ fare carried over", answer.UnrankedFares)
	}
}

// An adjustment that cannot be put in the fare's currency (the fare names none)
// makes the all-in cost unknown; no adjustment needs no currency.
func TestMIK11533_AllInCostNeedsACurrencyForAnAdjustment(t *testing.T) {
	if _, _, ok := AllInCostIn(t.Context(), 100, "", "FR", baggage.FareBags{}, false, true, nil, 1); ok {
		t.Error("a fare with no currency and a 15 EUR fee: want ok false")
	}
	if allIn, _, ok := AllInCostIn(t.Context(), 100, "", "ZZ", baggage.FareBags{}, false, true, nil, 1); !ok || allIn != 100 {
		t.Errorf("no fee, no currency: all-in = %.0f, ok = %v, want 100 true", allIn, ok)
	}
}

// A limit that leaves nothing says fares exist above it and names the cheapest,
// on the multi-provider and the single-provider path alike.
func TestMIK11533_ABudgetThatEmptiesTheResultSaysWhatIsAbove(t *testing.T) {
	multi := failFastResult(t, map[string]models.FlightResult{
		"easyjet": {Price: 120, Currency: "EUR"},
		"vueling": {Price: 90, Currency: "USD"},
	}, SearchOptions{Currency: "EUR", MaxPrice: 105})
	if len(multi.Flights) != 0 || multi.BudgetNote != "2 fares above the 105 EUR limit; the cheapest is 108 EUR" {
		t.Errorf("multi: flights = %+v, note = %q", multi.Flights, multi.BudgetNote)
	}
	solo := failFastResult(t, map[string]models.FlightResult{
		"vueling": {Price: 90, Currency: "USD"},
	}, SearchOptions{Currency: "EUR", MaxPrice: 105})
	if len(solo.Flights) != 0 || solo.BudgetNote != "1 fare above the 105 EUR limit; the cheapest is 108 EUR" {
		t.Errorf("solo: flights = %+v, note = %q", solo.Flights, solo.BudgetNote)
	}
	within := failFastResult(t, map[string]models.FlightResult{
		"easyjet": {Price: 100, Currency: "EUR"},
	}, SearchOptions{Currency: "EUR", MaxPrice: 105})
	if within.BudgetNote != "" {
		t.Errorf("a fare within the limit: note = %q, want none", within.BudgetNote)
	}
}
