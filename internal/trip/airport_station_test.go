package trip

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/ground"
	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestAirportTransferStartsAtTheStation(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	airport, _ := models.LookupAirport("FCO")
	station := ground.AirportStop{Station: "FIUMICINO AEROPORTO", Lat: 41.7934, Lon: 12.2519, Zone: rome}
	train := func(at string) models.GroundRoute {
		return models.GroundRoute{Provider: "transitous", Type: "train", Duration: 32, Departure: models.GroundStop{Time: at}}
	}
	for _, tc := range []struct {
		name     string
		stop     ground.AirportStop
		stopErr  error
		after    string
		trains   []models.GroundRoute
		wantLat  float64
		wantFrom string
		wantN    int // trains and the taxi
		wantNote bool
	}{
		{"station", station, nil, "", []models.GroundRoute{train("2027-01-20T09:08:00+01:00")}, 41.7934, "2027-01-20", 2, false},
		{"after arrival, also past midnight", station, nil, "23:30",
			[]models.GroundRoute{train("2027-01-20T23:23:00+01:00"), train("2027-01-20T23:38:00+01:00"), train("2027-01-21T00:08:00+01:00")},
			41.7934, "2027-01-20T23:30:00+01:00", 3, false},
		{"only the zone is known", ground.AirportStop{Zone: rome}, nil, "14:30", nil, airport.Latitude, "2027-01-20T14:30:00+01:00", 1, true},
		{"lookup failed", ground.AirportStop{}, errors.New("down"), "", nil, airport.Latitude, "2027-01-20", 1, true},
		{"lookup failed after arrival", ground.AirportStop{}, errors.New("down"), "14:30", nil, airport.Latitude, "2027-01-20T14:30:00+01:00", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lat float64
			var from string
			deps := airportTransferDeps{
				geocode: func(context.Context, string) (destinations.GeoResult, error) {
					return destinations.GeoResult{Lat: 41.9, Lon: 12.5, Locality: "Rome"}, nil
				},
				airportStation: func(context.Context, models.Airport) (ground.AirportStop, error) { return tc.stop, tc.stopErr },
				searchTransitous: func(_ context.Context, fromLat, _, _, _ float64, date string) ([]models.GroundRoute, error) {
					lat, from = fromLat, date
					return tc.trains, nil
				},
				estimateTaxi: func(context.Context, ground.TaxiEstimateInput) (models.GroundRoute, error) {
					return models.GroundRoute{Provider: "taxi", Type: "taxi", Price: 58, Currency: "EUR"}, nil
				},
			}
			res, err := searchAirportTransfers(context.Background(), AirportTransferInput{
				AirportCode: "FCO", Destination: "Rome", Date: "2027-01-20", ArrivalTime: tc.after,
				Providers: []string{"transitous", "taxi"},
			}, deps)
			if err != nil {
				t.Fatal(err)
			}
			if lat != tc.wantLat || from != tc.wantFrom {
				t.Errorf("searched from latitude %v at %s, want %v at %s", lat, from, tc.wantLat, tc.wantFrom)
			}
			if res.Count != tc.wantN {
				t.Errorf("%d routes, want %d", res.Count, tc.wantN)
			}
			if got := strings.Contains(res.Note, "no train or bus timetable"); got != tc.wantNote {
				t.Errorf("note %q, want one: %v", res.Note, tc.wantNote)
			}
		})
	}
}
