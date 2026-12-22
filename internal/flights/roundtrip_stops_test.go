package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488 RT.5: a round-trip row's Stops counts both directions, as
// Skiplagged's rows and composed pairs already do, so the stops rule reads
// every provider's rows the same way.

func rtLeg(from, to, dep, arr, dir string) models.FlightLeg {
	return models.FlightLeg{DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to},
		DepartureTime: dep, ArrivalTime: arr, Direction: dir}
}

// Kiwi: a nonstop outbound and a one-stop return is one stop, and the fare
// survives the plausibility rules.
func TestKiwiRoundTripStopsCountBothDirections(t *testing.T) {
	seg := func(from, to, dep, arr string) kiwiSegment {
		return kiwiSegment{From: from, To: to, DepartureTime: dep, ArrivalTime: arr, Carrier: "VY", FlightNumber: "1"}
	}
	itin := kiwiItinerary{Price: 150,
		Outbound: &kiwiLeg{From: "AMS", To: "BCN", Segments: []kiwiSegment{seg("AMS", "BCN", "2027-02-20T07:00", "2027-02-20T09:20")}},
		Inbound: &kiwiLeg{From: "BCN", To: "AMS", Stops: 1, Segments: []kiwiSegment{
			seg("BCN", "MAD", "2027-02-27T10:00", "2027-02-27T11:20"),
			seg("MAD", "AMS", "2027-02-27T13:00", "2027-02-27T15:40"),
		}},
	}
	f := mapKiwiItinerary(itin, "EUR")
	if f.Stops != 1 {
		t.Fatalf("Stops = %d, want 1 (0 out + 1 back)", f.Stops)
	}
	if r := implausibleReason(f, "AMS", "BCN", "2027-02-27"); r != "" {
		t.Fatalf("a valid Kiwi round trip was judged implausible: %s", r)
	}
}

// A row that says nonstop while its return has a connection still goes.
func TestStopsRuleStillDropsAContradiction(t *testing.T) {
	f := models.FlightResult{Price: 150, Currency: "EUR", Stops: 0, Legs: []models.FlightLeg{
		rtLeg("AMS", "BCN", "2027-02-20T07:00", "2027-02-20T09:20", "outbound"),
		rtLeg("BCN", "MAD", "2027-02-27T10:00", "2027-02-27T11:20", "inbound"),
		rtLeg("MAD", "AMS", "2027-02-27T13:00", "2027-02-27T15:40", "inbound"),
	}}
	if r := implausibleReason(f, "AMS", "BCN", "2027-02-27"); r != reasonStopsContradictLegs {
		t.Fatalf("reason %q, want %s", r, reasonStopsContradictLegs)
	}
}

// Google, same-day round trip: the leg that leaves the destination after
// arriving there starts the return, so a nonstop day trip each way is
// nonstop and carries its inbound half.
func TestGoogleSameDayRoundTripCountsEachDirection(t *testing.T) {
	in := []models.FlightResult{{Price: 120, Currency: "EUR", Stops: 1, Legs: []models.FlightLeg{
		rtLeg("AMS", "BCN", "2027-02-20T07:00", "2027-02-20T09:20", ""),
		rtLeg("BCN", "AMS", "2027-02-20T19:00", "2027-02-20T21:20", ""),
	}}}
	out := tagGoogleNativeRoundTrip(in, "AMS", "BCN", "2027-02-20", "2027-02-20", "EUR")
	if len(out) != 1 || out[0].Stops != 0 || out[0].FareType != models.FareRoundTrip || out[0].Legs[1].Direction != "inbound" {
		t.Fatalf("got %+v, want a nonstop round-trip fare with an inbound leg", out)
	}
}

// Google: a native fare that carries both directions, each nonstop, is
// nonstop; the turnaround is not a stop.
func TestGoogleRoundTripStopsSkipTheTurnaround(t *testing.T) {
	in := []models.FlightResult{{Price: 140, Currency: "EUR", Stops: 1, Legs: []models.FlightLeg{
		rtLeg("AMS", "BCN", "2027-02-20T07:00", "2027-02-20T09:20", ""),
		rtLeg("BCN", "AMS", "2027-02-27T10:00", "2027-02-27T12:20", ""),
	}}}
	out := tagGoogleNativeRoundTrip(in, "AMS", "BCN", "2027-02-20", "2027-02-27", "EUR")
	if len(out) != 1 || out[0].Stops != 0 {
		t.Fatalf("got %+v, want one fare with 0 stops", out)
	}
}

