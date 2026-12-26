package flights

import (
	"context"
	"slices"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11661 SHOW.1. The places and prices are those of a real search on
// 2026-12-26, Helsinki to Barcelona 9-16 March 2027: the cheapest nonstop was
// ninth of 27 fares out and 24th of 26 back.

func oneStop(from, to, day string, price float64) models.FlightResult {
	return models.FlightResult{Price: price, Currency: "EUR", Stops: 1, Provider: "kiwi", Duration: 600, Legs: []models.FlightLeg{
		rtLeg(from, "RIX", day+"T06:00", day+"T07:00", ""), rtLeg("RIX", to, day+"T12:00", day+"T16:00", "")}}
}

func nonstop(from, to, day string, price float64) models.FlightResult {
	return models.FlightResult{Price: price, Currency: "EUR", Provider: "kiwi", Duration: 240, Legs: []models.FlightLeg{
		rtLeg(from, to, day+"T08:00", day+"T12:00", "")}}
}

const outDay, backDay = "2027-03-09", "2027-03-16"

// legFares is one direction's list: cheaper one-stop fares, then a nonstop.
func legFares(from, to, day string, cheap int, first, nonstopPrice float64) []models.FlightResult {
	var fares []models.FlightResult
	for i := range cheap {
		fares = append(fares, oneStop(from, to, day, first+float64(i)))
	}
	if nonstopPrice > 0 {
		fares = append(fares, nonstop(from, to, day, nonstopPrice))
	}
	return fares
}

// searchReturn runs the whole round-trip search on stubbed sources.
func searchReturn(t *testing.T, out, back, native []models.FlightResult, opts SearchOptions) []models.FlightResult {
	t.Helper()
	home, there := out[0].Legs[0].DepartureAirport.Code, back[0].Legs[0].DepartureAirport.Code
	leg, skip := searchLeg, searchSkiplaggedNativeRT
	t.Cleanup(func() { searchLeg, searchSkiplaggedNativeRT = leg, skip })
	searchLeg = func(_ context.Context, _ *batchexec.Client, from, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		fares := out
		if from == there {
			fares = back
		}
		return &models.FlightSearchResult{Success: true, Count: len(fares), Flights: slices.Clone(fares),
			ProviderStatuses: []models.ProviderStatus{{ID: "kiwi", Status: models.StatusOK, Results: len(fares)}}}, nil
	}
	searchSkiplaggedNativeRT = func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions, string) ([]models.FlightResult, []models.ProviderStatus) {
		return slices.Clone(native), nil
	}
	opts.ReturnDate, opts.Currency, opts.afklmNewProvider = backDay, "EUR", noAFKLM
	res, err := searchRoundTripComposed(WithoutGooglePage(t.Context()), batchexec.NewTestClient("http://127.0.0.1:0"), home, there, outDay, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Flights) > roundTripMaxResults {
		t.Errorf("%d rows, want at most %d", len(res.Flights), roundTripMaxResults)
	}
	return res.Flights
}

func nativeReturn(price float64, dep string) models.FlightResult {
	return models.FlightResult{Price: price, Currency: "EUR", Provider: "skiplagged", FareType: models.FareRoundTrip, Stops: 2, Duration: 1200, Legs: []models.FlightLeg{
		rtLeg("HEL", "RIX", outDay+"T"+dep, outDay+"T19:00", "outbound"), rtLeg("RIX", "BCN", outDay+"T20:00", outDay+"T23:30", "outbound"),
		rtLeg("BCN", "RIX", backDay+"T"+dep, backDay+"T19:00", "inbound"), rtLeg("RIX", "HEL", backDay+"T20:00", backDay+"T21:00", "inbound")}}
}

func TestReturnSearch_KeepsTheNonstop(t *testing.T) {
	out := legFares("HEL", "BCN", outDay, 14, 86, 108)
	back := legFares("BCN", "HEL", backDay, 23, 69, 161)
	var native []models.FlightResult
	for i := range 14 {
		native = append(native, nativeReturn(140+float64(i), "06:00"))
	}
	for name, extra := range map[string][]models.FlightResult{"two tickets only": nil, "with cheaper single tickets": native} {
		got := searchReturn(t, out, back, extra, SearchOptions{})
		i := slices.IndexFunc(got, func(f models.FlightResult) bool { return nonstopWays(f) == 2 })
		if i < 0 || got[i].Price != 108+161 {
			t.Errorf("%s: nonstop both ways for 269 not in the list", name)
		}
		if want := 86.0 + 69; extra == nil && got[0].Price != want {
			t.Errorf("%s: first is %v, want the cheapest, %v", name, got[0].Price, want)
		}
		assertPriceSorted(t, name, got)
	}
}

