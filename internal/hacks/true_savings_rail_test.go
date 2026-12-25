package hacks

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Old behaviour caught: a round-trip fare was shown as the price of the flight
// out, with the train back added, and the difference reported as a saving.
func TestTrueSavings_OpenJawRailReturnIsATip(t *testing.T) {
	m := &fakeMarket{
		flights: map[string][]models.FlightResult{
			"AMS>CDG|" + tsOut + "|" + tsRet: fly(500, tsOut+"T08:00", tsOut+"T09:00", "AMS", "CDG"),
			"ZWE>CDG|" + tsOut + "|" + tsRet: fly(260, tsOut+"T08:00", tsOut+"T09:00", "ZWE", "CDG"),
		},
		ground: map[string][]models.GroundRoute{"CDG>AMS|" + tsRet: ride(70, tsRet+"T08:00", tsRet+"T12:00")},
	}
	hs := detectType(t, m.input("AMS", "CDG", tsRet, 500), "open_jaw_rail_return")
	if len(hs) != 1 {
		t.Fatalf("got %d tips, want 1", len(hs))
	}
	if h := hs[0]; h.Price != 0 || h.Savings != 0 || h.Bundle != nil {
		t.Errorf("price %v, savings %v, bundle %+v; want a tip without a total", h.Price, h.Savings, h.Bundle)
	}
	m.ground = nil
	if hs := detectType(t, m.input("AMS", "CDG", tsRet, 500), "open_jaw_rail_return"); len(hs) != 0 {
		t.Errorf("no train found, still got %+v", hs)
	}
}

// Old behaviour caught: the rail and fly detector called on its own reported
// the difference to its own search, not to the fare the user saw.
func TestTrueSavings_RailFlyAloneUsesTheUsersFare(t *testing.T) {
	m := &fakeMarket{flights: map[string][]models.FlightResult{
		"AMS>HEL|" + tsOut + "|": fly(990, tsOut+"T08:00", tsOut+"T11:00", "AMS", "HEL"),
		"ZWE>HEL|" + tsOut + "|": fly(300, tsOut+"T08:00", tsOut+"T11:00", "ZWE", "HEL"),
	}}
	if hs := DetectRailFly(context.Background(), m.input("AMS", "HEL", "", 250)); len(hs) != 0 {
		t.Errorf("user pays 250, offered %+v", hs)
	}
	hs := DetectRailFly(context.Background(), m.input("AMS", "HEL", "", 500))
	if len(hs) != 1 || hs[0].Price != 300 || hs[0].Savings != 200 {
		t.Errorf("got %+v, want one offer at 300 saving 200", hs)
	}
}

// Old behaviour caught: tips save nothing, so all of one type looked alike and
// only the first was kept.
func TestTrueSavings_TipsForTwoAirlinesBothStay(t *testing.T) {
	useRoster(t, func(context.Context, DetectorInput) []Hack {
		return []Hack{
			{Type: "tip", Title: "Pay SAS in kronor", Currency: "EUR"},
			{Type: "tip", Title: "Pay LOT in zloty", Currency: "EUR"},
			{Type: "tip", Title: "Pay LOT in zloty", Currency: "EUR"},
		}
	})
	if hs, _ := DetectAll(context.Background(), (&fakeMarket{}).input("HEL", "CPH", "", 100)); len(hs) != 2 {
		t.Errorf("got %+v, want both airlines once", hs)
	}
}
