package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// legFare is a plausible one-way fare of 300 EUR on the given day.
func legFare(from, to, day string) models.FlightResult {
	return models.FlightResult{
		Price: 300, Currency: "EUR", Provider: "kiwi", Duration: 140,
		Legs: []models.FlightLeg{{
			DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to},
			DepartureTime: day + "T07:00", ArrivalTime: day + "T09:20",
		}},
	}
}

// roundTripOfPairs runs AMS-BCN 8 to 15 April 2027 with the two one-way legs
// answered by the stub (300 EUR each, so a composed pair is 600 EUR) and no
// native source answering.
func roundTripOfPairs(t *testing.T, limit int) *models.FlightSearchResult {
	t.Helper()
	savedLeg, savedNative := searchLeg, searchSkiplaggedNativeRT
	t.Cleanup(func() { searchLeg, searchSkiplaggedNativeRT = savedLeg, savedNative })
	searchLeg = func(_ context.Context, _ *batchexec.Client, from, to, day string, _ SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{legFare(from, to, day)}}, nil
	}
	searchSkiplaggedNativeRT = func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions, string) ([]models.FlightResult, []models.ProviderStatus) {
		return nil, nil
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	result, err := SearchFlightsWithClient(t.Context(), batchexec.NewTestClient(srv.URL), "AMS", "BCN", "2027-04-08",
		SearchOptions{ReturnDate: "2027-04-15", MaxPrice: limit, afklmNewProvider: noAFKLM})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// A pair over the limit never takes a place in the capped result: when the
// result is sorted by duration, the fastest pairs are the dear ones, and the
// one affordable pair must still be there.
func TestMIK11533_ComposedPairsAreBudgetedBeforeTheCap(t *testing.T) {
	leg := func(from, to, day string, price float64, minutes int) models.FlightResult {
		f := legFare(from, to, day)
		f.Price, f.Duration = price, minutes
		return f
	}
	var out, in []models.FlightResult
	for i := range 4 { // four fast, dear options each way
		out = append(out, leg("AMS", "BCN", "2027-04-08", 300, 100+10*i))
		in = append(in, leg("BCN", "AMS", "2027-04-15", 300, 100+10*i))
	}
	out = append(out, leg("AMS", "BCN", "2027-04-08", 100, 500)) // one slow, cheap option each way
	in = append(in, leg("BCN", "AMS", "2027-04-15", 100, 500))

	composed, _, _ := composePlausibleRoundTrips(out, in, SearchOptions{ReturnDate: "2027-04-15", SortBy: models.SortDuration, MaxPrice: 250}, "AMS", "BCN")

	if len(composed) != 1 || composed[0].Price != 200 {
		t.Errorf("composed = %d pairs (first %.0f), want the one 200 EUR pair: the dearer, faster ones are over 250", len(composed), firstPrice(composed))
	}
}

func firstPrice(rows []models.FlightResult) float64 {
	if len(rows) == 0 {
		return 0
	}
	return rows[0].Price
}

// The legs are searched without the round trip's limit: it is the total's, and
// a leg above it would otherwise leave nothing to explain an empty result with.
func TestMIK11533_LegsAreSearchedWithoutTheRoundTripLimit(t *testing.T) {
	savedLeg, savedNative := searchLeg, searchSkiplaggedNativeRT
	t.Cleanup(func() { searchLeg, searchSkiplaggedNativeRT = savedLeg, savedNative })
	var mu sync.Mutex // the legs are searched at the same time
	var limits []int
	searchLeg = func(_ context.Context, _ *batchexec.Client, from, to, day string, o SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		limits = append(limits, o.MaxPrice)
		mu.Unlock()
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{legFare(from, to, day)}}, nil
	}
	searchSkiplaggedNativeRT = func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions, string) ([]models.FlightResult, []models.ProviderStatus) {
		return nil, nil
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	if _, err := SearchFlightsWithClient(t.Context(), batchexec.NewTestClient(srv.URL), "AMS", "BCN", "2027-04-08",
		SearchOptions{ReturnDate: "2027-04-15", MaxPrice: 500, afklmNewProvider: noAFKLM}); err != nil {
		t.Fatal(err)
	}
	if len(limits) != 2 || limits[0] != 0 || limits[1] != 0 {
		t.Errorf("leg limits = %v, want both 0", limits)
	}
}

