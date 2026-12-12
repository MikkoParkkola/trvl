package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/deals"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/trip"
)

// MIK-11342: the trip plan banner states the trip; a matched feed deal is
// another search and prints as a labelled line below it.
func TestTripPlanBannerKeepsFeedDealsOut(t *testing.T) {
	models.UseColor = false
	prev := flightsMatchDeals
	flightsMatchDeals = func(context.Context, string, string) []deals.Deal {
		return []deals.Deal{{Title: "Norwegian nonstop to Barcelona from €85", Source: "google"}}
	}
	t.Cleanup(func() { flightsMatchDeals = prev })

	result := &trip.PlanResult{Success: true, Origin: "HEL", Destination: "BCN", Nights: 3, Guests: 1}
	out := captureStdout(t, func() {
		if err := printTripPlan(context.Background(), "", result); err != nil {
			t.Errorf("printTripPlan: %v", err)
		}
	})
	boxEnd := strings.Index(out, "╯")
	if boxEnd < 0 {
		t.Fatalf("no banner box in output:\n%s", out)
	}
	box, rest := out[:boxEnd], out[boxEnd:]
	if strings.Contains(box, "nonstop") || strings.Contains(box, "🔥") {
		t.Errorf("trip banner repeats a deal-feed claim:\n%s", box)
	}
	if !strings.Contains(rest, "Deal feed (Google Flights): Norwegian nonstop to Barcelona from €85") {
		t.Errorf("feed line missing below the banner:\n%s", rest)
	}
}
