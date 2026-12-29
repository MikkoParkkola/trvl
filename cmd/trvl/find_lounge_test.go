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

// Every way to run find keeps a flight whose stopover it could not check, and
// says so. Not parallel: it swaps findSearch.
func TestFindNamesTheAirportsItCouldNotCheck(t *testing.T) {
	models.UseColor = false
	stubFindSearch(t, func(context.Context, []string, []string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		fare := models.FlightResult{Price: 99, Currency: "EUR", Stops: 1, Legs: make([]models.FlightLeg, 2)}
		fare.Legs[0].DepartureAirport.Code = "HEL"
		fare.Legs[0].ArrivalAirport.Code = "RIX"
		fare.Legs[1].DepartureAirport.Code = "RIX"
		fare.Legs[1].ArrivalAirport.Code = "PRG"
		fare.Legs[1].LayoverMinutes = 90
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	})
	offline, stop := context.WithCancel(context.Background())
	stop() // no lounge page is read
	req := tripsearch.Request{Origin: "HEL", Destination: "PRG", Date: "2027-10-16", TopN: 3, LoungeRequired: true,
		PreferencesOverride: &preferences.Preferences{}}

	for name, run := range map[string]func() error{
		"table":       func() error { return runFind(offline, req, "", false, 3) },
		"json":        func() error { return runFind(offline, req, "json", false, 3) },
		"dates table": func() error { return runFindSweep(offline, req, "", 14, 0) },
		"dates json":  func() error { return runFindSweep(offline, req, "json", 14, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			out := captureStdout(t, func() {
				if err := run(); err != nil {
					t.Error(err)
				}
			})
			if strings.Count(out, "Lounges could not be checked at RIX.") != 1 || !strings.Contains(out, "99") {
				t.Errorf("want the fare and one note about RIX:\n%s", out)
			}
		})
	}
}
