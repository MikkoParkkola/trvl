package flights

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11544 PR 1: a round-trip date row says what kind of fare its price is,
// so a reader can tell a native round-trip fare from two separate tickets. A
// native fare that came back with the outbound only (its price is the starting
// round-trip total, the return is chosen at booking) is a round-trip fare and
// keeps its booking warning. A one-way row carries neither.
func TestDateRowsCarryTheFareType(t *testing.T) {
	const startingTotal = googleNativeRoundTripWarning
	cases := []struct {
		name        string
		roundTrip   bool
		flights     []models.FlightResult
		wantType    models.FareType
		wantWarning string
	}{
		{
			name:      "native round trip cheaper than two tickets",
			roundTrip: true,
			flights: []models.FlightResult{
				{Price: 150, Currency: "EUR", FareType: models.FareSplitTickets},
				{Price: 120, Currency: "EUR", FareType: models.FareRoundTrip},
			},
			wantType: models.FareRoundTrip,
		},
		{
			name:      "two tickets cheaper than the native fare",
			roundTrip: true,
			flights: []models.FlightResult{
				{Price: 130, Currency: "EUR", FareType: models.FareRoundTrip},
				{Price: 100, Currency: "EUR", FareType: models.FareSplitTickets},
			},
			wantType: models.FareSplitTickets,
		},
		{
			name:      "native fare with the return chosen at booking",
			roundTrip: true,
			flights: []models.FlightResult{
				{Price: 90, Currency: "EUR", Warnings: []string{startingTotal, "another note"}},
				{Price: 140, Currency: "EUR", FareType: models.FareSplitTickets},
			},
			wantType:    models.FareRoundTrip,
			wantWarning: startingTotal,
		},
		{
			name:      "the booking warning is found by its text, not its place",
			roundTrip: true,
			flights: []models.FlightResult{
				{Price: 85, Currency: "EUR", Warnings: []string{"an unrelated note", kiwiNativeRoundTripWarning}},
			},
			wantType:    models.FareRoundTrip,
			wantWarning: kiwiNativeRoundTripWarning,
		},
		{
			name:      "an untyped fare with no booking warning is not labelled",
			roundTrip: true,
			flights: []models.FlightResult{
				{Price: 80, Currency: "EUR", Warnings: []string{"an unrelated note"}},
			},
		},
		{
			name:    "one way",
			flights: []models.FlightResult{{Price: 60, Currency: "EUR", Warnings: []string{"a one-way note"}}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prev := searchDateFlights
			t.Cleanup(func() { searchDateFlights = prev })
			searchDateFlights = func(context.Context, *batchexec.Client, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
				return &models.FlightSearchResult{Success: true, Count: len(tc.flights), Flights: tc.flights}, nil
			}
			opts := DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-01", RoundTrip: tc.roundTrip, Duration: 5}
			res, err := SearchDates(context.Background(), "HEL", "BCN", opts)
			if err != nil || !res.Success || len(res.Dates) != 1 {
				t.Fatalf("sweep failed: %v %+v", err, res)
			}
			got := res.Dates[0]
			if got.FareType != tc.wantType || got.Warning != tc.wantWarning {
				t.Fatalf("fare_type %q, warning %q; want %q, %q", got.FareType, got.Warning, tc.wantType, tc.wantWarning)
			}
		})
	}
}
