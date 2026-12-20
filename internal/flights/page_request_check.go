package flights

import (
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A results page must answer the search that was asked (MIK-11488). Google
// could serve a canonicalised or default page; showing its fares as the
// answer would put another day's or route's prices in front of the user. A
// mismatch fails the search and names what differed.

// queryEchoMatches compares the ds:0 echo of a results page with the request.
// The captured page holds its segments at [1][1][13], each one
// [origins, destinations, nil, stops, nil, nil, date, ...] with places as
// [[[code, kind]]]. An echo trvl cannot read is not used (the row check still
// runs); one it can read must name the requested origin, destination and date.
func queryEchoMatches(query any, origin, destination, date string) error {
	seg, ok := echoSegment(query)
	if !ok {
		return nil
	}
	from, to, day := echoPlace(seg[0]), echoPlace(seg[1]), echoString(seg[6])
	if from == "" || to == "" || day == "" {
		return nil
	}
	if !answersPlace(origin, from) || !answersPlace(destination, to) || day != date {
		return fmt.Errorf("google flights answered %s to %s on %s, but %s to %s on %s was asked (page not for this search)",
			from, to, day, origin, destination, date)
	}
	return nil
}

func echoSegment(query any) ([]any, bool) {
	q, ok := query.([]any)
	if !ok || len(q) < 2 {
		return nil, false
	}
	inner, ok := q[1].([]any)
	if !ok || len(inner) < 2 {
		return nil, false
	}
	params, ok := inner[1].([]any)
	if !ok || len(params) < 14 {
		return nil, false
	}
	segs, ok := params[13].([]any)
	if !ok || len(segs) == 0 {
		return nil, false
	}
	seg, ok := segs[0].([]any)
	return seg, ok && len(seg) > 6
}

// echoPlace reads [[[code, kind]]] and returns code.
func echoPlace(v any) string {
	for range 3 {
		list, ok := v.([]any)
		if !ok || len(list) == 0 {
			return ""
		}
		v = list[0]
	}
	return echoString(v)
}

func echoString(v any) string {
	s, _ := v.(string)
	return s
}

// rowsMatchRequest checks every parsed row: its first leg departs on the
// requested date from the requested origin, and it arrives at the requested
// destination (the last leg one way; any leg on a round trip, whose rows may
// carry the inbound legs too). Departure is the leg's own local date, so an
// overnight flight still departs on the day asked; arrival dates are not
// compared.
func rowsMatchRequest(rows []models.FlightResult, origin, destination, date string, roundTrip bool) error {
	for _, f := range rows {
		if len(f.Legs) == 0 {
			continue
		}
		first := f.Legs[0]
		if day, ok := legDepartDate(first); !ok || day != date {
			return fmt.Errorf("google flights returned a flight departing %s for a search on %s (page not for this search)", first.DepartureTime, date)
		}
		if from := first.DepartureAirport.Code; !answersPlace(origin, from) {
			return fmt.Errorf("google flights returned a flight from %s for a search from %s (page not for this search)", from, origin)
		}
		if !arrivesAt(f.Legs, destination, roundTrip) {
			last := f.Legs[len(f.Legs)-1].ArrivalAirport.Code
			return fmt.Errorf("google flights returned a flight to %s for a search to %s (page not for this search)", last, destination)
		}
	}
	return nil
}

func arrivesAt(legs []models.FlightLeg, destination string, roundTrip bool) bool {
	if !roundTrip {
		return answersPlace(destination, legs[len(legs)-1].ArrivalAirport.Code)
	}
	for _, l := range legs {
		if answersPlace(destination, l.ArrivalAirport.Code) {
			return true
		}
	}
	return false
}

// answersPlace reports whether got answers a request for asked: the same
// code, or an airport of the same city (samePlace, roundtrip_native.go). A
// requested code trvl's airport table does not know, such as a metro code
// like LON, is not compared: trvl cannot tell which airports it covers, so
// any answer passes there (stated limit).
func answersPlace(asked, got string) bool {
	asked, got = strings.ToUpper(asked), strings.ToUpper(got)
	if models.LookupAirportName(asked) == asked {
		return true // unknown to the table: not compared
	}
	return samePlace(asked, got)
}
