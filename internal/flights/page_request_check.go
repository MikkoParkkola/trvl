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
// The captured pages hold their segments at [1][1][13], each one
// [origins, destinations, nil, stops, nil, nil, date, ...] with places as
// [[[code, kind]]]; a round trip carries a second, reversed segment. Each
// readable field is compared on its own, so one field trvl cannot read never
// hides a mismatch in another. A round trip must echo its return date: a
// native round-trip fare whose return cannot be verified fails (the composed
// legs still answer). An echo trvl cannot read at all is not used for a
// one-way search; the row check still runs.
func queryEchoMatches(query any, origin, destination, date, returnDate string) error {
	segs := echoSegments(query)
	if returnDate != "" && len(segs) < 2 {
		return fmt.Errorf("google flights did not confirm the return on %s for this round trip (page not for this search)", returnDate)
	}
	if returnDate == "" && len(segs) > 1 {
		return fmt.Errorf("google flights answered a round trip for a one-way search (page not for this search)")
	}
	want := [][3]string{{origin, destination, date}}
	if returnDate != "" {
		want = append(want, [3]string{destination, origin, returnDate})
	}
	for i, w := range want {
		if i >= len(segs) {
			break
		}
		got := [3]string{echoPlace(segs[i][0]), echoPlace(segs[i][1]), echoString(segs[i][6])}
		if (got[0] != "" && !answersPlace(w[0], got[0])) || (got[1] != "" && !answersPlace(w[1], got[1])) || (got[2] != "" && got[2] != w[2]) {
			return fmt.Errorf("google flights answered %s to %s on %s, but %s to %s on %s was asked (page not for this search)",
				got[0], got[1], got[2], w[0], w[1], w[2])
		}
		if i == 1 && got[2] == "" {
			return fmt.Errorf("google flights did not confirm the return on %s for this round trip (page not for this search)", returnDate)
		}
	}
	return nil
}

// echoSegments returns the echoed search segments, each with at least 7
// entries; nil when the echo is absent or has another shape.
func echoSegments(query any) [][]any {
	q, ok := query.([]any)
	if !ok || len(q) < 2 {
		return nil
	}
	inner, ok := q[1].([]any)
	if !ok || len(inner) < 2 {
		return nil
	}
	params, ok := inner[1].([]any)
	if !ok || len(params) < 14 {
		return nil
	}
	list, ok := params[13].([]any)
	if !ok {
		return nil
	}
	var segs [][]any
	for _, s := range list {
		seg, ok := s.([]any)
		if !ok || len(seg) <= 6 {
			return nil
		}
		segs = append(segs, seg)
	}
	return segs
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
// requested date from the requested origin, and its outbound journey ends at
// the requested destination. On a round trip the outbound legs are the ones
// before the return (directionTaggedLegs, roundtrip_native.go), so a
// connection through the destination city never counts as arriving there.
// Departure is the leg's own local date, so an overnight flight still
// departs on the day asked; arrival dates are not compared.
func rowsMatchRequest(rows []models.FlightResult, origin, destination, date, returnDate string) error {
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
		if last, ok := outboundArrival(f.Legs, destination, date, returnDate); !ok || !answersPlace(destination, last) {
			return fmt.Errorf("google flights returned a flight to %s for a search to %s (page not for this search)", last, destination)
		}
	}
	return nil
}

// outboundArrival is where the outbound journey ends: the last leg's arrival
// one way, the last outbound leg's on a round trip.
func outboundArrival(legs []models.FlightLeg, destination, date, returnDate string) (string, bool) {
	if returnDate == "" {
		return legs[len(legs)-1].ArrivalAirport.Code, true
	}
	tagged, _ := directionTaggedLegs(legs, destination, date, returnDate)
	last := ""
	for _, l := range tagged {
		if l.Direction == "outbound" {
			last = l.ArrivalAirport.Code
		}
	}
	return last, last != ""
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
