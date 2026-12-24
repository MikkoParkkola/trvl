package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

func promotedPolicyResult() *models.FlightSearchResult {
	cand := func(price float64, currency string) models.FlightResult {
		return models.FlightResult{Price: price, Currency: currency, Provider: "rail_fly"}
	}
	return &models.FlightSearchResult{
		Success: true, Count: 1,
		Flights: []models.FlightResult{{Price: 90, Currency: "EUR"}},
		HackSaving: &models.HackSaving{Type: "rail_fly", Candidates: []models.FlightResult{
			cand(500, "EUR"), // over the budget
			cand(40, "USD"),  // not in the fares' currency
			cand(60, "EUR"),  // within the budget, in the fares' currency
		}},
	}
}

// A promoted rail+fly candidate meets the same saved budget and currency as the
// fares it joins: one over the limit, or in another currency, is not added.
func TestMIK11533_PromotedCandidatesMeetTheSavedBudgetAndCurrency(t *testing.T) {
	r := promotedPolicyResult()
	ApplySharedFlightPolicy(t.Context(), r, &preferences.Preferences{BudgetFlightMax: 100, DisplayCurrency: "EUR"}, false)
	if len(r.Flights) != 2 || r.Flights[1].Price != 60 || r.Count != 2 {
		t.Errorf("flights = %+v, count = %d, want the 90 EUR fare and the 60 EUR candidate only", r.Flights, r.Count)
	}
}

// When the saved budget alone leaves no fare, the result says how many are above
// it and which is the cheapest, as it does for an explicit price limit.
func TestMIK11533_SavedBudgetThatEmptiesTheListIsNamed(t *testing.T) {
	r := &models.FlightSearchResult{Success: true, Count: 2, Flights: []models.FlightResult{
		{Price: 150, Currency: "EUR"}, {Price: 250, Currency: "EUR"},
	}}
	ApplySharedFlightPolicy(t.Context(), r, &preferences.Preferences{BudgetFlightMax: 100, DisplayCurrency: "EUR"}, false)
	if len(r.Flights) != 0 || r.BudgetNote != "2 fares above the 100 EUR limit; the cheapest is 150 EUR" {
		t.Errorf("flights = %d, note = %q, want the two fares counted and the 150 EUR one named", len(r.Flights), r.BudgetNote)
	}
}

// A limit that came from a conversion is worded as applied, not floored.
func TestMIK11533_SavedBudgetNoteShowsTheLimitApplied(t *testing.T) {
	r := &models.FlightSearchResult{Success: true, Count: 2, Flights: []models.FlightResult{
		{Price: 150, Currency: "EUR"}, {Price: 250, Currency: "EUR"},
	}}
	ApplySharedFlightPolicy(t.Context(), r, &preferences.Preferences{BudgetFlightMax: 100.5, DisplayCurrency: "EUR"}, false)
	if r.BudgetNote != "2 fares above the 100.5 EUR limit; the cheapest is 150 EUR" {
		t.Errorf("note = %q, want the 100.5 limit", r.BudgetNote)
	}
}

// A candidate within the saved limit restores a list the limit emptied: one
// fare shown, and no claim that nothing is within the limit.
func TestMIK11533_PromotedCandidateRestoresAListTheSavedBudgetEmptied(t *testing.T) {
	r := &models.FlightSearchResult{
		Success: true, Count: 2,
		Flights: []models.FlightResult{{Price: 150, Currency: "EUR"}, {Price: 250, Currency: "EUR"}},
		HackSaving: &models.HackSaving{Type: "rail_fly", Candidates: []models.FlightResult{
			{Price: 80, Currency: "EUR", Provider: "rail_fly"},
		}},
	}
	ApplySharedFlightPolicy(t.Context(), r, &preferences.Preferences{BudgetFlightMax: 100, DisplayCurrency: "EUR"}, false)
	if len(r.Flights) != 1 || r.Count != 1 || r.BudgetNote != "" {
		t.Errorf("flights = %d, count = %d, note = %q, want the one 80 EUR candidate and no note", len(r.Flights), r.Count, r.BudgetNote)
	}
}

// Currencies with three decimals keep them, those with none lose them.
func TestMIK11533_MinorUnitsByCurrency(t *testing.T) {
	for _, c := range []struct {
		amount   float64
		currency string
		want     string
	}{
		{1234.5678, "IQD", "1234.568"}, {2.34567, "LYD", "2.346"}, {2.34567, "kwd", "2.346"},
		{2415.4, "JPY", "2415"}, {16.456, "USD", "16.46"}, {16.5, "EUR", "16.5"},
	} {
		if got := minorUnits(c.amount, c.currency); got != c.want {
			t.Errorf("minorUnits(%v, %s) = %q, want %q", c.amount, c.currency, got, c.want)
		}
	}
}

// Both legs are quoted in a currency other than the one the search names; each
// converts, and the composed pair survives the rule that pairs only legs in the
// ranking currency.
func TestMIK11533_ConvertedLegsStillComposeIntoAPair(t *testing.T) {
	savedLeg, savedNative, savedConv := searchLeg, searchSkiplaggedNativeRT, flightCurrencyConverter
	t.Cleanup(func() {
		searchLeg, searchSkiplaggedNativeRT, flightCurrencyConverter = savedLeg, savedNative, savedConv
	})
	flightCurrencyConverter = failFastRate // 1 USD = 1.2 EUR
	searchLeg = func(_ context.Context, _ *batchexec.Client, from, to, day string, _ SearchOptions) (*models.FlightSearchResult, error) {
		f := legFare(from, to, day)
		f.Price, f.Currency = 250, "USD" // 300 EUR
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{f}}, nil
	}
	searchSkiplaggedNativeRT = func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions, string) ([]models.FlightResult, []models.ProviderStatus) {
		return nil, nil
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	result, err := SearchFlightsWithClient(t.Context(), batchexec.NewTestClient(srv.URL), "AMS", "BCN", "2027-04-08",
		SearchOptions{ReturnDate: "2027-04-15", Currency: "EUR", afklmNewProvider: noAFKLM})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Flights) != 1 || result.Flights[0].Price != 600 || result.Flights[0].Currency != "EUR" {
		t.Errorf("flights = %+v, want the one composed pair at 600 EUR", result.Flights)
	}
}

// An explicit price limit reaches the savings engine through the naive fare it
// compares with: that is the cheapest fare within the limit, and a promoted
// candidate is always cheaper than it. With no fare within the limit the engine
// is not asked at all, so no candidate above the limit can come back.
func TestMIK11533_SavingsEngineSeesOnlyFaresWithinTheExplicitLimit(t *testing.T) {
	var asked []float64
	withStubComposer(t, func(_ context.Context, req HackComposeRequest) *models.HackSaving {
		asked = append(asked, req.NaivePrice)
		return nil
	})
	ts := flightsTestServer(t, 200, makeFlightResponseBody(t)) // one HEL-NRT fare, 350 EUR
	defer ts.Close()
	client := batchexec.NewTestClient(ts.URL)

	if _, err := SearchFlightsWithClient(WithGoogleGrant(savingsAsked()), client, "HEL", "NRT", "2026-06-15", SearchOptions{MaxPrice: 200}); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 0 {
		t.Errorf("engine asked with naive prices %v under a 200 limit, want it not asked: the one fare is 350", asked)
	}
	if _, err := SearchFlightsWithClient(WithGoogleGrant(savingsAsked()), client, "HEL", "NRT", "2026-06-15", SearchOptions{MaxPrice: 400}); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != 350 {
		t.Errorf("engine asked with naive prices %v under a 400 limit, want the one 350 fare", asked)
	}
}
