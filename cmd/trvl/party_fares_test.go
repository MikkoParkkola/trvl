package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11941: a flight price is the total for every traveller searched for, and
// the terminal says so once, above the prices.
const partyNote = "Prices are the total for all 2 travellers."

func partyResult() *models.FlightSearchResult {
	return &models.FlightSearchResult{Success: true, Count: 1, TripType: "one_way", Flights: []models.FlightResult{{
		Price: 200, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: "FR", Airline: "Ryanair"}},
	}}}
}

func TestPrintFlightsTable_SaysThePriceIsForTheParty(t *testing.T) {
	models.UseColor = false
	withTempHome(t)
	saved := allInCostIn
	t.Cleanup(func() { allInCostIn = saved })
	party := 0
	allInCostIn = func(_ context.Context, price float64, _, _ string, _, _ bool, _ []baggage.FFStatus, p int) (float64, string, bool) {
		party = p
		return price, "", true
	}
	for adults, times := range map[int]int{1: 0, 2: 1} {
		out := captureStdout(t, func() {
			_ = printFlightsTable(cancelledTestContext(t), "HEL", "AMS", partyResult(), false, adults)
		})
		if strings.Count(out, partyNote) != times || (times == 1 && strings.Index(out, partyNote) > strings.Index(out, "EUR 200")) {
			t.Errorf("%d adults: want the note %d times, above the table:\n%s", adults, times, out)
		}
		if party != adults {
			t.Errorf("%d adults: bag fees counted for %d", adults, party)
		}
	}
}

func TestCabinComparison_SaysThePriceIsForTheParty(t *testing.T) {
	models.UseColor = false
	for adults, times := range map[int]int{1: 0, 2: 1} {
		opts := flights.SearchOptions{Adults: adults, SearchOverride: func(context.Context, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
			return partyResult(), nil
		}}
		out := captureStdout(t, func() {
			_ = runCabinComparison(t.Context(), []string{"HEL"}, []string{"AMS"}, "2027-06-15", opts, "table")
		})
		if strings.Count(out, partyNote) != times || (times == 1 && strings.Index(out, partyNote) > strings.Index(out, "EUR 200")) {
			t.Errorf("%d adults: want the note %d times, above the table:\n%s", adults, times, out)
		}
	}
}

func TestHelpSaysWhoAPriceIsFor(t *testing.T) {
	if got := flightsCmd().Flag("adults").Usage; !strings.Contains(got, "total for all travellers") {
		t.Errorf("flights --adults help = %q", got)
	}
	if got := datesCmd().Flag("adults").Usage; !strings.Contains(got, "total for all travellers") {
		t.Errorf("dates --adults help = %q", got)
	}
	watch := watchAddCmd()
	if !strings.Contains(watch.Long, "for one adult") || !strings.Contains(watch.Flag("below").Usage, "for one adult") {
		t.Errorf("watch add help does not say flight prices are for one adult: %q", watch.Flag("below").Usage)
	}
}
