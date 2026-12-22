package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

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
		if err := printFlightsTable(context.Background(), "HEL", "AMS", "", result, false); err != nil {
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
		if err := printFlightsTable(context.Background(), "HEL", "AMS", "", result, false); err != nil {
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
		if err := printFlightsTable(context.Background(), "HEL", "AMS", "", result, false); err != nil {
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

// A converted fare shows the amount it was, in the price cell.
func TestMIK11533_ConvertedFareShowsItsOriginalAmount(t *testing.T) {
	models.UseColor = false
	var fare models.FlightResult
	if err := json.Unmarshal([]byte(`{"price":108,"currency":"EUR","original_price":90,"original_currency":"USD"}`), &fare); err != nil {
		t.Fatal(err)
	}
	result := &models.FlightSearchResult{Success: true, Count: 1, TripType: "one_way", Flights: []models.FlightResult{fare}}
	out := captureStdout(t, func() {
		if err := printFlightsTable(context.Background(), "HEL", "AMS", "", result, false); err != nil {
			t.Errorf("printFlightsTable returned error: %v", err)
		}
	})
	if !strings.Contains(out, "~EUR 108 (USD 90)") {
		t.Errorf("price cell does not read \"~EUR 108 (USD 90)\":\n%s", out)
	}
}
