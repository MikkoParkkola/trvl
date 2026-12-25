package main

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// The rail and fly tip under a flight search compares with the fare on screen
// and is searched for the same people and cabin. It used to compare with its
// own search, for one adult in economy.
func TestFlightTipsRailFlyComparesWithTheShownFare(t *testing.T) {
	for _, c := range []struct {
		shown float64
		want  string
	}{{250, ""}, {500, "saves EUR 200"}} {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var mu sync.Mutex
		var asked []flights.SearchOptions
		opts := flights.SearchOptions{Adults: 1, CabinClass: models.Business,
			SearchOverride: func(_ context.Context, from, _, _ string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
				mu.Lock()
				asked = append(asked, o)
				mu.Unlock()
				price := map[string]float64{"AMS": 990, "ZWE": 300}[from]
				if from == "ZWE" {
					cancel() // the fare is in; no live train search after it
				}
				return &models.FlightSearchResult{Success: price > 0, Flights: []models.FlightResult{{Price: price, Currency: "EUR"}}}, nil
			}}
		result := &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{{Price: c.shown, Currency: "EUR"}}}
		out := captureStdout(t, func() {
			maybeShowFlightHackTips(ctx, []string{"AMS"}, []string{"HEL"}, "2027-05-07", "", opts, result, false)
		})
		if c.want == "" && strings.Contains(out, "Rail+Fly") || !strings.Contains(out, c.want) {
			t.Errorf("shown %v: tips = %q, want %q", c.shown, out, c.want)
		}
		if len(asked) == 0 {
			t.Errorf("shown %v: no rail search seen", c.shown)
		}
		for _, o := range asked {
			if o.CabinClass != models.Business {
				t.Errorf("shown %v: rail search in cabin %v", c.shown, o.CabinClass)
				break
			}
		}
	}
}
