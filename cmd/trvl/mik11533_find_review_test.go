package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/MikkoParkkola/trvl/internal/tripsearch"
)

func bundleFrom(origin, currency string, price float64) models.FlightResult {
	leg := models.FlightLeg{DepartureTime: "2026-10-17T09:00"}
	leg.DepartureAirport.Code, leg.ArrivalAirport.Code = origin, "PRG"
	return models.FlightResult{Price: price, Currency: currency, Legs: []models.FlightLeg{leg}}
}

func findBundles(fls ...models.FlightResult) tripsearch.SearchFunc {
	return func(context.Context, []string, []string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Count: len(fls), Flights: fls}, nil
	}
}

var findReq = tripsearch.Request{Origin: "AMS", Destination: "PRG", Date: "2026-10-17", TopN: 3, PreferencesOverride: &preferences.Preferences{}}

// The direct baseline a saving is measured from is a priced direct fare in the
// shown bundle's currency, not a cheaper number in another currency.
func TestMIK11533_FindSavingIsMeasuredInTheBundleCurrency(t *testing.T) {
	models.UseColor = false
	withTempHome(t)
	stubFindSearch(t, findBundles(bundleFrom("AMS", "USD", 100), bundleFrom("ZWE", "EUR", 150), bundleFrom("AMS", "EUR", 200)))
	out := captureStdout(t, func() { _ = runFind(context.Background(), findReq, "", false, 3) })
	if !strings.Contains(out, "[saves €50 vs direct]") {
		t.Errorf("find = %q, want the rail+fly bundle saving €50 against the EUR 200 direct fare", out)
	}
}

// The date sweep ranks in one currency before it keeps the top bundles: a
// bundle in another currency is left out of the ranking, and the table says so.
func TestMIK11533_FindSweepRanksInOneCurrency(t *testing.T) {
	models.UseColor = false
	withTempHome(t) // no display currency: the ranking currency is EUR
	first := ""
	stubFindSearch(t, func(ctx context.Context, o, d []string, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
		if first == "" {
			first = date
		}
		fare := bundleFrom("AMS", "EUR", 150)
		if date == first {
			fare = bundleFrom("AMS", "USD", 10)
		}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	})
	req := findReq
	req.TopN = 1
	out := captureStdout(t, func() { _ = runFindSweep(context.Background(), req, "", 14, 0) })
	if !strings.Contains(out, "1. EUR 150 ") || strings.Contains(out, ". USD 10") {
		t.Errorf("sweep = %q, want EUR 150 first and the USD bundle not ranked", out)
	}
	if !strings.Contains(out, "Not compared (no currency, or no exchange rate") || !strings.Contains(out, "  USD 10") {
		t.Errorf("sweep = %q, want the USD bundle listed apart as not compared", out)
	}
}

// The flight tips are worked out from the cheapest priced fare: a zero first
// row is no price.
func TestMIK11533_FlightTipsUseThePricedFare(t *testing.T) {
	result := &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{
		{Price: 0, Currency: "EUR"}, {Price: 100, Currency: "EUR"},
	}}
	out := captureStdout(t, func() {
		maybeShowFlightHackTips(context.Background(), []string{"HEL"}, []string{"BCN"}, "2026-07-01", "", flights.SearchOptions{Adults: 4}, result, false)
	})
	// The group tip needs a priced fare. No fare per person was searched, so it
	// claims no amount.
	if !strings.Contains(out, "Search individually") || strings.Contains(out, "saves") {
		t.Errorf("tips = %q, want the group tip without an amount", out)
	}
}

// In the date sweep an unpriced bundle never takes a slot ahead of a priced
// one or claims a saving, and the fares each date listed apart are counted.
func TestMIK11533_FindSweepKeepsUnpricedOutOfTheTop(t *testing.T) {
	models.UseColor = false
	withTempHome(t)
	search := findBundles(bundleFrom("ZWE", "EUR", 0), bundleFrom("AMS", "EUR", 150))
	stubFindSearch(t, func(ctx context.Context, o, d []string, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
		res, err := search(ctx, o, d, date, opts)
		res.UnrankedFares, res.UnrankedOmitted = []models.FlightResult{{Price: 80, Currency: "USD"}}, 1
		return res, err
	})
	req := findReq
	req.TopN = 4 // room for one unpriced bundle below the three priced ones
	out := captureStdout(t, func() { _ = runFindSweep(context.Background(), req, "", 14, 0) })
	if !strings.Contains(out, "1. EUR 150 ") || !strings.Contains(out, "4. unpriced") || strings.Contains(out, "[saves") {
		t.Errorf("sweep = %q, want three EUR 150 first, the unpriced bundle 4th, no saving claimed", out)
	}
	if !strings.Contains(out, "Not compared (no currency") || !strings.Contains(out, "and 3 more not listed") {
		t.Errorf("sweep = %q, want the listed-apart fares shown and the 3 left out of that list counted", out)
	}
}

// The one-date find claims no saving for an unpriced bundle, and its JSON
// carries the fares the search listed apart.
func TestMIK11533_FindKeepsUnpricedFromSavingsAndListsTheUnranked(t *testing.T) {
	models.UseColor = false
	withTempHome(t)
	search := findBundles(bundleFrom("ZWE", "EUR", 0), bundleFrom("AMS", "EUR", 150))
	stubFindSearch(t, func(ctx context.Context, o, d []string, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
		res, err := search(ctx, o, d, date, opts)
		res.UnrankedFares, res.UnrankedOmitted = []models.FlightResult{{Price: 80, Currency: "USD"}}, 1
		return res, err
	})
	table := captureStdout(t, func() { _ = runFind(context.Background(), findReq, "", false, 3) })
	if strings.Contains(table, "[saves") || strings.Contains(table, "€0") || !strings.Contains(table, "unpriced") {
		t.Errorf("find = %q, want the unpriced bundle shown as unpriced, with no saving", table)
	}
	if !strings.Contains(table, "Not compared (no currency") || !strings.Contains(table, "and 1 more not listed") {
		t.Errorf("find = %q, want the listed-apart fares and their omission count in the table", table)
	}
	out := captureStdout(t, func() { _ = runFind(context.Background(), findReq, "json", false, 3) })
	if !strings.Contains(out, `"unranked_fares"`) || !strings.Contains(out, `"unranked_omitted": 1`) {
		t.Errorf("json = %q, want unranked_fares and unranked_omitted", out)
	}
}
