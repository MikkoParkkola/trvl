package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/deals"
	"github.com/MikkoParkkola/trvl/internal/models"
)

const feedDealTitle = "Norwegian nonstop to Barcelona from €85"

// useFeedDeal makes every route search match one Google feed deal, and puts the
// matcher and the colour setting back when the test ends.
func useFeedDeal(t *testing.T) {
	t.Helper()
	prevColor, prevMatch := models.UseColor, matchRouteDeals
	models.UseColor = false
	matchRouteDeals = func(context.Context, string, string) []deals.Deal {
		return []deals.Deal{{Title: feedDealTitle, Source: "google"}}
	}
	t.Cleanup(func() { models.UseColor, matchRouteDeals = prevColor, prevMatch })
}

// MIK-11342: the box at the top of a flight search describes the rows that
// came back. A matched deal from a feed is a different search, so it never
// sits in that box: it is one labelled line below the table.
func TestFlightsBannerDescribesOnlyTheReturnedRows(t *testing.T) {
	useFeedDeal(t)

	// Both rows have a stop: the result set holds no nonstop.
	result := &models.FlightSearchResult{
		Success: true, Count: 2, TripType: "one_way",
		Flights: []models.FlightResult{
			{Price: 85, Currency: "EUR", Duration: 570, Stops: 1, Legs: []models.FlightLeg{{
				DepartureAirport: models.AirportInfo{Code: "HEL"}, ArrivalAirport: models.AirportInfo{Code: "BCN"},
				DepartureTime: "07:00", ArrivalTime: "16:30", Airline: "Norwegian", FlightNumber: "DY1",
			}}},
			{Price: 120, Currency: "EUR", Duration: 600, Stops: 1, Legs: []models.FlightLeg{{
				DepartureAirport: models.AirportInfo{Code: "HEL"}, ArrivalAirport: models.AirportInfo{Code: "BCN"},
				DepartureTime: "08:00", ArrivalTime: "18:00", Airline: "Lufthansa", FlightNumber: "LH2",
			}}},
		},
	}
	out := captureStdout(t, func() {
		if err := printFlightsTable(context.Background(), "HEL", "BCN", "", result, false); err != nil {
			t.Errorf("printFlightsTable: %v", err)
		}
	})

	boxEnd := strings.Index(out, "╯")
	if boxEnd < 0 {
		t.Fatalf("no banner box in output:\n%s", out)
	}
	box, rest := out[:boxEnd], out[boxEnd:]
	if strings.Contains(strings.ToLower(box), "nonstop") || strings.Contains(box, "🔥") {
		t.Errorf("banner repeats a deal-feed claim:\n%s", box)
	}
	if !strings.Contains(box, "Found 2 flights") {
		t.Errorf("banner lacks the result count:\n%s", box)
	}
	want := "Deal feed (Google Flights): Norwegian nonstop to Barcelona from €85"
	if !strings.Contains(rest, want) || !strings.Contains(rest, "not part of the results above") {
		t.Errorf("feed line missing or unlabelled; want %q below the table:\n%s", want, rest)
	}
}

// A deal whose source key is not in the display map still reads with a name.
func TestDealFeedLineNeverHasABlankLabel(t *testing.T) {
	line := dealFeedLine(deals.Deal{Title: "Cheap to Rome", Source: "unmapped"})
	if strings.Contains(line, "()") || strings.Contains(line, "(): ") || !strings.Contains(line, "unmapped") {
		t.Errorf("blank or lost source label: %q", line)
	}
}