// Currency codes that differ only in letter case are the same currency: two
// legs that passed intake are paired.
func TestMIK11533_LegsInTheSameCurrencyAreNotSplitByLetterCase(t *testing.T) {
	out := legFare("AMS", "BCN", "2027-04-08")
	back := legFare("BCN", "AMS", "2027-04-15")
	back.Currency = "eur"
	if pairs := composeAllRoundTrips([]models.FlightResult{out}, []models.FlightResult{back}, SearchOptions{}); len(pairs) != 1 {
		t.Errorf("pairs = %d, want the one EUR/eur pair", len(pairs))
	}
}

// Legs in a currency other than the named ranking currency are not paired for
// it, and legs of two currencies are not paired with each other.
func TestMIK11533_LegsWithoutTheRankingCurrencyAreNotPaired(t *testing.T) {
	blank := func(day string) models.FlightResult {
		f := legFare("AMS", "BCN", day)
		f.Currency = ""
		return f
	}
	if pairs := composeAllRoundTrips([]models.FlightResult{blank("2027-04-08")}, []models.FlightResult{blank("2027-04-15")}, SearchOptions{}); len(pairs) != 0 {
		t.Errorf("pairs of two blank-currency legs = %d, want none", len(pairs))
	}
	out, back := legFare("AMS", "BCN", "2027-04-08"), legFare("BCN", "AMS", "2027-04-15")
	out.Currency, back.Currency = "USD", "USD"
	if pairs := composeAllRoundTrips([]models.FlightResult{out}, []models.FlightResult{back}, SearchOptions{Currency: "EUR"}); len(pairs) != 0 {
		t.Errorf("USD pairs under an EUR ranking currency = %d, want none", len(pairs))
	}
	if pairs := composeAllRoundTrips([]models.FlightResult{out}, []models.FlightResult{back}, SearchOptions{Currency: "usd"}); len(pairs) != 1 {
		t.Errorf("USD pairs under a USD ranking currency = %d, want 1", len(pairs))
	}
}

// A round trip counts the native fares its bounded unranked list holds back.
func TestMIK11533_RoundTripCountsTheUnrankedFaresItHoldsBack(t *testing.T) {
	stubRate(t, 0) // no rate for anything
	usdStandIn(t, 7, 40)
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	result, err := SearchFlightsWithClient(t.Context(), batchexec.NewTestClient(srv.URL), "AMS", "BCN", "2027-04-08",
		SearchOptions{ReturnDate: "2027-04-15", afklmNewProvider: noAFKLM})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.UnrankedFares) != 5 || result.UnrankedOmitted != 2 {
		t.Errorf("unranked shown = %d, omitted = %d, want 5 and 2", len(result.UnrankedFares), result.UnrankedOmitted)
	}
}

// The price limit of a round trip is its total: a composed pair of two legs
// that are each within it, but whose sum is not, is not returned.
func TestMIK11533_RoundTripBudgetHoldsForComposedPairs(t *testing.T) {
	over := roundTripOfPairs(t, 500)
	for _, f := range over.Flights {
		t.Errorf("pair of %.0f %s is returned under a 500 limit", f.Price, f.Currency)
	}
	if over.BudgetNote != "1 fare above the 500 EUR limit; the cheapest is 600 EUR" {
		t.Errorf("budget note = %q, want the 600 EUR pair named", over.BudgetNote)
	}

	within := roundTripOfPairs(t, 700)
	if len(within.Flights) != 1 || within.Flights[0].Price != 600 {
		t.Errorf("flights = %+v, want the one 600 EUR pair under a 700 limit", within.Flights)
	}
}
