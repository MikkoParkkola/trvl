package flights

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// The saved flight budget is in the user's display currency. Fares in another
// currency (an explicit --currency) are compared with it only after it is
// converted; with no rate, no number of another currency filters them.
func TestMIK11533_SavedBudgetIsConvertedToTheFaresCurrency(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, to string) (float64, string) {
		if from == "EUR" && to == "USD" {
			return amount * 2, to // 1 EUR = 2 USD
		}
		return amount, from
	}
	prefs := &preferences.Preferences{BudgetFlightMax: 100, DisplayCurrency: "EUR"}
	fares := func(currency string) *models.FlightSearchResult {
		return &models.FlightSearchResult{Success: true, Count: 2, Flights: []models.FlightResult{
			{Price: 150, Currency: currency}, {Price: 250, Currency: currency},
		}}
	}

	usd := fares("USD") // the 100 EUR budget is 200 USD
	ApplySharedFlightPolicy(t.Context(), usd, prefs, false)
	if len(usd.Flights) != 1 || usd.Flights[0].Price != 150 {
		t.Errorf("USD fares under a 100 EUR budget = %+v, want only the 150 USD one", usd.Flights)
	}

	eur := fares("EUR")
	ApplySharedFlightPolicy(t.Context(), eur, prefs, false)
	if len(eur.Flights) != 0 {
		t.Errorf("EUR fares under a 100 EUR budget = %+v, want none", eur.Flights)
	}

	noRate := fares("GBP") // no rate from EUR to GBP
	ApplySharedFlightPolicy(t.Context(), noRate, prefs, false)
	if len(noRate.Flights) != 2 {
		t.Errorf("GBP fares with no rate = %+v, want both kept: 100 EUR cannot judge them", noRate.Flights)
	}
	if noRate.CurrencyNote != "saved flight budget not applied: no exchange rate from EUR to GBP" {
		t.Errorf("note = %q, want the unapplied budget named", noRate.CurrencyNote)
	}
	if usd.CurrencyNote != "" || eur.CurrencyNote != "" {
		t.Errorf("a budget that was applied has a note: %q %q", usd.CurrencyNote, eur.CurrencyNote)
	}
}

// A fare that names no currency, or fares in two currencies, give the saved
// budget nothing to be converted to: it is not applied as a bare number, and
// the result says so.
func TestMIK11533_SavedBudgetIsNotAppliedToFaresWithoutOneCurrency(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, _ string) (float64, string) { return amount, from }
	prefs := &preferences.Preferences{BudgetFlightMax: 100, DisplayCurrency: "EUR"}
	cases := map[string][]models.FlightResult{
		"no currency": {{Price: 150}, {Price: 250}},
		"mixed":       {{Price: 150, Currency: "EUR"}, {Price: 250, Currency: "USD"}},
		"one blank":   {{Price: 150, Currency: "EUR"}, {Price: 250}},
	}
	for name, flights := range cases {
		r := &models.FlightSearchResult{Success: true, Count: len(flights), Flights: flights}
		ApplySharedFlightPolicy(t.Context(), r, prefs, false)
		if len(r.Flights) != 2 {
			t.Errorf("%s: fares = %+v, want both kept", name, r.Flights)
		}
		if !strings.Contains(r.CurrencyNote, "saved flight budget not applied") {
			t.Errorf("%s: note = %q, want the unapplied budget named", name, r.CurrencyNote)
		}
	}
}

// A named-provider search counts one itinerary offered by two sources once in
// its budget note.
func TestMIK11533_NamedProviderBudgetNoteCountsDistinctFares(t *testing.T) {
	saved, savedConv := soloSearch, flightCurrencyConverter
	t.Cleanup(func() { soloSearch, flightCurrencyConverter = saved, savedConv })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, _ string) (float64, string) { return amount, from }
	soloSearch = func(_ context.Context, provider, _, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		f := nonstopAMSBCN(provider, 120, "07:00", "09:20")
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{f}}, nil
	}
	answer, err := SearchProviders(t.Context(), []string{"easyjet", "vueling"}, "AMS", "BCN", "2027-04-08", SearchOptions{Currency: "EUR", MaxPrice: 105})
	if err != nil {
		t.Fatal(err)
	}
	if answer.BudgetNote != "1 fare above the 105 EUR limit; the cheapest is 120 EUR" {
		t.Errorf("note = %q, want the one itinerary counted once", answer.BudgetNote)
	}
}

type budgetCtxKey struct{}

// The saved budget is converted with the caller's context, so it shares the
// search's cancellation and deadline, not a context of its own.
func TestMIK11533_SavedBudgetIsConvertedWithTheCallersContext(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	var got any
	flightCurrencyConverter = func(ctx context.Context, amount float64, _, to string) (float64, string) {
		got = ctx.Value(budgetCtxKey{})
		return amount * 2, to
	}
	r := &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 150, Currency: "USD"}}}
	ctx := context.WithValue(t.Context(), budgetCtxKey{}, "the search")
	ApplySharedFlightPolicy(ctx, r, &preferences.Preferences{BudgetFlightMax: 100, DisplayCurrency: "EUR"}, false)
	if got != "the search" {
		t.Errorf("converter context value = %v, want the caller's context", got)
	}
}
