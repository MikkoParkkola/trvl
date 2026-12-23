package flights

import (
	"fmt"
	"strings"
)

// List pages (MIK-11488 M1): one Google results page for every airport the
// user typed, up to five per side. The echo of such a page must name exactly
// the typed set; the single-place rules (placeIs) never apply here, so an
// airport is matched only by itself echoed as [code, 0].

// readSide reads one side of an echoed segment: a single wrapper whose
// entries are the places, one for a single-place page, several for a list.
func readSide(v any) ([]echoPlace, bool) {
	wrappers := asList(v)
	if len(wrappers) != 1 {
		return nil, false
	}
	entries := asList(wrappers[0])
	places := make([]echoPlace, 0, len(entries))
	for _, raw := range entries {
		p, ok := readPlace(raw)
		if !ok {
			return nil, false
		}
		places = append(places, p)
	}
	return places, len(places) > 0
}

// placeCodes names echoed places for an error message, comma separated.
func placeCodes(ps []echoPlace) string {
	codes := make([]string, len(ps))
	for i, p := range ps {
		codes[i] = p.code
	}
	return strings.Join(codes, ",")
}

// onePlacePerSide: every segment echoes exactly one place on each side, the
// only shape a single-place page has.
func onePlacePerSide(segs []echoSeg) bool {
	for _, s := range segs {
		if len(s.from) != 1 || len(s.to) != 1 {
			return false
		}
	}
	return true
}

// isAirportSet: the echo holds each asked airport once, as an airport
// (kind 0), and nothing else; order is free.
func isAirportSet(echoed []echoPlace, asked []string) bool {
	if len(echoed) != len(asked) {
		return false
	}
	pending := make(map[string]int, len(asked))
	for _, code := range asked {
		pending[code]++
	}
	for _, p := range echoed {
		if p.kind != 0 || pending[p.code] == 0 {
			return false
		}
		pending[p.code]--
	}
	return true
}

// echoedSearchShape reads the trip type, cabin and travellers the page says
// it answered (params[2], [5], [6]; P0, P2 and the AMS-BCN captures). ok is
// false when any of them is missing or not a number.
func echoedSearchShape(query any) (trip, cabin float64, travellers []float64, ok bool) {
	q, _ := query.([]any)
	params := listAt(listAt(q, 1), 1)
	if len(params) <= 6 {
		return 0, 0, nil, false
	}
	trip, okTrip := params[2].(float64)
	cabin, okCabin := params[5].(float64)
	for _, v := range asList(params[6]) {
		n, isNum := v.(float64)
		if !isNum {
			return 0, 0, nil, false
		}
		travellers = append(travellers, n)
	}
	return trip, cabin, travellers, okTrip && okCabin && len(travellers) == 4
}

// listEchoMatches is the gate for a list page: one segment per direction,
// each side exactly the asked airports, the return the mirror of the
// outbound, the asked dates, and the trip type, cabin and travellers sent.
func listEchoMatches(query any, origins, dests []string, date string, opts SearchOptions) error {
	notThisSearch := func(what string) error {
		return fmt.Errorf("google flights list page answered %s (page not for this search)", what)
	}
	segs, _, ok := readEcho(query)
	if !ok {
		return fmt.Errorf("google flights list page does not confirm which search it answers (layout changed?)")
	}
	want := []listSide{{origins, dests, date}}
	if opts.ReturnDate != "" {
		want = append(want, listSide{dests, origins, opts.ReturnDate})
	}
	if len(segs) != len(want) {
		return notThisSearch(fmt.Sprintf("%d journeys where %d were asked", len(segs), len(want)))
	}
	for i, w := range want {
		s := segs[i]
		if !isAirportSet(s.from, w.from) || !isAirportSet(s.to, w.to) || s.date != w.date {
			return notThisSearch(fmt.Sprintf("%s to %s on %s, not %s to %s on %s",
				placeCodes(s.from), placeCodes(s.to), s.date, strings.Join(w.from, ","), strings.Join(w.to, ","), w.date))
		}
	}
	trip, cabin, travellers, ok := echoedSearchShape(query)
	wantTrip := float64(tfsTripOneWay)
	if opts.ReturnDate != "" {
		wantTrip = tfsTripRoundTrip
	}
	adults := float64(min(max(opts.Adults, 1), maxPagePassengers))
	if !ok || trip != wantTrip || cabin != float64(pageCabin(opts)) ||
		travellers[0] != adults || travellers[1] != 0 || travellers[2] != 0 || travellers[3] != 0 {
		return notThisSearch("another trip type, cabin or traveller count")
	}
	return nil
}

type listSide struct {
	from, to []string
	date     string
}

// pageCabin is the cabin the page is asked for; out of range means economy.
// The echo check compares against the same value.
func pageCabin(opts SearchOptions) int {
	if c := int(opts.CabinClass); c >= tfsCabinEconomy && c <= tfsCabinFirst {
		return c
	}
	return tfsCabinEconomy
}
