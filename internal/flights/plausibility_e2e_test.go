package flights

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights/afklm"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// plausNative is a native round-trip fare AMS-PRG, returning on returnDep.
func plausNative(price float64, returnDep string) models.FlightResult {
	return models.FlightResult{
		Price: price, Currency: "EUR", Provider: "afklm", FareType: models.FareRoundTrip,
		Legs: []models.FlightLeg{
			{DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "PRG"}, DepartureTime: "2026-05-15T06:40", Direction: "outbound"},
			{DepartureAirport: models.AirportInfo{Code: "PRG"}, ArrivalAirport: models.AirportInfo{Code: "AMS"}, DepartureTime: returnDep, Direction: "inbound"},
		},
	}
}

func plausRTOpts(natives ...models.FlightResult) SearchOptions {
	return SearchOptions{
		ReturnDate:       "2026-05-22",
		afklmTestFlights: natives,
		afklmNewProvider: func() (*afklm.AFKLMProvider, error) { return nil, nil },
	}
}

// End to end through the round-trip path: a native fare that returns on the
// wrong date is dropped and counted, the valid one stays.
func TestSearchRoundTrip_DropsAndCountsImplausibleNativeFares(t *testing.T) {
	ts := makeTestFlightServer(t, 200, makeTestFlightBody(t))
	defer ts.Close()
	bx := batchexec.NewTestClient(ts.URL)

	good := plausNative(453.98, "2026-05-22T20:55")
	bad := plausNative(99.99, "2026-05-23T20:55") // cheapest, but returns a day late
	res, err := SearchFlightsWithClient(context.Background(), bx, "AMS", "PRG", "2026-05-15", plausRTOpts(bad, good))
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	var sawGood bool
	for _, f := range res.Flights {
		if f.Price == bad.Price {
			t.Fatalf("the late-return fare must be dropped, got %+v", f)
		}
		sawGood = sawGood || f.Price == good.Price
	}
	if !sawGood {
		t.Error("the valid native fare must survive")
	}
	if res.ImplausibleDropped[reasonReturnDateMismatch] < 1 {
		t.Errorf("the drop must be counted, got %v", res.ImplausibleDropped)
	}
	if res.Count != len(res.Flights) {
		t.Errorf("count %d must match flights %d", res.Count, len(res.Flights))
	}
}

// When every candidate is dropped and the leg searches failed, the error
// return still carries the drop counts.
func TestSearchRoundTrip_ErrorReturnCarriesDropCounts(t *testing.T) {
	ts := makeTestFlightServer(t, 400, nil)
	defer ts.Close()
	bx := batchexec.NewTestClient(ts.URL)

	res, err := SearchFlightsWithClient(context.Background(), bx, "AMS", "PRG", "2026-05-15", plausRTOpts(plausNative(99.99, "2026-05-23T20:55")))
	if err == nil {
		t.Fatalf("every leg search failed and the only fare was dropped: want an error, got %+v", res)
	}
	if res == nil || res.ImplausibleDropped[reasonReturnDateMismatch] != 1 {
		t.Fatalf("the error result must carry the drop count, got %+v", res)
	}
}
