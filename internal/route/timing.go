package route

import (
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MinConnectionTime returns the minimum transfer time between two transport modes.
// For same-mode connections (train→train), shorter times are allowed.
// For cross-mode connections involving flights, longer times account for
// airport transit, check-in, and baggage claim.
func MinConnectionTime(prevMode, nextMode string) time.Duration {
	key := prevMode + "→" + nextMode
	if d, ok := connectionTimes[key]; ok {
		return d
	}
	// Default: 60 minutes for unknown combinations.
	return 60 * time.Minute
}

// connectionTimes maps "prevMode→nextMode" to minimum connection durations.
var connectionTimes = map[string]time.Duration{
	// Same mode
	"flight→flight": 120 * time.Minute, // self-transfer at hub airport
	"train→train":   30 * time.Minute,
	"bus→bus":       30 * time.Minute,
	"ferry→ferry":   60 * time.Minute,

	// Ground to flight (need airport transit + check-in)
	"train→flight": 120 * time.Minute,
	"bus→flight":   120 * time.Minute,
	"ferry→flight": 120 * time.Minute,

	// Flight to ground (baggage claim + transit to station)
	"flight→train": 120 * time.Minute,
	"flight→bus":   120 * time.Minute,
	"flight→ferry": 150 * time.Minute,

	// Ground cross-mode
	"train→bus":   30 * time.Minute,
	"bus→train":   30 * time.Minute,
	"train→ferry": 60 * time.Minute,
	"ferry→train": 60 * time.Minute,
	"bus→ferry":   60 * time.Minute,
	"ferry→bus":   60 * time.Minute,
}

// timeLayouts are the datetime formats used by various providers.
var timeLayouts = []string{
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
}

// parseFlexTime parses a datetime string using multiple layouts.
func parseFlexTime(s string) (time.Time, bool) {
	t, _, ok := parseClock(s)
	return t, ok
}

// parseClock parses like parseFlexTime and also says whether the string
// carried a UTC offset. Without one the time is station wall clock (ÖBB before
// #816, Google Flights), and its instant is unknown.
func parseClock(s string) (t time.Time, zoned, ok bool) {
	for i, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, i == 0, true
		}
	}
	return time.Time{}, false, false
}

// wallClock is t's clock reading with the offset dropped.
func wallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}

// clockGap is b minus a. Two instants subtract exactly; when either side has
// no offset, the clock readings are subtracted instead, which is right for two
// times at one place (a change of trains) whatever form each provider used.
func clockGap(a, b string) (time.Duration, bool) {
	ta, za, ok := parseClock(a)
	if !ok {
		return 0, false
	}
	tb, zb, ok := parseClock(b)
	if !ok {
		return 0, false
	}
	if za && zb {
		return tb.Sub(ta), true
	}
	return wallClock(tb).Sub(wallClock(ta)), true
}

// constraint is a --depart-after / --arrive-by bound. A bare clock time, or a
// datetime without an offset, is the traveller's local clock.
type constraint struct {
	at    time.Time
	zoned bool
}

// before reports whether s is earlier than the bound, comparing instants when
// both carry an offset and clock readings otherwise.
func (c constraint) before(s string) (bool, bool) {
	t, zoned, ok := parseClock(s)
	if !ok {
		return false, false
	}
	if zoned && c.zoned {
		return t.Before(c.at), true
	}
	return wallClock(t).Before(wallClock(c.at)), true
}

func (c constraint) after(s string) (bool, bool) {
	t, zoned, ok := parseClock(s)
	if !ok {
		return false, false
	}
	if zoned && c.zoned {
		return t.After(c.at), true
	}
	return wallClock(t).After(wallClock(c.at)), true
}

func parseConstraintTime(date, value string) (constraint, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return constraint{}, false
	}
	if t, zoned, ok := parseClock(value); ok {
		return constraint{at: t, zoned: zoned}, true
	}

	day, err := models.ParseDate(date)
	if err != nil {
		return constraint{}, false
	}

	for _, layout := range []string{"15:04", "15:04:05"} {
		tod, err := time.Parse(layout, value)
		if err == nil {
			return constraint{at: time.Date(day.Year(), day.Month(), day.Day(), tod.Hour(), tod.Minute(), tod.Second(), 0, time.UTC)}, true
		}
	}

	return constraint{}, false
}

// IsConnectionFeasible checks if there is enough time between two legs
// for a transfer, given the transport modes.
func IsConnectionFeasible(arriveTime, departTime string, prevMode, nextMode string) bool {
	gap, ok := clockGap(arriveTime, departTime)
	return ok && gap >= MinConnectionTime(prevMode, nextMode)
}
