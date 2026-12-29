package flights

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// A one-way search asks the other sources while Google is still answering, and
// keeps Google's fares and theirs. Here Google answers only once Kiwi was asked.
func TestOneWay_AsksKiwiWhileGoogleAnswers(t *testing.T) {
	kiwiAsked := make(chan struct{})
	var once sync.Once
	serveKiwiWeeks(t, func(_ context.Context, day time.Time, _, _ int) (string, int) {
		once.Do(func() { close(kiwiAsked) })
		return kiwiReply(kiwiFare(day, "06:00:00", 100)), http.StatusOK
	})
	saved := askGooglePage
	t.Cleanup(func() { askGooglePage = saved })
	askGooglePage = func(context.Context, *batchexec.Client, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		select {
		case <-kiwiAsked:
		case <-time.After(5 * time.Second):
			t.Error("Kiwi was not asked before Google had answered")
		}
		leg := models.FlightLeg{
			DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "LIS"},
			DepartureTime: "2027-02-11T14:00", ArrivalTime: "2027-02-11T17:00", AirlineCode: "KL", FlightNumber: "KL1",
		}
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{{Price: 120, Currency: "EUR", Duration: 180, Legs: []models.FlightLeg{leg}}}}, nil
	}
	res, err := searchFlightsCore(WithGoogleGrant(t.Context()), DefaultClient(), "AMS", "LIS", "2027-02-11", SearchOptions{Adults: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Flights) != 2 {
		t.Errorf("%d flights, want Google's and Kiwi's: %+v", len(res.Flights), res.Flights)
	}
}
