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
)

var timeOffsetSuffix = regexp.MustCompile(`T\d{2}:\d{2}(:\d{2})?(\.\d+)?(Z|[+-]\d{2}:?\d{2})$`)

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
	if journeys && len(out) > 0 && !strings.EqualFold(origin, destination) &&
		strings.EqualFold(out[0].DepartureAirport.Code, destination) &&
		strings.EqualFold(out[len(out)-1].ArrivalAirport.Code, origin) {
		return reasonWrongDirection
	}
	if len(back) > 0 && len(out) > 0 {
		if returnBeforeArrival(out[len(out)-1], back[0]) {
			return reasonReturnBeforeArrival
		}
		if returnDate != "" && legLocalDate(back[0].DepartureTime) != "" && legLocalDate(back[0].DepartureTime) != returnDate {
			return reasonReturnDateMismatch
		}
	}
	if f.Stops == 0 && journeys {
		for _, j := range [][]models.FlightLeg{out, back} {
			if d, ok := journeyElapsed(j); ok && d > maxNonstopElapsed {
				return reasonNonstopTooLong
			}
		}
	}
	if f.Stops == 0 {
		for _, w := range f.Warnings {
			if lw := strings.ToLower(w); strings.Contains(lw, "multi-stop") || strings.Contains(lw, "multistop") || strings.Contains(lw, "multi_stop") {
				return reasonStopsContradictWarning
			}
		}
		if journeys && (len(out) > 1 || len(back) > 1) {
			return reasonStopsContradictLegs
		}
	}
	return ""
}

// splitJourneys separates a result's legs into the outbound and the return
// journey. ok is false when they cannot be told apart: an untagged round trip.
func splitJourneys(legs []models.FlightLeg, oneWay bool) (out, back []models.FlightLeg, ok bool) {
	tagged := false
	for _, l := range legs {
		tagged = tagged || l.Direction == "inbound"
	}
	if !tagged {
		return legs, nil, oneWay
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
		return arr.After(dep)
	}
	if l.Duration == 0 {
		return true
	}
	diff := wallClock(arr).Sub(wallClock(dep)) - time.Duration(l.Duration)*time.Minute
	if diff < 0 {
		diff = -diff
	}
	return diff <= maxZoneShift
}

// journeyElapsed is the time a journey takes: the sum of its leg durations, or
// the clock difference when both ends carry an offset.
func journeyElapsed(legs []models.FlightLeg) (time.Duration, bool) {
	if len(legs) == 0 {
		return 0, false
	}
	var sum time.Duration
	known := true
	for _, l := range legs {
		if l.Duration <= 0 {
			known = false
			break
		}
		sum += time.Duration(l.Duration) * time.Minute
	}
	if known {
		return sum, true
	}
	dep, depExact, depOK := legClock(legs[0].DepartureTime)
	arr, arrExact, arrOK := legClock(legs[len(legs)-1].ArrivalTime)
	if depOK && arrOK && depExact && arrExact {
		return arr.Sub(dep), true
	}
	return 0, false
}

// returnBeforeArrival reports a return that leaves the destination before the
// outbound has arrived there. Both times are local to that one airport, so the
// printed clocks compare directly.
func returnBeforeArrival(outLast, backFirst models.FlightLeg) bool {
	a, b := outLast.ArrivalAirport.Code, backFirst.DepartureAirport.Code
	if a == "" || !strings.EqualFold(a, b) {
		return false
	}
	arr, _, arrOK := legClock(outLast.ArrivalTime)
	dep, _, depOK := legClock(backFirst.DepartureTime)
	return arrOK && depOK && wallClock(dep).Before(wallClock(arr))
}
