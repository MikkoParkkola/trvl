package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11533: what the flights table says about fares that are not comparable,
// about the one it calls cheapest, and about a fare that was converted.

// The cheapest line is picked over fares that have a price: a first row with
// no price is not the cheapest.
func TestMIK11533_CheapestLineSkipsAnUnpricedFirstRow(t *testing.T) {
	models.UseColor = false
	result := &models.FlightSearchResult{
		Success:  true,
		Count:    3,
		TripType: "one_way",
		Flights: []models.FlightResult{
			{Price: 0, Currency: "EUR"},
			{Price: 120, Currency: "EUR", Stops: 1},
			{Price: 100, Currency: "EUR", Stops: 1},
		},
	}
	out := captureStdout(t, func() {
		if err := printFlightsTable(cancelledTestContext(t), "HEL", "AMS", result, false, 1); err != nil {
			t.Errorf("printFlightsTable returned error: %v", err)
		}
	})
	if !strings.Contains(out, "Cheapest: EUR 100") {
		t.Errorf("output has no \"Cheapest: EUR 100\" line:\n%s", out)
	}
}

// A reply with no comparable fare still shows the fares that had no rate, apart.
func TestMIK11533_UnrankedOnlyReplyShowsItsFares(t *testing.T) {
	models.UseColor = false
	result := &models.FlightSearchResult{
		Success:       true,
		TripType:      "one_way",
		UnrankedFares: []models.FlightResult{{Price: 90, Currency: "XYZ"}},
	}
	out := captureStdout(t, func() {
		if err := printFlightsTable(cancelledTestContext(t), "HEL", "AMS", result, false, 1); err != nil {
			t.Errorf("printFlightsTable returned error: %v", err)
		}
	})
	if !strings.Contains(out, "XYZ 90") {
		t.Errorf("output does not show the XYZ 90 fare:\n%s", out)
	}
}

// Fares shown apart are listed under the table too, never in the table.
func TestMIK11533_UnrankedFaresAreListedApartFromTheTable(t *testing.T) {
	models.UseColor = false
	result := &models.FlightSearchResult{
		Success:       true,
		Count:         1,
		TripType:      "one_way",
		Flights:       []models.FlightResult{{Price: 100, Currency: "EUR"}},
		UnrankedFares: []models.FlightResult{{Price: 90, Currency: "XYZ"}},
	}
	out := captureStdout(t, func() {
		if err := printFlightsTable(cancelledTestContext(t), "HEL", "AMS", result, false, 1); err != nil {
			t.Errorf("printFlightsTable returned error: %v", err)
		}
	})
	if !strings.Contains(out, "XYZ 90") {
		t.Errorf("output does not show the XYZ 90 fare:\n%s", out)
	}
	if !strings.Contains(out, "Cheapest: EUR 100") {
		t.Errorf("the XYZ fare must not be the cheapest line:\n%s", out)
	}
}

// Not red-first: no test seam existed on main for the all-in conversion. A
// fare whose baggage fee has no exchange rate shows no all-in cost.
func TestMIK11533_AllInIsNotAvailableWhenTheFeeCannotBeConverted(t *testing.T) {
	models.UseColor = false
	saved := allInCostIn
	t.Cleanup(func() { allInCostIn = saved })
	allInCostIn = func(context.Context, float64, string, string, baggage.FareBags, bool, bool, []baggage.FFStatus, int) (float64, string, bool) {
		return 0, "", false
	}
	result := &models.FlightSearchResult{
		Success:  true,
		Count:    1,
		TripType: "one_way",
		Flights: []models.FlightResult{{
			Price: 100, Currency: "USD",
			Legs: []models.FlightLeg{{AirlineCode: "FR", Airline: "Ryanair"}},
		}},
	}
	out := captureStdout(t, func() {
		if err := printFlightsTable(cancelledTestContext(t), "HEL", "AMS", result, false, 1); err != nil {
			t.Errorf("printFlightsTable returned error: %v", err)
		}
	})
	if !strings.Contains(out, "All-in") || !strings.Contains(out, "n/a") {
		t.Errorf("table has no All-in column reading n/a:\n%s", out)
	}
}

