package flights

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// sweepDay is one day of a sweep as the range summary reads it.
type sweepDay struct {
	date   string
	priced bool
	res    *models.FlightSearchResult
	err    error
}

// dayAnswered reports whether at least one asked provider answered the day
// (priced or empty). A day nobody answered was not searched.
func dayAnswered(res *models.FlightSearchResult) bool {
	if res == nil {
		return false
	}
	for _, st := range res.ProviderStatuses {
		if dayStatusAsked(st.Status) && st.Error == "" {
			return true
		}
	}
	return false
}

// dayGaps lists why a day is not fully searched: each asked provider that
// failed, else the search error. A stopped provider is left out; the range
// names it once.
func dayGaps(d sweepDay, stops *sweepStops) []string {
	var out []string
	if d.res != nil {
		for _, st := range d.res.ProviderStatuses {
			if st.Error == "" || !dayStatusAsked(st.Status) {
				continue
			}
			if _, ok := stops.stopped(stopKey(st)); ok {
				continue
			}
			out = append(out, namedGap(st))
		}
	}
	if len(out) == 0 && d.err != nil {
		out = append(out, d.err.Error())
	}
	if len(out) == 0 && d.res != nil && d.res.Error != "" && !dayAnswered(d.res) {
		out = append(out, d.res.Error)
	}
	return out
}

// namedGap is a provider's failure text, prefixed with the provider's name
// when the text does not already say it (a timeout, a breaker skip).
func namedGap(st models.ProviderStatus) string {
	name := st.Name
	if name == "" {
		name = st.ID
	}
	if name == "" || strings.Contains(strings.ToLower(st.Error), strings.ToLower(name)) {
		return st.Error
	}
	return name + ": " + st.Error
}

// dayComplete reports a day every asked provider answered.
func dayComplete(d sweepDay) bool {
	if d.err != nil || d.res == nil {
		return false
	}
	for _, st := range d.res.ProviderStatuses {
		if st.Error != "" && dayStatusAsked(st.Status) {
			return false
		}
	}
	return d.res.Success
}

// sweepPartial states, once for the range, the days not searched, the days
// searched in part, why, and each provider the sweep stopped asking. It is
// empty when every day was fully searched.
func sweepPartial(days []sweepDay, stops *sweepStops) string {
	var missed, inPart, reasons []string
	seen := map[string]bool{}
	for _, d := range days {
		if dayComplete(d) {
			continue
		}
		if d.priced || dayAnswered(d.res) {
			inPart = append(inPart, d.date)
		} else {
			missed = append(missed, d.date)
		}
		for _, r := range dayGaps(d, stops) {
			if !seen[r] {
				seen[r] = true
				reasons = append(reasons, r)
			}
		}
	}
	if len(missed)+len(inPart) == 0 {
		return ""
	}
	var parts []string
	if len(missed) > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d days not searched (%s)", len(missed), len(days), strings.Join(missed, ", ")))
	}
	if len(inPart) > 0 {
		parts = append(parts, fmt.Sprintf("%d searched in part (%s)", len(inPart), strings.Join(inPart, ", ")))
	}
	out := "partial: " + strings.Join(parts, ", ") + "."
	if len(reasons) > 0 {
		out += " " + strings.Join(reasons, "; ") + "."
	}
	for _, name := range emptyEveryDay(days) {
		if len(days) == 1 {
			out += fmt.Sprintf(" %s returned no flights on %s.", name, days[0].date)
			continue
		}
		out += fmt.Sprintf(" %s returned no flights on any of the %d days.", name, len(days))
	}
	for _, st := range stops.list() {
		out += fmt.Sprintf(" %s refused (%s: %s) and was not asked again in this range.", st.provider, st.reason, st.msg)
	}
	return out
}

// emptyEveryDay names, in status order, each provider that was asked on
// every day and answered each day with no flights. Its silence is otherwise
// read as one more empty answer among the day's sources.
func emptyEveryDay(days []sweepDay) []string {
	var keys []string
	count, name := map[string]int{}, map[string]string{}
	for _, d := range days {
		if d.res == nil {
			return nil
		}
		// A day counts once per provider, and only when every row it has that
		// day (a round trip has one per leg) answered with no flights.
		today := map[string]bool{}
		for _, st := range d.res.ProviderStatuses {
			key := stopKey(st)
			empty := st.Status == models.StatusCheckedNoHit && st.Error == ""
			if was, seen := today[key]; seen {
				today[key] = was && empty
				continue
			}
			today[key] = empty
			if _, named := name[key]; !named {
				keys = append(keys, key)
				name[key] = cmp.Or(withoutLeg(st.Name, " "), key)
			}
		}
		for key, empty := range today {
			if empty {
				count[key]++
			}
		}
	}
	var out []string
	for _, key := range keys {
		if count[key] == len(days) {
			out = append(out, name[key])
		}
	}
	return out
}
