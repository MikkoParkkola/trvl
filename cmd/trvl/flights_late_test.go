package main

import (
	"slices"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A late answer adds the fares below the cheapest one shown, in its currency, or
// what it has when the table shows no price.
func TestAddedLater(t *testing.T) {
	fares := func(currency string, prices ...float64) *models.FlightSearchResult {
		res := &models.FlightSearchResult{Success: true}
		for _, p := range prices {
			res.Flights = append(res.Flights, models.FlightResult{Price: p, Currency: currency})
		}
		return res
	}
	shown := fares("EUR", 0, 91, 85)
	for name, tc := range map[string]struct {
		shown, late *models.FlightSearchResult
		title       string
		want        []float64
	}{
		"cheaper":        {shown, fares("EUR", 70, 90, 0, 71, 72, 73), "Skiplagged answered later and is cheaper:", []float64{70, 71, 72}},
		"dearer":         {shown, fares("EUR", 85, 90), "", nil},
		"other currency": {shown, fares("USD", 70), "", nil},
		"no fares":       {shown, fares("EUR"), "", nil},
		"nothing shown":  {fares("EUR"), fares("EUR", 90, 95), "Skiplagged answered later:", []float64{90, 95}},
	} {
		title := addedLater(tc.shown, tc.late)
		var got []float64
		for _, f := range tc.late.Flights {
			got = append(got, f.Price)
		}
		if title != tc.title || !slices.Equal(got, tc.want) || tc.late.Count != len(tc.want) {
			t.Errorf("%s: %q with %v, want %q with %v", name, title, got, tc.title, tc.want)
		}
	}
}
