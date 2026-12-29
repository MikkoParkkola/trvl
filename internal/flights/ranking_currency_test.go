package flights

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestWithinBudgetKeepsFaresAtOrUnderTheCeiling(t *testing.T) {
	rows := []models.FlightResult{{Price: 90}, {Price: 100}, {Price: 101}, {Price: 0}}
	got := withinBudget(rows, SearchOptions{MaxPrice: 100})
	if len(got) != 3 || got[0].Price != 90 || got[1].Price != 100 || got[2].Price != 0 {
		t.Errorf("withinBudget = %+v, want the 90, 100 and unpriced rows", got)
	}
	if got := withinBudget(rows, SearchOptions{}); len(got) != len(rows) {
		t.Errorf("no ceiling must keep every row, got %+v", got)
	}
}

func TestAssumeCurrencyFillsOnlyPricedRowsAndCopies(t *testing.T) {
	rows := []models.FlightResult{{Price: 90}, {Price: 0}, {Price: 80, Currency: "USD"}}
	got := assumeCurrency(rows, "EUR")
	if got[0].Currency != "EUR" || got[1].Currency != "" || got[2].Currency != "USD" {
		t.Errorf("assumeCurrency = %+v", got)
	}
	if rows[0].Currency != "" {
		t.Errorf("the caller's rows were changed: %+v", rows)
	}
	if got := assumeCurrency(rows, ""); got[0].Currency != "" {
		t.Errorf("no currency to assume must change nothing, got %+v", got)
	}
}

func TestAllInCostInConvertsTheEuroFeeOrSaysItCannot(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	// 1 EUR = 2 USD; nothing else converts.
	flightCurrencyConverter = func(_ context.Context, amount float64, from, to string) (float64, string) {
		if from == "EUR" && to == "USD" {
			return amount * 2, to
		}
		return amount, from
	}
	ctx := context.Background()

	if allIn, _, ok := AllInCostIn(ctx, 100, "EUR", "FR", baggage.FareBags{}, false, true, nil, 1); !ok || allIn != 115 {
		t.Errorf("EUR fare: all-in = %.0f, ok = %v, want 115 true", allIn, ok)
	}
	if allIn, _, ok := AllInCostIn(ctx, 100, "USD", "FR", baggage.FareBags{}, false, true, nil, 1); !ok || allIn != 130 {
		t.Errorf("USD fare: all-in = %.0f, ok = %v, want 130 true", allIn, ok)
	}
	if _, _, ok := AllInCostIn(ctx, 100, "GBP", "FR", baggage.FareBags{}, false, true, nil, 1); ok {
		t.Errorf("GBP fare: the fee has no rate into GBP, want ok false")
	}
	// A carrier with no fee never needs a rate.
	if allIn, _, ok := AllInCostIn(ctx, 100, "GBP", "ZZ", baggage.FareBags{}, false, true, nil, 1); !ok || allIn != 100 {
		t.Errorf("no-fee carrier: all-in = %.0f, ok = %v, want 100 true", allIn, ok)
	}
}

func TestNativeFaresKeepsUnconvertedRowsLastAndCountsTheConverted(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = failFastRate
	rows := []models.FlightResult{
		{Price: 90, Currency: "XYZ"},
		{Price: 90, Currency: "USD"},
		{Price: 100, Currency: "EUR"},
	}
	all, ranked := nativeFares(context.Background(), rows, "EUR")
	if ranked != 2 || len(all) != 3 {
		t.Fatalf("ranked = %d of %d rows, want 2 of 3", ranked, len(all))
	}
	if all[0].Price != 108 || all[1].Price != 100 || all[2].Currency != "XYZ" {
		t.Errorf("rows = %+v, want 108 EUR, 100 EUR, then the unconverted XYZ fare", all)
	}
	if got, n := nativeFares(context.Background(), rows, ""); n != 3 || got[0].Currency != "XYZ" {
		t.Errorf("no currency to convert to must change nothing, got %+v", got)
	}
}

