package flights

// Cases derived from the flight chronology fixtures of Traviorel
// (https://github.com/lesecuritae/Traviorel, tests/test_flight_chronology.py),
// MIT License, Copyright (c) 2026 Traviorel contributors.

import (
	"reflect"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func plausLeg(dir, from, to, dep, arr string, minutes int) models.FlightLeg {
	return models.FlightLeg{
		Direction:        dir,
		DepartureAirport: models.AirportInfo{Code: from},
		ArrivalAirport:   models.AirportInfo{Code: to},
		DepartureTime:    dep,
		ArrivalTime:      arr,
		Duration:         minutes,
	}
}

func plausFlight(stops int, warnings []string, legs ...models.FlightLeg) models.FlightResult {
	return models.FlightResult{Price: 100, Currency: "EUR", Stops: stops, Warnings: warnings, Legs: legs}
}

func TestDropImplausible(t *testing.T) {
	validOut := plausLeg("outbound", "AAA", "BBB", "2030-09-15T13:45", "2030-09-15T16:05", 140)
	validBack := plausLeg("inbound", "BBB", "AAA", "2030-09-22T18:00", "2030-09-22T20:20", 140)

	cases := []struct {
		name       string
		flight     models.FlightResult
		returnDate string
		want       string // "" = kept
	}{
		{"valid round trip", plausFlight(0, nil, validOut, validBack), "2030-09-22", ""},
		{"return departs before outbound arrives",
			plausFlight(0, nil,
				plausLeg("outbound", "AAA", "BBB", "2030-09-15T13:45", "2030-09-16T01:05", 440),
				plausLeg("inbound", "BBB", "AAA", "2030-09-15T22:45", "2030-09-16T00:15", 90)),
			"2030-09-15", reasonReturnBeforeArrival},
		{"return date is not the requested one",
			plausFlight(0, nil, validOut, validBack), "2030-09-23", reasonReturnDateMismatch},
		{"nonstop return that takes a day",
			plausFlight(0, nil,
				plausLeg("outbound", "AAA", "BBB", "2030-11-17T17:35+01:00", "2030-11-17T18:50+01:00", 0),
				plausLeg("inbound", "BBB", "AAA", "2030-11-22T07:45+01:00", "2030-11-23T12:40+01:00", 0)),
			"2030-11-22", reasonNonstopTooLong},
		{"stops 0 beside a multi-stop warning",
			plausFlight(0, []string{"standard", "multi-stop"}, validOut, validBack), "2030-09-22", reasonStopsContradictWarning},
		{"stops 2 beside a multi-stop warning is consistent",
			plausFlight(2, []string{"multi-stop"}, validOut, validBack), "2030-09-22", ""},
		{"multi_stop spelling is a multi-stop warning",
			plausFlight(0, []string{"multi_stop"}, validOut, validBack), "2030-09-22", reasonStopsContradictWarning},
		{"a negated multi-stop text is not a multi-stop warning",
			plausFlight(0, []string{"not multi-stop"}, validOut, validBack), "2030-09-22", ""},
		{"stated duration disagrees with offset clocks",
			plausFlight(0, nil, plausLeg("", "AAA", "BBB", "2030-09-15T10:00+01:00", "2030-09-15T12:00+01:00", 600)), "", reasonLegTimes},
		{"offset clocks show a day against a two hour stated duration",
			plausFlight(0, nil, plausLeg("", "AAA", "BBB", "2030-09-15T10:00+01:00", "2030-09-16T10:00+01:00", 120)), "", reasonLegTimes},
		{"one nonstop segment over 20 hours in an untagged round trip",
			plausFlight(0, nil,
				plausLeg("", "AAA", "BBB", "2030-09-15T08:00", "2030-09-16T06:00", 1320),
				plausLeg("", "BBB", "AAA", "2030-09-22T18:00", "2030-09-22T20:20", 140)), "2030-09-22", reasonNonstopTooLong},
		{"return within a daylight-saving hour is not judged",
			plausFlight(0, nil,
				plausLeg("outbound", "AAA", "BBB", "2030-10-26T22:00", "2030-10-27T02:30", 150),
				plausLeg("inbound", "BBB", "AAA", "2030-10-27T01:50", "2030-10-27T04:00", 130)), "2030-10-27", ""},
		{"offset instants beat printed clocks for a return",
			plausFlight(0, nil,
				plausLeg("outbound", "AAA", "BBB", "2030-09-15T18:00+01:00", "2030-09-15T23:30+03:00", 0),
				plausLeg("inbound", "BBB", "AAA", "2030-09-15T21:30+01:00", "2030-09-16T00:30+01:00", 0)), "2030-09-15", ""},
		{"a return that mixes offset and printed times is not judged",
			plausFlight(0, nil,
				plausLeg("outbound", "AAA", "BBB", "2030-09-15T10:00", "2030-09-15T20:00+01:00", 0),
				plausLeg("inbound", "BBB", "AAA", "2030-09-15T12:00", "2030-09-15T14:00", 120)), "2030-09-15", ""},
		{"a native outbound-only fare flying the wrong way",
			plausFlight(0, nil, plausLeg("outbound", "BBB", "AAA", "2030-09-15T13:45", "2030-09-15T16:05", 140)), "2030-09-22", reasonWrongDirection},
		{"a lone untagged leg of a round trip flying the wrong way",
			plausFlight(0, nil, plausLeg("", "BBB", "AAA", "2030-09-15T13:45", "2030-09-15T16:05", 140)), "2030-09-22", reasonWrongDirection},
		{"a native outbound-only fare with two segments and stops 0",
			plausFlight(0, nil,
				plausLeg("outbound", "AAA", "CCC", "2030-09-15T08:00", "2030-09-15T10:00", 120),
				plausLeg("outbound", "CCC", "BBB", "2030-09-15T11:00", "2030-09-15T13:00", 120)), "2030-09-22", reasonStopsContradictLegs},
		{"nonstop over 20 hours known only from the itinerary duration",
			withDuration(plausFlight(0, nil, plausLeg("", "AAA", "BBB", "", "", 0)), 1500), "", reasonNonstopTooLong},
		{"a round trip of two ordinary nonstops is not an over-long nonstop",
			withDuration(plausFlight(0, nil, plausLeg("", "AAA", "BBB", "", "", 0)), 1500), "2030-09-22", ""},
		{"return before arrival by instants, whatever the airport codes",
			plausFlight(0, nil,
				plausLeg("outbound", "AAA", "BBB", "2030-09-15T17:00+01:00", "2030-09-15T20:00+01:00", 0),
				plausLeg("inbound", "CCC", "AAA", "2030-09-15T18:00+01:00", "2030-09-15T20:00+01:00", 0)), "2030-09-15", reasonReturnBeforeArrival},
		{"outbound flies the wrong way",
			plausFlight(0, nil, plausLeg("outbound", "BBB", "AAA", "2030-09-15T13:45", "2030-09-15T16:05", 140)), "", reasonWrongDirection},
		{"arrival before departure with offsets",
			plausFlight(0, nil, plausLeg("", "AAA", "BBB", "2030-09-15T10:00+01:00", "2030-09-15T09:00+01:00", 0)), "", reasonLegTimes},
		{"duration disagrees with the clock by days",
			plausFlight(0, nil, plausLeg("", "AAA", "BBB", "2030-09-15T13:45", "2030-09-17T16:05", 140)), "", reasonLegTimes},
		{"westbound long haul with a time zone shift is fine",
			plausFlight(0, nil, plausLeg("", "AAA", "BBB", "2030-09-15T13:45", "2030-09-15T16:05", 500)), "", ""},
		{"two segments but stops 0 on a one way",
			plausFlight(0, nil,
				plausLeg("", "AAA", "CCC", "2030-09-15T08:00", "2030-09-15T10:00", 120),
				plausLeg("", "CCC", "BBB", "2030-09-15T11:00", "2030-09-15T13:00", 120)), "", reasonStopsContradictLegs},
		{"two segments and one stop on a one way is consistent",
			plausFlight(1, nil,
				plausLeg("", "AAA", "CCC", "2030-09-15T08:00", "2030-09-15T10:00", 120),
				plausLeg("", "CCC", "BBB", "2030-09-15T11:00", "2030-09-15T13:00", 120)), "", ""},
		{"untagged round trip is not judged by leg count",
			plausFlight(0, nil,
				plausLeg("", "AAA", "BBB", "2030-09-15T13:45", "2030-09-15T16:05", 140),
				plausLeg("", "BBB", "AAA", "2030-09-22T18:00", "2030-09-22T20:20", 140)), "2030-09-22", ""},
		{"a connection whose second flight leaves before the first lands",
			plausFlight(1, nil,
				plausLeg("", "AAA", "CCC", "2030-09-15T08:00", "2030-09-15T10:00", 120),
				plausLeg("", "CCC", "BBB", "2030-09-15T08:15", "2030-09-15T10:15", 120)), "", reasonLegBeforePrevious},
		{"a connection by instants whose second flight leaves before the first lands",
			plausFlight(1, nil,
				plausLeg("", "AAA", "CCC", "2030-09-15T08:00+01:00", "2030-09-15T10:00+01:00", 0),
				plausLeg("", "CCC", "BBB", "2030-09-15T10:30+02:00", "2030-09-15T12:30+02:00", 0)), "", reasonLegBeforePrevious},
		{"a connection by instants with a real layover is fine",
			plausFlight(1, nil,
				plausLeg("", "AAA", "CCC", "2030-09-15T08:00+01:00", "2030-09-15T10:00+01:00", 0),
				plausLeg("", "CCC", "BBB", "2030-09-15T11:30+02:00", "2030-09-15T13:30+02:00", 0)), "", ""},
		{"a connection inside the daylight-saving margin is not judged",
			plausFlight(1, nil,
				plausLeg("", "AAA", "CCC", "2030-09-15T08:00", "2030-09-15T10:00", 120),
				plausLeg("", "CCC", "BBB", "2030-09-15T09:40", "2030-09-15T11:40", 120)), "", ""},
		{"a connection across different airport codes is not judged by printed clocks",
			plausFlight(1, nil,
				plausLeg("", "AAA", "CCC", "2030-09-15T08:00", "2030-09-15T10:00", 120),
				plausLeg("", "DDD", "BBB", "2030-09-15T08:15", "2030-09-15T10:15", 120)), "", ""},
		{"a broken connection on the outbound of a tagged round trip",
			plausFlight(1, nil,
				plausLeg("outbound", "AAA", "CCC", "2030-09-15T08:00", "2030-09-15T10:00", 120),
				plausLeg("outbound", "CCC", "BBB", "2030-09-15T08:15", "2030-09-15T10:15", 120),
				plausLeg("inbound", "BBB", "AAA", "2030-09-22T18:00", "2030-09-22T20:20", 140)), "2030-09-22", reasonLegBeforePrevious},
		{"a broken connection on the return half of a tagged round trip",
			plausFlight(1, nil,
				plausLeg("outbound", "AAA", "BBB", "2030-09-15T13:45", "2030-09-15T16:05", 140),
				plausLeg("inbound", "BBB", "CCC", "2030-09-22T08:00", "2030-09-22T10:00", 120),
				plausLeg("inbound", "CCC", "AAA", "2030-09-22T08:15", "2030-09-22T10:15", 120)), "2030-09-22", reasonLegBeforePrevious},
		{"an untagged round trip is not judged across its halves, even if the printed clocks overlap",
			plausFlight(1, nil,
				plausLeg("", "AAA", "BBB", "2030-09-22T08:00", "2030-09-22T10:00", 120),
				plausLeg("", "BBB", "AAA", "2030-09-22T08:15", "2030-09-22T10:15", 120)), "2030-09-22", ""},
		{"a connection leaving exactly 90 minutes before the previous lands is kept",
			plausFlight(1, nil,
				plausLeg("", "AAA", "CCC", "2030-09-15T08:00", "2030-09-15T10:00", 120),
				plausLeg("", "CCC", "BBB", "2030-09-15T08:30", "2030-09-15T10:30", 120)), "", ""},
		{"a connection leaving 91 minutes before the previous lands is dropped",
			plausFlight(1, nil,
				plausLeg("", "AAA", "CCC", "2030-09-15T08:00", "2030-09-15T10:00", 120),
				plausLeg("", "CCC", "BBB", "2030-09-15T08:29", "2030-09-15T10:29", 120)), "", reasonLegBeforePrevious},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kept, dropped := dropImplausible([]models.FlightResult{tc.flight}, "AAA", "BBB", tc.returnDate)
			if tc.want == "" {
				if len(kept) != 1 || dropped != nil {
					t.Fatalf("want kept, got kept=%d dropped=%v", len(kept), dropped)
				}
				return
			}
			if len(kept) != 0 || !reflect.DeepEqual(dropped, map[string]int{tc.want: 1}) {
				t.Fatalf("want one drop for %q, got kept=%d dropped=%v", tc.want, len(kept), dropped)
			}
		})
	}
}

