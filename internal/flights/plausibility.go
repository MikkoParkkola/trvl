package flights

import (
	"regexp"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Reasons a merged flight result is dropped as implausible. They are the keys
// of FlightSearchResult.ImplausibleDropped.
const (
	reasonLegTimes               = "leg_times_inconsistent"
	reasonWrongDirection         = "wrong_direction"
	reasonReturnBeforeArrival    = "return_before_outbound_arrival"
	reasonReturnDateMismatch     = "return_date_mismatch"
	reasonLegBeforePrevious      = "leg_departs_before_previous_arrival"
	reasonNonstopTooLong         = "nonstop_too_long"
	reasonStopsContradictWarning = "stops_contradict_warning"
	reasonStopsContradictLegs    = "stops_contradict_legs"
)

const (
	// maxNonstopElapsed is the longest a nonstop journey can plausibly take.
	maxNonstopElapsed = 20 * time.Hour
	// maxZoneShift bounds the gap between a leg's wall-clock difference and its
	// duration: local times carry no zone, and zones span UTC-12 to UTC+14.
	maxZoneShift = 26 * time.Hour
	// exactDurationSlack is how far a stated duration may differ from the
	// elapsed time between two times that both carry an offset.
	exactDurationSlack = 2 * time.Hour
	// wallClockSlack is the gap two printed local times at one airport need
	// before their order is trusted: a daylight-saving shift can repeat or skip
	// an hour.
	wallClockSlack = 90 * time.Minute
)

var timeOffsetSuffix = regexp.MustCompile(`T\d{2}:\d{2}(:\d{2})?(\.\d+)?(Z|[+-]\d{2}:?\d{2})$`)

// totalDrops is the number of results dropped across all reasons.
func totalDrops(counts map[string]int) int {
	total := 0
	for _, n := range counts {
		total += n
	}
	return total
}

// droppedOf is the drop counts of a search result, nil for no result.
func droppedOf(r *models.FlightSearchResult) map[string]int {
	if r == nil {
		return nil
	}
	return r.ImplausibleDropped
}

// sumDrops adds drop counts together, nil when there are none.
func sumDrops(counts ...map[string]int) map[string]int {
	var total map[string]int
	for _, c := range counts {
		for reason, n := range c {
			if total == nil {
				total = map[string]int{}
			}
			total[reason] += n
		}
	}
	return total
}

// dropImplausible removes merged results that cannot be real itineraries and
// returns how many were removed per reason, nil when none were. A result is
// dropped only on evidence that contradicts itself; a time or count the
// provider left out never counts against it. origin, destination and
// returnDate are the search's own (returnDate "" for a one way).
func dropImplausible(flights []models.FlightResult, origin, destination, returnDate string) ([]models.FlightResult, map[string]int) {
	var dropped map[string]int
	kept := flights[:0:0]
	for _, f := range flights {
		reason := implausibleReason(f, origin, destination, returnDate)
		if reason == "" {
			kept = append(kept, f)
			continue
		}
		if dropped == nil {
			dropped = map[string]int{}
		}
		dropped[reason]++
	}
	return kept, dropped
}

func implausibleReason(f models.FlightResult, origin, destination, returnDate string) string {
	for _, l := range f.Legs {
		if !legTimesPlausible(l) {
			return reasonLegTimes
		}
	}
	out, back, journeys := splitJourneys(f.Legs, returnDate == "")
	if journeys {
		// Within one journey each flight leaves after the previous one landed.
		for _, j := range [][]models.FlightLeg{out, back} {
			for i := 1; i < len(j); i++ {
				if departsBeforeArrival(j[i-1], j[i]) {
					return reasonLegBeforePrevious
				}
			}
		}
	}
	if journeys && len(out) > 0 && !strings.EqualFold(origin, destination) &&
		strings.EqualFold(out[0].DepartureAirport.Code, destination) &&
		strings.EqualFold(out[len(out)-1].ArrivalAirport.Code, origin) {
		return reasonWrongDirection
	}
	if len(back) > 0 && len(out) > 0 {
		if departsBeforeArrival(out[len(out)-1], back[0]) {
			return reasonReturnBeforeArrival
		}
		if returnDate != "" && legLocalDate(back[0].DepartureTime) != "" && legLocalDate(back[0].DepartureTime) != returnDate {
			return reasonReturnDateMismatch
		}
	}
	if f.Stops == 0 {
		// Nonstop: no single flight, and no whole journey, takes this long.
		known := false
		for _, l := range f.Legs {
			if d, ok := legElapsed(l); ok {
				known = true
				if d > maxNonstopElapsed {
					return reasonNonstopTooLong
				}
			}
		}
		if journeys {
			for _, j := range [][]models.FlightLeg{out, back} {
				if d, ok := journeyElapsed(j); ok {
					known = true
					if d > maxNonstopElapsed {
						return reasonNonstopTooLong
					}
				}
			}
		}
		if !known && f.Duration > 0 {
			// Last resort: the itinerary's own total, over every journey in it.
			limit := maxNonstopElapsed
			if len(back) > 0 || returnDate != "" {
				limit *= 2
			}
			if time.Duration(f.Duration)*time.Minute > limit {
				return reasonNonstopTooLong
			}
		}
		for _, w := range f.Warnings {
			if isMultiStopWarning(w) {
				return reasonStopsContradictWarning
			}
		}
		if journeys && (len(out) > 1 || len(back) > 1) {
			return reasonStopsContradictLegs
		}
	}
	return ""
}

// isMultiStopWarning matches the provider's multi-stop warning label, not any
// text that happens to contain the words ("not multi-stop").
func isMultiStopWarning(w string) bool {
	n := strings.NewReplacer("_", "-", " ", "-").Replace(strings.ToLower(strings.TrimSpace(w)))
	return n == "multi-stop" || n == "multistop"
}

// splitJourneys separates a result's legs into the outbound and the return
// journey. ok is false when they cannot be told apart: an untagged round trip.
func splitJourneys(legs []models.FlightLeg, oneWay bool) (out, back []models.FlightLeg, ok bool) {
	tagged := false
	for _, l := range legs {
		tagged = tagged || l.Direction == "inbound" || l.Direction == "outbound"
	}
	if !tagged {
		// A lone untagged leg is the outbound; several untagged legs of a round
		// trip cannot be told apart.
		return legs, nil, oneWay || len(legs) == 1
	}
	for _, l := range legs {
		if l.Direction == "inbound" {
			back = append(back, l)
		} else {
			out = append(out, l)
		}
	}
	return out, back, true
}

// legClock parses a leg time. exact reports that the string carries a UTC
// offset, so differences between exact times are real elapsed time.
func legClock(s string) (t time.Time, exact, ok bool) {
	s = strings.TrimSpace(s)
	if timeOffsetSuffix.MatchString(s) {
		// ParseTemporal has no layout for an offset without seconds.
		for _, layout := range offsetLayouts {
			if t, err := time.Parse(layout, s); err == nil {
				return t, true, true
			}
		}
	}
	t, ok = models.ParseTemporal(s)
	return t, ok && timeOffsetSuffix.MatchString(s), ok
}

var offsetLayouts = []string{
	"2006-01-02T15:04Z07:00",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02T15:04:05.999999999Z07:00",
	"2006-01-02T15:04-0700",
	"2006-01-02T15:04:05-0700",
}

// wallClock drops the zone, leaving the local time as printed.
func wallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

func legLocalDate(s string) string {
	if t, _, ok := legClock(s); ok {
		return t.Format("2006-01-02")
	}
	return ""
}

func legTimesPlausible(l models.FlightLeg) bool {
	if l.Duration < 0 {
		return false
	}
	dep, depExact, depOK := legClock(l.DepartureTime)
	arr, arrExact, arrOK := legClock(l.ArrivalTime)
	if !depOK || !arrOK {
		return true
	}
	if depExact && arrExact {
		d := arr.Sub(dep)
		if d <= 0 {
			return false
		}
		return l.Duration == 0 || absDuration(d-time.Duration(l.Duration)*time.Minute) <= exactDurationSlack
	}
	if l.Duration == 0 {
		return true
	}
	return absDuration(wallClock(arr).Sub(wallClock(dep))-time.Duration(l.Duration)*time.Minute) <= maxZoneShift
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// legElapsed is how long one flight takes: the clock difference when both ends
// carry an offset (real elapsed time), else its stated duration.
func legElapsed(l models.FlightLeg) (time.Duration, bool) {
	dep, depExact, depOK := legClock(l.DepartureTime)
	arr, arrExact, arrOK := legClock(l.ArrivalTime)
	if depOK && arrOK && depExact && arrExact {
		return arr.Sub(dep), true
	}
	if l.Duration > 0 {
		return time.Duration(l.Duration) * time.Minute, true
	}
	return 0, false
}

// journeyElapsed is the time a journey takes: the clock difference when both
// ends carry an offset, else the sum of its leg durations.
func journeyElapsed(legs []models.FlightLeg) (time.Duration, bool) {
	if len(legs) == 0 {
		return 0, false
	}
	dep, depExact, depOK := legClock(legs[0].DepartureTime)
	arr, arrExact, arrOK := legClock(legs[len(legs)-1].ArrivalTime)
	if depOK && arrOK && depExact && arrExact {
		return arr.Sub(dep), true
	}
	var sum time.Duration
	for _, l := range legs {
		if l.Duration <= 0 {
			return 0, false
		}
		sum += time.Duration(l.Duration) * time.Minute
	}
	return sum, true
}

// departsBeforeArrival reports a flight that leaves before the previous one has
// arrived: the return leaving before the outbound landed, or a connection's
// next leg leaving before the one before it. With offsets on both times the
// instants decide. Without, both are printed local times at that one airport,
// which settle the order only when they differ by more than a daylight-saving
// shift; a mix of the two cannot be compared.
func departsBeforeArrival(prev, next models.FlightLeg) bool {
	arr, arrExact, arrOK := legClock(prev.ArrivalTime)
	dep, depExact, depOK := legClock(next.DepartureTime)
	switch {
	case !arrOK || !depOK || arrExact != depExact:
		return false
	case arrExact:
		// Real instants: nobody leaves anywhere before they have arrived.
		return dep.Before(arr)
	}
	a, b := prev.ArrivalAirport.Code, next.DepartureAirport.Code
	if a == "" || !strings.EqualFold(a, b) {
		return false
	}
	return wallClock(arr).Sub(wallClock(dep)) > wallClockSlack
}
