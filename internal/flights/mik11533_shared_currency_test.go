package flights

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A search whose fares already share one currency returns exactly what it
// returned before: same prices, same currency, no conversion needed. An
// exchange-rate outage must not empty it.
func TestMIK11533_SingleCurrencySearchIsReturnedAsItWas(t *testing.T) {
	// The stub rate would turn USD into EUR; a search whose fares all share
	// USD must not use it.
	answer := failFastResult(t, map[string]models.FlightResult{
		"easyjet": {Price: 90, Currency: "USD"},
		"vueling": {Price: 80, Currency: "USD"},
	}, SearchOptions{})
	if len(answer.UnrankedFares) != 0 {
		t.Errorf("unranked fares = %+v, want none: every fare is in USD", answer.UnrankedFares)
	}
	if len(answer.Flights) != 2 || answer.Flights[0].Price != 80 || answer.Flights[1].Price != 90 ||
		answer.Flights[0].Currency != "USD" || answer.Flights[1].Currency != "USD" {
		t.Errorf("flights = %+v, want 80 USD then 90 USD, unchanged", answer.Flights)
	}
	if answer.Flights[0].OriginalCurrency != "" {
		t.Errorf("nothing was converted, but the fare says it was quoted in %s", answer.Flights[0].OriginalCurrency)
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
	if _, _, ok := AllInCostIn(t.Context(), 100, "", "FR", false, true, nil); ok {
		t.Error("a fare with no currency and a 15 EUR fee: want ok false")
	}
	if allIn, _, ok := AllInCostIn(t.Context(), 100, "", "ZZ", false, true, nil); !ok || allIn != 100 {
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
