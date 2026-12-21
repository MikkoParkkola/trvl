package flights

import (
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A results page must answer the search that was asked (MIK-11488). Google
// could serve a canonicalised or default page; showing its fares as the
// answer would put another day's or route's prices in front of the user.
//
// The page's ds:0 block echoes the search Google answered, and that echo is
// the gate: it must be readable, hold exactly one segment per requested
// journey (one one-way, two for a round trip), and every field must equal
// what trvl sent. No field is skipped and nothing is matched loosely. If
// Google stops echoing the search, every page fails as a layout change; it
// never shows unverified fares.
//
// Captured shape (AMS-BCN and LON-BCN, 2026-12-20): ds:0 is
// [header, [kind, params, ...], places]. The segments sit at params[13], each
// [origins, destinations, nil, stops, nil, nil, date, ...], a place being
// [[[code, kind]]]: an airport echoes as [code, 0], a city as Google's entity
// id, [entity, 4]. The place table names each entity's city code: an entry is
// [[code-or-entity, kind], name, [cityEntity, cityName, images, text, text, cityCode], ...]
// (the LON-BCN capture: London's record ends with "LON").

// pageEchoMatches checks the echoed search against the request. It runs on
// every results page, an empty one included, so a page for another search is
// never read as "no flights".
func pageEchoMatches(query any, origin, destination, date, returnDate string) error {
	segs, cities, ok := readEcho(query)
	if !ok {
		return fmt.Errorf("google flights results page does not confirm which search it answers (layout changed?)")
	}
	want := [][3]string{{origin, destination, date}}
	if returnDate != "" {
		want = append(want, [3]string{destination, origin, returnDate})
	}
	if len(segs) != len(want) {
		return fmt.Errorf("google flights answered a %d-journey search, but %d was asked (page not for this search)", len(segs), len(want))
	}
	for i, w := range want {
		s := segs[i]
		if !placeIs(s.from, w[0], cities) || !placeIs(s.to, w[1], cities) || s.date != w[2] {
			return fmt.Errorf("google flights answered %s to %s on %s, but %s to %s on %s was asked (page not for this search)",
				s.from.code, s.to.code, s.date, w[0], w[1], w[2])
		}
	}
	return nil
}

// rowsDepartOn checks that every parsed row's first leg departs on the
// requested date: the echo names the route, and a stale or reused page with
// a matching echo still cannot pass rows for another day.
func rowsDepartOn(rows []models.FlightResult, date string) error {
	for _, f := range rows {
		if len(f.Legs) == 0 {
			continue
		}
		if day, ok := legDepartDate(f.Legs[0]); !ok || day != date {
			return fmt.Errorf("google flights returned a flight departing %s for a search on %s (page not for this search)", f.Legs[0].DepartureTime, date)
		}
	}
	return nil
}

// echoPlace is one echoed place: an airport code (kind 0) or a city entity
// id (kind 4).
type echoPlace struct {
	code string
	kind float64
}

type echoSeg struct {
	from, to echoPlace
	date     string
}

// placeIs reports whether an echoed place is the requested code: the airport
// itself, or a city whose entity the page's place table gives that city code.
func placeIs(p echoPlace, asked string, cities map[string]string) bool {
	switch p.kind {
	case 0:
		return p.code == asked
	case 4:
		code, ok := cities[p.code]
		return ok && code == asked
	}
	return false
}

// readEcho reads the echoed segments and the place table's city codes
// (entity id to city code). ok is false unless every segment and every
// field in it is readable.
func readEcho(query any) (segs []echoSeg, cities map[string]string, ok bool) {
	q, isList := query.([]any)
	if !isList || len(q) < 3 {
		return nil, nil, false
	}
	params := listAt(listAt(q, 1), 1)
	raw := listAt(params, 13)
	if len(raw) == 0 {
		return nil, nil, false
	}
	for _, r := range raw {
		s := asList(r)
		if len(s) <= 6 {
			return nil, nil, false
		}
		from, okFrom := readPlace(s[0])
		to, okTo := readPlace(s[1])
		date, okDate := s[6].(string)
		if !okFrom || !okTo || !okDate || date == "" {
			return nil, nil, false
		}
		segs = append(segs, echoSeg{from: from, to: to, date: date})
	}
	cities = map[string]string{}
	for _, e := range asList(q[2]) {
		rec := listAt(asList(e), 2)
		if len(rec) < 6 {
			continue
		}
		entity, _ := rec[0].(string)
		code, _ := rec[5].(string)
		if entity != "" && code != "" {
			cities[entity] = code
		}
	}
	return segs, cities, true
}

// readPlace reads [[[code, kind]]].
func readPlace(v any) (echoPlace, bool) {
	p := asList(listAt(asList(v), 0))
	if len(p) != 1 {
		return echoPlace{}, false
	}
	pair := asList(p[0])
	if len(pair) < 2 {
		return echoPlace{}, false
	}
	code, okCode := pair[0].(string)
	kind, okKind := pair[1].(float64)
	if !okCode || code == "" || !okKind {
		return echoPlace{}, false
	}
	return echoPlace{code: code, kind: kind}, true
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func listAt(l []any, i int) []any {
	if i < 0 || i >= len(l) {
		return nil
	}
	return asList(l[i])
}
