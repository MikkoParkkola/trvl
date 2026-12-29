package mcp

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// With no lounge page readable, every connection stays and the note names the
// airports nobody could check.
func TestApplyConnectionFiltersNamesUncheckedLounges(t *testing.T) {
	var riga, amsterdam models.FlightResult
	for airport, fare := range map[string]*models.FlightResult{"RIX": &riga, "AMS": &amsterdam} {
		fare.Legs = make([]models.FlightLeg, 2)
		fare.Legs[1].DepartureAirport.Code = airport
		fare.Legs[1].LayoverMinutes = 90
	}
	res := models.FlightSearchResult{
		Flights:       []models.FlightResult{riga, amsterdam},
		UnrankedFares: []models.FlightResult{riga},
	}
	offline, stop := context.WithCancel(context.Background())
	stop()

	applyConnectionFilters(offline, map[string]any{"lounge_required": true}, nil, &res)
	if want := "Lounges could not be checked at AMS, RIX. No flight was left out because of that."; res.LoungeNote != want {
		t.Errorf("note = %q, want %q", res.LoungeNote, want)
	}
	if res.Count != 2 || len(res.Flights) != 2 || len(res.UnrankedFares) != 1 {
		t.Errorf("a flight was lost: %+v", res)
	}
	applyConnectionFilters(offline, nil, nil, &res)
	if res.LoungeNote != "" {
		t.Errorf("lounges not asked for, yet the note is %q", res.LoungeNote)
	}
}