func withDuration(f models.FlightResult, minutes int) models.FlightResult {
	f.Duration = minutes
	return f
}

// Implausible cheap pairs must not fill the result cap and push valid ones out.
func TestComposePlausibleRoundTrips_ValidFareSurvivesTheCap(t *testing.T) {
	flight := func(price float64, from, to, dep, arr string) models.FlightResult {
		return models.FlightResult{Price: price, Currency: "EUR", Legs: []models.FlightLeg{plausLeg("", from, to, dep, arr, 140)}}
	}
	outbound := []models.FlightResult{
		flight(50, "AAA", "BBB", "2030-09-15T13:45", "2030-09-15T16:05"),
		flight(60, "AAA", "BBB", "2030-09-15T09:00", "2030-09-15T11:20"),
	}
	var inbound []models.FlightResult
	for p := 10.0; p <= 70; p += 10 { // seven cheaper returns on the wrong date
		inbound = append(inbound, flight(p, "BBB", "AAA", "2030-09-23T18:00", "2030-09-23T20:20"))
	}
	inbound = append(inbound, flight(200, "BBB", "AAA", "2030-09-22T18:00", "2030-09-22T20:20"))

	composed, truncated, dropped := composePlausibleRoundTrips(outbound, inbound, SearchOptions{ReturnDate: "2030-09-22"}, "AAA", "BBB")
	if truncated || len(composed) != 2 || composed[0].Price != 250 || dropped[reasonReturnDateMismatch] != 14 {
		t.Fatalf("want the 2 valid pairs kept and 14 date mismatches dropped, got n=%d truncated=%v dropped=%v", len(composed), truncated, dropped)
	}
}