// The stops filter, run through the whole round-trip search: a Kiwi fare
// (built by Kiwi's own mapper) that is nonstop out and one stop back is not
// a nonstop round trip and is left out, with its cause named. Before RT.5 the
// filter never reached native fares at all.
func TestNonstopFilterDropsAOneStopReturn(t *testing.T) {
	seg := func(from, to, dep, arr string) kiwiSegment {
		return kiwiSegment{From: from, To: to, DepartureTime: dep, ArrivalTime: arr, Carrier: "VY", FlightNumber: "2"}
	}
	fare := mapKiwiItinerary(kiwiItinerary{Price: 60,
		Outbound: &kiwiLeg{From: "AMS", To: "BCN", Segments: []kiwiSegment{seg("AMS", "BCN", "2027-04-08T07:00", "2027-04-08T09:20")}},
		Inbound: &kiwiLeg{From: "BCN", To: "AMS", Stops: 1, Segments: []kiwiSegment{
			seg("BCN", "MAD", "2027-04-15T10:00", "2027-04-15T11:20"),
			seg("MAD", "AMS", "2027-04-15T13:00", "2027-04-15T15:40"),
		}},
	}, "EUR")
	orig := searchSkiplaggedNativeRT
	searchSkiplaggedNativeRT = func(_ context.Context, _ *batchexec.Client, from, to, out, back string, _ SearchOptions, cur string) ([]models.FlightResult, []models.ProviderStatus) {
		return []models.FlightResult{fare}, nil
	}
	t.Cleanup(func() { searchSkiplaggedNativeRT = orig })
	page, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn_rt.html")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { _, _ = rw.Write(page) }))
	t.Cleanup(srv.Close)
	opts := SearchOptions{ReturnDate: "2027-04-15", MaxStops: models.NonStop, afklmNewProvider: noAFKLM}
	res, err := SearchFlightsWithClient(WithGoogleGrant(t.Context()), batchexec.NewTestClient(srv.URL), "AMS", "BCN", "2027-04-08", opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range res.Flights {
		if f.Provider == "kiwi" {
			t.Fatalf("a fare with a one-stop return passed the nonstop filter: %+v", f)
		}
	}
	if hint := composerHint(res); !strings.Contains(hint, "kiwi 1 of 1 (over the stops filter 1)") {
		t.Fatalf("composer hint %q does not name the filtered fare", hint)
	}
}

// One stop: at most one stop each way, as Google's page filter means it.
func TestOneStopFilterIsPerDirection(t *testing.T) {
	fare := func(outLegs, backLegs int) models.FlightResult {
		f := models.FlightResult{Provider: "kiwi", Stops: outLegs - 1 + backLegs - 1}
		for i := 0; i < outLegs; i++ {
			f.Legs = append(f.Legs, models.FlightLeg{Direction: "outbound"})
		}
		for i := 0; i < backLegs; i++ {
			f.Legs = append(f.Legs, models.FlightLeg{Direction: "inbound"})
		}
		return f
	}
	causes := rowCauses{}
	kept := filterNativeStops([]models.FlightResult{fare(2, 2), fare(3, 1)}, models.OneStop, causes)
	if len(kept) != 1 || kept[0].Stops != 2 || len(kept[0].Legs) != 4 {
		t.Fatalf("kept %+v, want only the one-stop-each-way fare", kept)
	}
}

// A fare whose direction split is unknown (untagged legs) is never passed
// silently: it stays only when all its stops would fit in one direction.
func TestStopsFilterUnknownSplit(t *testing.T) {
	untagged := func(legs int) models.FlightResult {
		f := models.FlightResult{Provider: "afklm", Stops: legs - 1, SourceRows: []string{"afklm#native#" + strings.Repeat("x", legs)}}
		f.Legs = make([]models.FlightLeg, legs)
		return f
	}
	causes := rowCauses{}
	kept := filterNativeStops([]models.FlightResult{untagged(2), untagged(3)}, models.OneStop, causes)
	if len(kept) != 1 || len(kept[0].Legs) != 2 {
		t.Fatalf("kept %+v, want only the fare whose stops fit one direction", kept)
	}
	if got := causes["afklm#native#xxx"]; got != causeStopsUnknownSplit {
		t.Fatalf("cause %q, want %q", got, causeStopsUnknownSplit)
	}
	// A two-leg loop with no direction tags is out and back, nonstop: the
	// turnaround is not a stop.
	loop := models.FlightResult{Provider: "skiplagged", Legs: []models.FlightLeg{
		{DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "BCN"}},
		{DepartureAirport: models.AirportInfo{Code: "BCN"}, ArrivalAirport: models.AirportInfo{Code: "AMS"}},
	}}
	if kept := filterNativeStops([]models.FlightResult{loop}, models.NonStop, rowCauses{}); len(kept) != 1 {
		t.Fatal("a nonstop out-and-back fare with untagged legs was removed by the nonstop filter")
	}
}
