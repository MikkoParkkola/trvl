package models

import "strings"

// DropSupersededFerryEstimates removes the sailings trvl adds from its own
// built-in timetable for a line whose real departures a live source gave for
// the same cities and day. A built-in timetable ages; a live one says which
// boats sail that day, also when it has no fare for one (MIK-11598). Every
// estimated ferry fare is from a built-in timetable. Without a live row they
// stay. The second result names the providers that lost rows.
func DropSupersededFerryEstimates(routes []GroundRoute) ([]GroundRoute, map[string]bool) {
	day := func(r GroundRoute) string {
		date, _, _ := strings.Cut(r.Departure.Time, "T")
		return ferryLine(r.Provider) + "|" + canonPlaceKey(r.Departure.City) + ">" + canonPlaceKey(r.Arrival.City) + "|" + date
	}
	live := map[string]bool{}
	for _, r := range routes {
		if strings.EqualFold(r.Type, "ferry") && r.PriceProvenance != PriceEstimated && r.Transfers == 0 {
			live[day(r)] = true
		}
	}
	dropped := map[string]bool{}
	out := make([]GroundRoute, 0, len(routes))
	for _, r := range routes {
		if strings.EqualFold(r.Type, "ferry") && r.PriceProvenance == PriceEstimated && live[day(r)] {
			dropped[r.Provider] = true
			continue
		}
		out = append(out, r)
	}
	return out, dropped
}
