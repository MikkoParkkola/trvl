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

func findFareIn(currency string, price float64) tripsearch.SearchFunc {
	return func(_ context.Context, _, _ []string, date string, _ flights.SearchOptions) (*models.FlightSearchResult, error) {
		leg := models.FlightLeg{DepartureTime: date + "T09:00"}
		leg.DepartureAirport.Code, leg.ArrivalAirport.Code = "AMS", "PRG"
		fare := models.FlightResult{Price: price, Currency: currency, Legs: []models.FlightLeg{leg}}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	}
}

// trvl find names a bundle's price in the currency it is in, not always in euro.
// The date sweep ranks in the ranking currency (EUR here): USD bundles are left
// out of it, and said to be.
func TestMIK11533_FindPricesAreInTheirOwnCurrency(t *testing.T) {
	models.UseColor = false
	withTempHome(t)
	req := tripsearch.Request{Origin: "AMS", Destination: "PRG", Date: "2026-10-17", TopN: 3, PreferencesOverride: &preferences.Preferences{}}
	for _, c := range []struct{ currency, single, sweep string }{
		{"USD", "1. USD 108 ", "3 bundles with no currency, or no exchange rate to EUR, left out"},
		{"EUR", "1. €108 ", "1. EUR 108 "},
	} {
		stubFindSearch(t, findFareIn(c.currency, 108))
		single := captureStdout(t, func() { _ = runFind(context.Background(), req, "", false, 3) })
		if !strings.Contains(single, c.single) {
			t.Errorf("%s single date: output = %q, want %q", c.currency, single, c.single)
		}
		sweep := captureStdout(t, func() { _ = runFindSweep(context.Background(), req, "", 14, 0) })
		if !strings.Contains(sweep, c.sweep) {
			t.Errorf("%s sweep: output = %q, want %q", c.currency, sweep, c.sweep)
		}
	}
}