func TestNoteDroppedPairs(t *testing.T) {
	none := models.ProviderStatus{Status: models.StatusCheckedNoHit, Error: "no priced pairing"}
	if got := noteDroppedPairs(none, 0, 3); got.Error == none.Error {
		t.Errorf("all fares dropped must not read as no priced pairing: %q", got.Error)
	}
	if got := noteDroppedPairs(none, 0, 0); got.Error != none.Error {
		t.Errorf("nothing dropped keeps the status: %q", got.Error)
	}
	ok := models.ProviderStatus{Status: models.StatusOK}
	if got := noteDroppedPairs(ok, 2, 3); got != ok {
		t.Errorf("some fares kept keeps the status: %+v", got)
	}
}

func TestSumDrops(t *testing.T) {
	if got := sumDrops(nil, nil); got != nil {
		t.Fatalf("no counts must stay nil, got %v", got)
	}
	got := sumDrops(map[string]int{"a": 1}, nil, map[string]int{"a": 2, "b": 1})
	if !reflect.DeepEqual(got, map[string]int{"a": 3, "b": 1}) {
		t.Fatalf("got %v", got)
	}
	if droppedOf(nil) != nil {
		t.Fatal("nil result has no drops")
	}
}

func TestCloneFlightSearchResult_CopiesImplausibleDropped(t *testing.T) {
	shared := &models.FlightSearchResult{ImplausibleDropped: map[string]int{reasonWrongDirection: 1}}
	cp := cloneFlightSearchResult(shared)
	cp.ImplausibleDropped[reasonWrongDirection] = 9
	if shared.ImplausibleDropped[reasonWrongDirection] != 1 {
		t.Fatal("clone shares the drop counts with the cached result")
	}
}

func TestDropImplausible_CountsEachReasonAndKeepsTheRest(t *testing.T) {
	good := plausFlight(0, nil, plausLeg("", "AAA", "BBB", "2030-09-15T13:45", "2030-09-15T16:05", 140))
	wrong := plausFlight(0, nil, plausLeg("outbound", "BBB", "AAA", "2030-09-15T13:45", "2030-09-15T16:05", 140))
	kept, dropped := dropImplausible([]models.FlightResult{wrong, good, wrong}, "AAA", "BBB", "")
	if len(kept) != 1 || dropped[reasonWrongDirection] != 2 {
		t.Fatalf("want 1 kept and 2 wrong-direction drops, got kept=%d dropped=%v", len(kept), dropped)
	}
}
