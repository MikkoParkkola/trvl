package flights

import "github.com/MikkoParkkola/trvl/internal/models"

// The stops filter for a round trip's native fares (MIK-11488 RT.5). One rule
// for every level, as Google's page filter means it: a fare passes when EACH
// direction has at most the ceiling's stops. The summed Stops number is only
// what is shown; it never decides the filter.
const (
	causeStopsFilter       = "over the stops filter"
	causeStopsUnknownSplit = "over the stops filter, direction not known"
)

// stopsCeiling is the most stops one direction may have under limit, and
// false when limit sets none.
func stopsCeiling(limit models.MaxStops) (int, bool) {
	switch limit {
	case models.NonStop:
		return 0, true
	case models.OneStop:
		return 1, true
	}
	return 0, false
}

// filterNativeStops keeps the fares whose every direction is within limit and
// records why each other fare was left out. A fare whose stops cannot be
// placed in a direction (untagged legs, or more stops than its legs show) is
// kept only when all of its stops would fit in a single direction.
func filterNativeStops(rows []models.FlightResult, limit models.MaxStops, causes rowCauses) []models.FlightResult {
	ceiling, limited := stopsCeiling(limit)
	if !limited {
		return rows
	}
	kept := rows[:0:0]
	for _, f := range rows {
		out, back, tagged := splitJourneys(f.Legs, false)
		outStops, backStops := max(len(out)-1, 0), max(len(back)-1, 0)
		switch {
		case !tagged || f.Stops > outStops+backStops:
			if max(f.Stops, len(f.Legs)-1) > ceiling {
				causes.mark([]models.FlightResult{f}, causeStopsUnknownSplit)
				continue
			}
		case outStops > ceiling || backStops > ceiling:
			causes.mark([]models.FlightResult{f}, causeStopsFilter)
			continue
		}
		kept = append(kept, f)
	}
	return kept
}
