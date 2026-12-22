package flights

import (
	"testing"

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
