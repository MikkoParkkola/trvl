package flights

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Old behaviour caught: the baseline came from the cheapest flight but its
// currency from the first one, and the detectors never saw who was travelling.
func TestTrueSavings_BaselineAndCurrencyComeFromTheSameFlight(t *testing.T) {
	prev := composeHackSaving
	t.Cleanup(func() { composeHackSaving = prev })
	var got HackComposeRequest
	composeHackSaving = func(_ context.Context, req HackComposeRequest) *models.HackSaving {
		got = req
		return nil
	}
	result := &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{
		{Price: 900, Currency: "SEK"}, {Price: 80, Currency: "EUR"},
	}}
	opts := SearchOptions{Adults: 2, CheckedBags: 1, CabinClass: models.Business}
	attachFlightHackSaving(savingsAsked(), result, "HEL", "CDG", "2027-05-07", opts)

	if got.NaivePrice != 80 || got.Currency != "EUR" {
		t.Errorf("baseline %v %s, want 80 EUR", got.NaivePrice, got.Currency)
	}
	if got.Search.Adults != 2 || got.Search.CheckedBags != 1 || got.Search.CabinClass != models.Business {
		t.Errorf("search options not passed on: %+v", got.Search)
	}
}
