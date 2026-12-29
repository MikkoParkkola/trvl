package flights

import (
	"errors"
	"slices"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestFilterByLoungeAccess(t *testing.T) {
	// Every leg names its departure airport and the layover before it.
	leg := func(from string, layover int) models.FlightLeg {
		return models.FlightLeg{DepartureAirport: models.AirportInfo{Code: from}, LayoverMinutes: layover}
	}
	via := func(name string, legs ...models.FlightLeg) models.FlightResult {
		return models.FlightResult{BookingURL: name, Legs: legs}
	}
	var asked []string
	hasLounge := func(airport string) (bool, error) {
		asked = append(asked, airport)
		switch airport {
		case "AMS":
			return true, nil
		case "RIX":
			return false, errors.New("page not read")
		}
		return false, nil
	}
	kept, unchecked := FilterByLoungeAccess([]models.FlightResult{
		via("nonstop", leg("HEL", 0)),
		via("lounge", leg("HEL", 0), leg("AMS", 90)),
		via("none", leg("HEL", 0), leg("QQQ", 90)),
		via("unknown", leg("HEL", 0), leg("rix ", 90)),
		via("unknown and none", leg("HEL", 0), leg("RIX", 90), leg("QQQ", 60)),
		via("round trip, stop on the way back", leg("HEL", 0), leg("JFK", 0), leg("QQQ", 90)),
		via("round trip, nonstop both ways", leg("HEL", 0), leg("JFK", 0)),
		via("no airport code", leg("HEL", 0), leg("", 90)),
	}, hasLounge)

	var got []string
	for _, f := range kept {
		got = append(got, f.BookingURL)
	}
	if want := []string{"nonstop", "lounge", "unknown", "round trip, nonstop both ways", "no airport code"}; !slices.Equal(got, want) {
		t.Errorf("kept %q, want %q", got, want)
	}
	if want := []string{"RIX"}; !slices.Equal(unchecked, want) {
		t.Errorf("unchecked %q, want %q", unchecked, want)
	}
	if want := []string{"AMS", "QQQ", "RIX"}; !slices.Equal(asked, want) {
		t.Errorf("asked for %q, want each airport once: %q", asked, want)
	}
}
