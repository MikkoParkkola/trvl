package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/trip"
)

// MIK-11342: the trip plan banner states the trip; a matched feed deal is
// another search and prints as a labelled line after the whole plan, so
// "not part of the results above" is true.
func TestTripPlanKeepsFeedDealsOutOfTheBannerAndAfterThePlan(t *testing.T) {
	useFeedDeal(t)

	plan := &trip.PlanResult{Success: true, Origin: "TLL", Destination: "LIS", Nights: 4, Guests: 1}
	plan.DepartDate, plan.ReturnDate = "2027-03-05", "2027-03-09"
	plan.OutboundFlights = []trip.PlanFlight{{Price: 120, Currency: "EUR", Airline: "TAP", Flight: "TP9", Departure: "06:10", Arrival: "09:40"}}
	plan.ReturnFlights = []trip.PlanFlight{{Price: 95, Currency: "EUR", Airline: "TAP", Flight: "TP10", Departure: "18:00", Arrival: "23:30"}}
	plan.Hotels = []trip.PlanHotel{{Name: "Casa Alfama", PerNight: 90, Total: 360, Currency: "EUR"}}
	plan.Summary = trip.PlanSummary{FlightsTotal: 215, HotelTotal: 360, GrandTotal: 575, PerPerson: 575, PerDay: 144, Currency: "EUR"}

	out := captureStdout(t, func() {
		if err := printTripPlan(context.Background(), "", plan); err != nil {
			t.Errorf("printTripPlan: %v", err)
		}
	})
	boxEnd := strings.Index(out, "╯")
	if boxEnd < 0 {
		t.Fatalf("no banner box in output:\n%s", out)
	}
	if box := out[:boxEnd]; strings.Contains(box, "nonstop") || strings.Contains(box, "🔥") {
		t.Errorf("trip banner repeats a deal-feed claim:\n%s", box)
	}
	feed := strings.Index(out, "Deal feed (Google Flights): "+feedDealTitle)
	if feed < 0 {
		t.Fatalf("feed line missing:\n%s", out)
	}
	for _, section := range []string{"Outbound", "Casa Alfama", "Total"} {
		at := strings.Index(out, section)
		if at < 0 || at > feed {
			t.Errorf("%q must print before the feed line (at %d, feed at %d)", section, at, feed)
		}
	}
}
