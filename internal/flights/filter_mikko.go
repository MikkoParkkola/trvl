package flights

// filter_mikko.go -- Mikko-specific post-search flight filters.
//
// These filters implement Tier 1-2 of Mikko Parkkola's travel search mental
// model. They are additive: none break existing behaviour. All live in this
// separate file per the constraint "Do NOT modify existing filters".
//
// Filters in this file:
//   - FilterByLongLayover  (Task C: --min-layover / --layover-at)
//   - FilterByLoungeAccess (Task D: --lounge-required)
//   - FilterByAamuyo       (Task E: --no-aamuyo)

import (
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// FilterByLongLayover keeps only flights that have at least one layover whose
// duration meets minLayoverMinutes AND whose airport matches one of the
// layoverAirports list (case-insensitive, IATA codes).
//
// When layoverAirports is empty the airport constraint is skipped (any airport
// qualifies).  When minLayoverMinutes == 0 the duration constraint is skipped.
// Both zero means "no filter" -- all flights pass.
//
// Uses models.FlightLeg.LayoverMinutes which is set to 0 for the first leg;
// non-zero legs carry the gap to the previous arrival.
func FilterByLongLayover(flts []models.FlightResult, minLayoverMinutes int, layoverAirports []string) []models.FlightResult {
	if minLayoverMinutes == 0 && len(layoverAirports) == 0 {
		return flts
	}

	// Normalise airport list for O(1) lookup.
	airports := make(map[string]bool, len(layoverAirports))
	for _, a := range layoverAirports {
		airports[strings.ToUpper(strings.TrimSpace(a))] = true
	}

	out := make([]models.FlightResult, 0, len(flts))
	for _, f := range flts {
		if hasQualifyingLayover(f, minLayoverMinutes, airports) {
			out = append(out, f)
		}
	}
	return out
}

// hasQualifyingLayover returns true when the flight has at least one layover
// that satisfies both the duration and airport constraints.
func hasQualifyingLayover(f models.FlightResult, minMinutes int, airports map[string]bool) bool {
	for i, leg := range f.Legs {
		if i == 0 {
			continue // first leg has no preceding layover
		}
		// Duration check.
		if minMinutes > 0 && leg.LayoverMinutes < minMinutes {
			continue
		}
		// Airport check: the layover airport is the departure airport of THIS leg
		// (i.e. where the passenger waits).
		if len(airports) > 0 {
			code := strings.ToUpper(strings.TrimSpace(leg.DepartureAirport.Code))
			if !airports[code] {
				continue
			}
		}
		return true
	}
	return false
}

// FilterByLoungeAccess drops flights with a stopover airport where hasLounge
// says there is no lounge. An airport it cannot answer for (an error) drops
// nothing: it comes back in unchecked, so the caller can say so. Each airport
// is asked for once, and flights without a stopover ask for none.
func FilterByLoungeAccess(flts []models.FlightResult, hasLounge func(airport string) (bool, error)) (kept []models.FlightResult, unchecked []string) {
	missing := map[string]bool{}
	asked := map[string]bool{}
	kept = make([]models.FlightResult, 0, len(flts))
	for _, f := range flts {
		drop := false
		for i, leg := range f.Legs {
			airport := strings.ToUpper(strings.TrimSpace(leg.DepartureAirport.Code))
			if i == 0 || leg.LayoverMinutes == 0 || airport == "" {
				continue
			}
			if !asked[airport] {
				asked[airport] = true
				found, err := hasLounge(airport)
				missing[airport] = err == nil && !found
				if err != nil {
					unchecked = append(unchecked, airport)
				}
			}
			drop = drop || missing[airport]
		}
		if !drop {
			kept = append(kept, f)
		}
	}
	return kept, unchecked
}

// aamuyoFloorDefault is used when no preference is set.
// boardingFloorDefault is the default earliest departure time after an
// overnight layover. Unhurried wake + breakfast per Mikko's travel model.
const boardingFloorDefault = "10:00"

// overnightLayoverMinutes is the layover duration that triggers the
// early-connection rule. Per mental model: 8h+ layover = overnight.
const overnightLayoverMinutes = 8 * 60

// FilterByEarlyConnection drops flights that violate the no-early-connection
// rule: when there is an overnight layover (>= 8 h), the subsequent leg must
// depart at or after boardingFloor (HH:MM, 24-hour format, local time).
//
// boardingFloor="" uses the default ("10:00"). Flights with no overnight
// layovers are not affected.
//
// Rationale: after sleeping at a transfer hub, the traveler wants to wake
// without hurry and have breakfast before the next departure. Per-user
// configurable via preferences.EarlyConnectionFloor (or legacy AamuyoFloor).
func FilterByEarlyConnection(flts []models.FlightResult, boardingFloor string) []models.FlightResult {
	if boardingFloor == "" {
		boardingFloor = boardingFloorDefault
	}

	out := make([]models.FlightResult, 0, len(flts))
	for _, f := range flts {
		if earlyConnectionOK(f, boardingFloor) {
			out = append(out, f)
		}
	}
	return out
}

// FilterByAamuyo is a deprecated alias for FilterByEarlyConnection. Retained
// for backwards compatibility with callers written before the rename.
//
// Deprecated: Use FilterByEarlyConnection instead.
func FilterByAamuyo(flts []models.FlightResult, boardingFloor string) []models.FlightResult {
	return FilterByEarlyConnection(flts, boardingFloor)
}

// earlyConnectionOK returns true when the flight does not violate the rule.
func earlyConnectionOK(f models.FlightResult, floor string) bool {
	for i, leg := range f.Legs {
		if i == 0 {
			continue
		}
		if leg.LayoverMinutes < overnightLayoverMinutes {
			continue
		}
		// Overnight layover found. Check departure time of THIS leg.
		depHHMM := extractLegDepartureHHMM(leg)
		if depHHMM == "" {
			continue // can't determine -- keep the flight
		}
		if depHHMM < floor {
			return false // too early after overnight layover
		}
	}
	return true
}

// extractLegDepartureHHMM extracts the HH:MM portion from a single FlightLeg's
// DepartureTime field. Handles ISO datetime (with T separator), space-separated,
// and bare HH:MM formats.
func extractLegDepartureHHMM(leg models.FlightLeg) string {
	dt := leg.DepartureTime
	if dt == "" {
		return ""
	}
	if idx := strings.LastIndex(dt, "T"); idx >= 0 && idx+6 <= len(dt) {
		return dt[idx+1 : idx+6]
	}
	if idx := strings.LastIndex(dt, " "); idx >= 0 && idx+6 <= len(dt) {
		return dt[idx+1 : idx+6]
	}
	if len(dt) >= 5 && dt[2] == ':' {
		return dt[:5]
	}
	return ""
}
