package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/baggage"
	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/trip"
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

func TestDetectorInput_BaselineIsTheShownFare(t *testing.T) {
	in := detectorInput("HEL", "BCN", "2027-06-15", "", "EUR", 200, 2)
	if in.NaivePrice != 200 || in.Passengers != 2 {
		t.Errorf("baseline %v for %d, want the shown 200 for 2", in.NaivePrice, in.Passengers)
	}
}

func TestPrintTripPlan_FaresAreCountedOnce(t *testing.T) {
	models.UseColor = false
	stubTripPlanFX(t)
	one := func(price float64) []trip.PlanFlight { return []trip.PlanFlight{{Price: price, Currency: "EUR"}} }
	for want, roundTrip := range map[string][]trip.PlanFlight{
		"Flights: EUR 180 + Hotel: EUR 0 = Total EUR 180": nil,
		"Flights: EUR 150 + Hotel: EUR 0 = Total EUR 150": one(150),
	} {
		plan := &trip.PlanResult{Success: true, Nights: 2, Guests: 2, OutboundFlights: one(100), ReturnFlights: one(80),
			RoundTripFares: roundTrip, Summary: trip.PlanSummary{Currency: "EUR"}}
		out := captureStdout(t, func() { _ = printTripPlan(cancelledTestContext(t), "EUR", plan) })
		if !strings.Contains(out, want) {
			t.Errorf("want %q in:\n%s", want, out)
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
