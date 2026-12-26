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
	case c.strategy == baselineStrategy:
		return action
	}
	return flights.WithoutGooglePage(action)
}

// baselineStrategy names the one candidate built as the direct booking the
// user asked about. searchCtx gives it the action's Google page by this name,
// set where the candidate is made, so a future candidate kind without hack
// types can never take the page by accident.
const baselineStrategy = "Direct booking"

// withUnpriced adds what has no price. The trip the user asked for comes first,
// with the reason: without it the other options have nothing to be compared
// with. Then the flex days that ended with no price (the sweep priced
// none of them, the one-by-one search failed, or the budget did not reach
// them) to the note, so an omitted day is not read as a day with no fares.
func withUnpriced(note string, candidates []*candidate) string {
	var days []string
	for _, c := range candidates {
		if isFlexDay(c) && !c.searched {
			days = append(days, c.departDate)
		}
	}
	var parts []string
	for _, c := range candidates {
		if c.strategy == baselineStrategy && !c.searched {
			reason := c.failure
			if reason == "" {
				reason = "no source returned a fare"
			}
			parts = append(parts, "The trip you asked for ("+c.origin+" to "+c.dest+", "+c.departDate+") has no price: "+strings.TrimSuffix(reason, ".")+".")
		}
	}
	if note != "" {
		parts = append(parts, note)
	}
	if len(days) > 0 {
		parts = append(parts, "flex dates not priced: "+strings.Join(days, ", ")+".")
	}
	return strings.Join(parts, " ")
}