// Google's undetected currency is never invented: it comes from the market the
// page was asked in or from the page's other rows; when neither says, the priced
// row is shown apart, not ranked.
func TestGoogleRowsWithCurrencyNeverInventsOne(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = failFastRate // 1 USD = 1.2 EUR
	rows := func() []models.FlightResult {
		return []models.FlightResult{{Price: 100}, {Price: 90, Currency: "USD"}}
	}

	// The blank row takes the page's other row's currency (USD) and is converted.
	in := newFareIntake(context.Background(), "EUR")
	got := in.take(googleRowsWithCurrency(rows(), ""))
	if len(got) != 2 || got[0].Price != 120 || got[0].Currency != "EUR" || got[0].OriginalCurrency != "USD" {
		t.Errorf("page currency from its rows: %+v, want 120 EUR quoted in USD", got)
	}
	// The market the page was asked in wins over the other rows.
	got = newFareIntake(context.Background(), "EUR").take(googleRowsWithCurrency(rows(), "EUR"))
	if got[0].Currency != "EUR" || got[0].Price != 100 {
		t.Errorf("market EUR: first row = %+v, want 100 EUR", got[0])
	}

	// A mixed page gives an undetected row no currency: it is shown apart.
	mixed := []models.FlightResult{{Price: 100}, {Price: 90, Currency: "USD"}, {Price: 80, Currency: "GBP"}}
	in = newFareIntake(context.Background(), "EUR")
	got = in.take(googleRowsWithCurrency(mixed, ""))
	if len(got) != 1 || got[0].Price != 108 || len(in.unranked) != 2 || in.unranked[0].Price != 100 || in.unranked[0].Currency != "" {
		t.Errorf("mixed page: ranked = %+v, unranked = %+v, want the USD fare converted, the blank 100 apart (and the GBP fare, which has no stub rate)", got, in.unranked)
	}

	// Nothing names the currency: a priced row is shown apart, not ranked.
	in = newFareIntake(context.Background(), "EUR")
	if got := in.take(googleRowsWithCurrency([]models.FlightResult{{Price: 100}}, "")); len(got) != 0 || len(in.unranked) != 1 || in.unranked[0].Currency != "" {
		t.Errorf("undetected currency: ranked = %+v, unranked = %+v, want the row apart and unchanged", got, in.unranked)
	}
}

// The budget note counts only the fares that pass every other filter, and
// shows cents when the rounded price would read as no more than the limit.
func TestBudgetNoteCountsOnlyEligibleFaresAndShowsCents(t *testing.T) {
	fare := func(price float64, airline string) models.FlightResult {
		return models.FlightResult{Price: price, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: airline}}}
	}
	ranked := []models.FlightResult{fare(120, "FR"), fare(110, "U2"), fare(130, "U2")}
	got := budgetNote(SearchOptions{MaxPrice: 105, Airlines: []string{"U2"}}, "EUR", ranked, 0)
	if got != "2 fares above the 105 EUR limit; the cheapest is 110 EUR" {
		t.Errorf("note = %q, want only the two U2 fares counted, cheapest 110", got)
	}
	cents := budgetNote(SearchOptions{MaxPrice: 105}, "EUR", []models.FlightResult{fare(105.4, "U2")}, 0)
	if cents != "1 fare above the 105 EUR limit; the cheapest is 105.40 EUR" {
		t.Errorf("note = %q, want cents so it is not read as the limit itself", cents)
	}
	if note := budgetNote(SearchOptions{MaxPrice: 105}, "EUR", ranked, 1); note != "" {
		t.Errorf("a fare was shown, note = %q, want none", note)
	}
}

// The first conversion's source stays the quote through a second conversion.
func TestConvertFareKeepsTheFirstOriginal(t *testing.T) {
	conv := func(_ context.Context, amount float64, from, to string) (float64, string) {
		return amount * 2, to
	}
	first, _ := convertFare(context.Background(), models.FlightResult{Price: 10, Currency: "USD"}, "EUR", conv)
	second, _ := convertFare(context.Background(), first, "GBP", conv)
	if second.OriginalPrice != 10 || second.OriginalCurrency != "USD" || second.Price != 40 || second.Currency != "GBP" {
		t.Errorf("second = %+v, want 40 GBP quoted as 10 USD", second)
	}
}

// Fares shown apart are held to the search's non-price filters.
func TestUnrankedFaresAreHeldToTheAirlineFilter(t *testing.T) {
	answer := failFastResult(t, map[string]models.FlightResult{
		"easyjet": {Price: 100, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: "U2"}}},
		"vueling": {Price: 90, Currency: "XYZ", Legs: []models.FlightLeg{{AirlineCode: "VY"}}},
	}, SearchOptions{Currency: "EUR", Airlines: []string{"U2"}})
	if len(answer.UnrankedFares) != 0 {
		t.Errorf("unranked fares = %+v, want the VY fare filtered out by --airline U2", answer.UnrankedFares)
	}
}

// A provider never gets the budget: its number is in the ranking currency, a
// provider would read it in its own.
func TestSearchProvidersNeverSendsTheBudgetToAProvider(t *testing.T) {
	savedSolo := soloSearch
	t.Cleanup(func() { soloSearch = savedSolo })
	var sent []int
	soloSearch = func(_ context.Context, _, _, _, _ string, limits SearchOptions) (*models.FlightSearchResult, error) {
		sent = append(sent, limits.MaxPrice)
		return &models.FlightSearchResult{Success: true}, nil
	}
	_, _ = SearchProviders(context.Background(), []string{"easyjet"}, "AMS", "LIS", "2027-04-02",
		SearchOptions{Currency: "EUR", MaxPrice: 105, ProviderTimeout: time.Second})
	if len(sent) != 1 || sent[0] != 0 {
		t.Errorf("provider was sent MaxPrice %v, want 0", sent)
	}
}