// Not red-first: the options were built inline in the command. The currency
// flag ranks, budgets and shows; Google's market parameter stays unset.
func TestMIK11533_CurrencyFlagsReachTheSearchOptions(t *testing.T) {
	var opts flights.SearchOptions
	applyCurrencyFlags(&opts, "USD", 100)
	if opts.RankingCurrency != "USD" || opts.MaxPrice != 100 {
		t.Errorf("options = %+v, want RankingCurrency USD and MaxPrice 100", opts)
	}
	if opts.Currency != "" {
		t.Errorf("Currency = %q, want it left unset: it is Google's market parameter", opts.Currency)
	}
}

// A price limit that alone left nothing says what is above it, not only
// "No flights found".
func TestMIK11533_EmptyResultNamesTheFaresAboveTheLimit(t *testing.T) {
	models.UseColor = false
	result := &models.FlightSearchResult{
		Success:    true,
		TripType:   "one_way",
		BudgetNote: "2 fares above the 105 EUR limit; the cheapest is 108 EUR",
	}
	out := captureStdout(t, func() {
		if err := printFlightsTable(cancelledTestContext(t), "HEL", "AMS", result, false, 1); err != nil {
			t.Errorf("printFlightsTable returned error: %v", err)
		}
	})
	if !strings.Contains(out, "2 fares above the 105 EUR limit; the cheapest is 108 EUR") {
		t.Errorf("output does not say what is above the limit:\n%s", out)
	}
}

// When no exchange rate existed and fares are listed apart, the table says why.
func TestMIK11533_TableSaysWhyFaresAreListedApart(t *testing.T) {
	models.UseColor = false
	result := &models.FlightSearchResult{
		Success:       true,
		TripType:      "one_way",
		UnrankedFares: []models.FlightResult{{Price: 90, Currency: "USD"}},
		CurrencyNote:  "no exchange rate from USD to EUR: fares listed apart, not ranked",
	}
	out := captureStdout(t, func() {
		if err := printFlightsTable(cancelledTestContext(t), "HEL", "AMS", result, false, 1); err != nil {
			t.Errorf("printFlightsTable returned error: %v", err)
		}
	})
	for _, want := range []string{"1 fare listed apart", "no exchange rate from USD to EUR: fares listed apart, not ranked", "USD 90"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// The list of fares apart is bounded; what it holds back is counted.
func TestMIK11533_TableCountsTheFaresTheListHoldsBack(t *testing.T) {
	models.UseColor = false
	result := &models.FlightSearchResult{
		Success:         true,
		TripType:        "one_way",
		UnrankedFares:   []models.FlightResult{{Price: 90, Currency: "XYZ"}},
		UnrankedOmitted: 3,
	}
	out := captureStdout(t, func() {
		if err := printFlightsTable(cancelledTestContext(t), "HEL", "AMS", result, false, 1); err != nil {
			t.Errorf("printFlightsTable returned error: %v", err)
		}
	})
	if !strings.Contains(out, "and 3 more not listed") {
		t.Errorf("output does not count the fares held back:\n%s", out)
	}
}

// A converted fare shows the amount it was, in the price cell.
func TestMIK11533_ConvertedFareShowsItsOriginalAmount(t *testing.T) {
	models.UseColor = false
	var fare models.FlightResult
	if err := json.Unmarshal([]byte(`{"price":108,"currency":"EUR","original_price":90,"original_currency":"USD"}`), &fare); err != nil {
		t.Fatal(err)
	}
	result := &models.FlightSearchResult{Success: true, Count: 1, TripType: "one_way", Flights: []models.FlightResult{fare}}
	out := captureStdout(t, func() {
		if err := printFlightsTable(cancelledTestContext(t), "HEL", "AMS", result, false, 1); err != nil {
			t.Errorf("printFlightsTable returned error: %v", err)
		}
	})
	if !strings.Contains(out, "~EUR 108 (USD 90)") {
		t.Errorf("price cell does not read \"~EUR 108 (USD 90)\":\n%s", out)
	}
}
