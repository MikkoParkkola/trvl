package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// legFare is a plausible one-way fare of 300 EUR on the given day.
func legFare(from, to, day string) models.FlightResult {
	return models.FlightResult{
		Price: 300, Currency: "EUR", Provider: "kiwi", Duration: 140,
		Legs: []models.FlightLeg{{
			DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to},
			DepartureTime: day + "T07:00", ArrivalTime: day + "T09:20",
		}},
	}
}

// roundTripOfPairs runs AMS-BCN 8 to 15 April 2027 with the two one-way legs
// answered by the stub (300 EUR each, so a composed pair is 600 EUR) and no
// native source answering.
func roundTripOfPairs(t *testing.T, limit int) *models.FlightSearchResult {
	t.Helper()
	savedLeg, savedNative := searchLeg, searchSkiplaggedNativeRT
	t.Cleanup(func() { searchLeg, searchSkiplaggedNativeRT = savedLeg, savedNative })
	searchLeg = func(_ context.Context, _ *batchexec.Client, from, to, day string, _ SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{legFare(from, to, day)}}, nil
	}
	searchSkiplaggedNativeRT = func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions, string) ([]models.FlightResult, []models.ProviderStatus) {
		return nil, nil
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	result, err := SearchFlightsWithClient(t.Context(), batchexec.NewTestClient(srv.URL), "AMS", "BCN", "2027-04-08",
		SearchOptions{ReturnDate: "2027-04-15", MaxPrice: limit, afklmNewProvider: noAFKLM})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// The price limit of a round trip is its total: a composed pair of two legs
// that are each within it, but whose sum is not, is not returned.
func TestMIK11533_RoundTripBudgetHoldsForComposedPairs(t *testing.T) {
	over := roundTripOfPairs(t, 500)
	for _, f := range over.Flights {
		t.Errorf("pair of %.0f %s is returned under a 500 limit", f.Price, f.Currency)
	}
	if over.BudgetNote != "1 fare above the 500 EUR limit; the cheapest is 600 EUR" {
		t.Errorf("budget note = %q, want the 600 EUR pair named", over.BudgetNote)
	}

	within := roundTripOfPairs(t, 700)
	if len(within.Flights) != 1 || within.Flights[0].Price != 600 {
		t.Errorf("flights = %+v, want the one 600 EUR pair under a 700 limit", within.Flights)
	}
}