// Three real trips searched on 2026-12-26: how many cheaper fares stood before
// the cheapest nonstop in each direction, and the prices.
func TestReturnSearch_KeepsTheNonstopOfThreeRealTrips(t *testing.T) {
	for _, trip := range []struct {
		from, to            string
		outBefore           int
		outFirst, outDirect float64
		backBefore          int
		backFirst, backDir  float64
	}{
		{"HEL", "BCN", 8, 86, 98, 23, 69, 161},
		{"HEL", "LIS", 26, 99, 196, 26, 91, 201},
		{"AMS", "ARN", 9, 83, 138, 0, 52, 52},
	} {
		got := searchReturn(t, legFares(trip.from, trip.to, outDay, trip.outBefore, trip.outFirst, trip.outDirect),
			legFares(trip.to, trip.from, backDay, trip.backBefore, trip.backFirst, trip.backDir), nil, SearchOptions{})
		if !slices.ContainsFunc(got, func(f models.FlightResult) bool {
			return nonstopWays(f) == 2 && f.Price == trip.outDirect+trip.backDir
		}) {
			t.Errorf("%s-%s: nonstop both ways for %v not in the list", trip.from, trip.to, trip.outDirect+trip.backDir)
		}
	}
}

// Nonstop in one direction only: that one is kept.
func TestReturnSearch_KeepsANonstopInOneDirection(t *testing.T) {
	got := searchReturn(t, legFares("HEL", "BCN", outDay, 14, 86, 208), legFares("BCN", "HEL", backDay, 23, 69, 0), nil, SearchOptions{})
	if !slices.ContainsFunc(got, func(f models.FlightResult) bool { return nonstopWays(f) == 1 && f.Price == 208+69 }) {
		t.Error("no row with the nonstop outbound for 277")
	}
}

func TestReturnSearch_WithoutANonstopTheListIsTheCheapest(t *testing.T) {
	got := searchReturn(t, legFares("HEL", "BCN", outDay, 14, 86, 0), legFares("BCN", "HEL", backDay, 23, 69, 0), nil, SearchOptions{})
	if len(got) != roundTripMaxResults || got[len(got)-1].Price > 86+69+4 {
		t.Errorf("%d rows, last %v; want the 12 cheapest", len(got), got[len(got)-1].Price)
	}
}

// The window's single ticket (#472) and the nonstop each keep a place.
func TestCapRoundTripRows_KeepsTheWindowFareAndTheNonstop(t *testing.T) {
	var rows []models.FlightResult
	for i := range 14 {
		rows = append(rows, nativeReturn(100+float64(i), "06:00"))
	}
	inWindow := nativeReturn(200, "11:00")
	pair := func(price float64, dep string) models.FlightResult {
		return models.FlightResult{Price: price, Currency: "EUR", FareType: models.FareSplitTickets, Legs: []models.FlightLeg{
			rtLeg("HEL", "BCN", outDay+"T"+dep, outDay+"T23:00", "outbound"), rtLeg("BCN", "HEL", backDay+"T"+dep, backDay+"T23:00", "inbound")}}
	}
	rows = append(rows, pair(150, "07:00"), inWindow, pair(300, "12:00"))
	got := capRoundTripRows(rows, "10:00", "", roundTripMaxResults)
	var prices []float64
	for _, f := range got {
		prices = append(prices, f.Price)
	}
	if want := []float64{100, 101, 102, 103, 104, 105, 106, 107, 108, 109, 200, 300}; !slices.Equal(prices, want) {
		t.Errorf("kept %v, want %v", prices, want)
	}
}

func TestNonstopWays(t *testing.T) {
	leg := func(dirs ...string) (legs []models.FlightLeg) {
		for _, d := range dirs {
			legs = append(legs, models.FlightLeg{Direction: d})
		}
		return legs
	}
	for _, c := range []struct {
		stops int
		legs  []models.FlightLeg
		want  int
	}{
		{0, leg(""), 1}, {0, leg("outbound", "inbound"), 2}, {1, leg("outbound", "inbound", "inbound"), 1}, {2, leg("outbound", "outbound", "inbound", "inbound"), 0},
		{1, leg(""), 0},                    // a summed-up one-stop fare
		{1, leg("outbound", "inbound"), 0}, // one direction has a stop, which one is not said
		{0, nil, 0},
	} {
		if got := nonstopWays(models.FlightResult{Stops: c.stops, Legs: c.legs}); got != c.want {
			t.Errorf("%d stops, %d legs: %d ways, want %d", c.stops, len(c.legs), got, c.want)
		}
	}
}
