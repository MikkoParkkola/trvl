package tripsearch

import (
	"slices"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// userOriginFirst puts the airports the user named (for "home", the home
// airports) ahead of the nearby ones the expansion added, keeping the rest in
// order. The multi-airport search gives the action's one Google page to the
// first pair it searches, so this decides that the user's own route gets it
// (MIK-11488 RT.7).
func userOriginFirst(origins []string, originArg string, prefs *preferences.Preferences) []string {
	var own []string
	if strings.EqualFold(strings.TrimSpace(originArg), "home") {
		if prefs != nil {
			own = prefs.HomeAirports
		}
	} else {
		own = flights.ParseAirports(originArg)
	}
	// Codes compare case-insensitively: a home airport from preferences can
	// reach the expanded list in the case it was saved in.
	out := make([]string, 0, len(origins))
	for _, o := range own {
		for _, e := range origins {
			if strings.EqualFold(strings.TrimSpace(o), e) && !slices.Contains(out, e) {
				out = append(out, e)
			}
		}
	}
	for _, o := range origins {
		if !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return out
}
