package optimizer

import (
	"context"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/flights"
)

// A flex day is searched under the sweep's own policy (MIK-11523): the sweep's
// marker keeps Google out and its stop list keeps a refusing provider
// stopped, whether the day is priced by the range search or searched alone.

// isFlexDay reports a date-flex candidate.
func isFlexDay(c *candidate) bool {
	return len(c.hackTypes) == 1 && c.hackTypes[0] == "date_flex"
}

// candidateSearch is the flight search of one candidate; tests replace it.
var candidateSearch = flights.SearchFlightsWithClient

// searchCtx is the context a candidate's own flight search runs in: the
// sweep's for a flex day; the action's, with its one Google page, for the
// baseline (the direct booking asked about); and for every other alternative
// the action's without a page (MIK-11488 RT.7).
func searchCtx(c *candidate, action, sweep context.Context) context.Context {
	switch {
	case isFlexDay(c):
		return sweep
	case len(c.hackTypes) == 0:
		return action
	}
	return flights.WithoutGooglePage(action)
}

// withUnpriced adds the flex days that ended with no price (the sweep priced
// none of them, the one-by-one search failed, or the budget did not reach
// them) to the note, so an omitted day is not read as a day with no fares.
func withUnpriced(note string, candidates []*candidate) string {
	var days []string
	for _, c := range candidates {
		if isFlexDay(c) && !c.searched {
			days = append(days, c.departDate)
		}
	}
	if len(days) == 0 {
		return note
	}
	out := "flex dates not priced: " + strings.Join(days, ", ") + "."
	if note == "" {
		return out
	}
	return note + " " + out
}
