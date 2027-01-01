package flights

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// capturedRoundTrip is a real Kiwi answer: 1h20 at AMS out, 2h25 at PMI back.
func capturedRoundTrip(t *testing.T) kiwiItinerary {
	t.Helper()
	raw, err := os.ReadFile("testdata/kiwi_roundtrip.json")
	if err != nil {
		t.Fatal(err)
	}
	var all []kiwiItinerary
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	return all[0]
}

func withoutChange(leg *kiwiLeg) *kiwiLeg {
	return &kiwiLeg{From: leg.From, To: leg.To, DepartureTime: leg.DepartureTime, ArrivalTime: leg.ArrivalTime}
}

func TestKiwiChangeInEitherDirectionIsFlagged(t *testing.T) {
	both := capturedRoundTrip(t)
	for name, tc := range map[string]struct {
		out, back *kiwiLeg
		want      bool
	}{
		"only on the way out":  {both.Outbound, withoutChange(both.Inbound), true},
		"only on the way back": {withoutChange(both.Outbound), both.Inbound, true},
		"nonstop both ways":    {withoutChange(both.Outbound), withoutChange(both.Inbound), false},
	} {
		t.Run(name, func(t *testing.T) {
			got := mapKiwiItinerary(kiwiItinerary{Price: 1, Outbound: tc.out, Inbound: tc.back}, "EUR")
			if got.SelfConnect != tc.want || slices.Contains(got.Warnings, kiwiSelfConnectWarning) != tc.want {
				t.Errorf("SelfConnect = %v, Warnings = %q, want flagged = %v", got.SelfConnect, got.Warnings, tc.want)
			}
		})
	}
}

func TestKiwiShortChangesAreNamed(t *testing.T) {
	got := mapKiwiItinerary(capturedRoundTrip(t), "EUR")
	if len(got.Warnings) != 2 || got.Warnings[0] != kiwiSelfConnectWarning {
		t.Fatalf("Warnings = %q, want the usual one and one on short changes", got.Warnings)
	}
	for _, want := range []string{"1h20 at AMS", "2h25 at PMI"} {
		if !strings.Contains(got.Warnings[1], want) {
			t.Errorf("warning %q does not name %q", got.Warnings[1], want)
		}
	}
}

func TestShortChangeLimit(t *testing.T) {
	for minutes, want := range map[int]bool{0: false, 1: true, 179: true, 180: false, 600: false} {
		legs := []models.FlightLeg{{ArrivalAirport: models.AirportInfo{Code: "AMS"}}, {DepartureAirport: models.AirportInfo{Code: "AMS"}, LayoverMinutes: minutes}}
		if got := shortChangeWarning(legs) != ""; got != want {
			t.Errorf("%d minutes: warned = %v, want %v", minutes, got, want)
		}
	}
}

func TestShortChangeBetweenAirportsNamesBoth(t *testing.T) {
	got := shortChangeWarning([]models.FlightLeg{
		{ArrivalAirport: models.AirportInfo{Code: "LHR"}},
		{DepartureAirport: models.AirportInfo{Code: "LGW"}, LayoverMinutes: 120},
	})
	if !strings.Contains(got, "2h00 from LHR to LGW") {
		t.Errorf("warning %q does not name both airports", got)
	}
}
