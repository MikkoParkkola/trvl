package flights

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// TimeWindow is a span of local clock time as "HH:MM", both ends included. An
// empty side is open. It says nothing about the day: a trip that lands at
// 08:00 the next morning fits "07:00-09:00".
type TimeWindow struct{ After, Before string }

// SetTimeWindows reads the windows of each direction as a traveller writes
// them: "09:00-12:00", "09:00-" or "-18:00". An empty text sets no window.
func (o *SearchOptions) SetTimeWindows(depart, arrive, returnDepart, returnArrive string) error {
	out := TimeWindow{After: o.DepartAfter, Before: o.DepartBefore}
	for _, w := range []struct {
		name, text string
		into       *TimeWindow
		back       bool
	}{
		{"depart", depart, &out, false},
		{"arrive", arrive, &o.Arrive, false},
		{"return depart", returnDepart, &o.ReturnDepart, true},
		{"return arrive", returnArrive, &o.ReturnArrive, true},
	} {
		if strings.TrimSpace(w.text) == "" {
			continue
		}
		if w.back && o.ReturnDate == "" {
			return fmt.Errorf("the %s window needs a return date", w.name)
		}
		read, err := parseTimeWindow(w.text)
		if err != nil {
			return fmt.Errorf("%s window: %w", w.name, err)
		}
		*w.into = read
	}
	o.DepartAfter, o.DepartBefore = out.After, out.Before
	return nil
}

func parseTimeWindow(text string) (TimeWindow, error) {
	after, before, found := strings.Cut(text, "-")
	w := TimeWindow{After: strings.TrimSpace(after), Before: strings.TrimSpace(before)}
	for _, side := range []*string{&w.After, &w.Before} {
		if *side == "" {
			continue
		}
		t, err := time.Parse("15:04", *side)
		if err != nil {
			found = false
			break
		}
		*side = t.Format("15:04") // 9:00 reads as 09:00
	}
	if !found || w == (TimeWindow{}) {
		return TimeWindow{}, fmt.Errorf("%q is not a time window; write 09:00-12:00, 09:00- or -12:00", text)
	}
	if w.After != "" && w.Before != "" && w.After > w.Before {
		return TimeWindow{}, fmt.Errorf("%q ends before it starts; a window cannot run past midnight", text)
	}
	return w, nil
}

// holds reports whether a local "2006-01-02T15:04" stamp is inside the window.
// A stamp that cannot be read is inside an unset window only.
func (w TimeWindow) holds(stamp string) bool {
	if w == (TimeWindow{}) {
		return true
	}
	if len(stamp) < len("2006-01-02T15:04") {
		return false
	}
	clock := stamp[len("2006-01-02T"):len("2006-01-02T15:04")]
	return (w.After == "" || clock >= w.After) && (w.Before == "" || clock <= w.Before)
}

// minutes gives the window's ends in minutes after midnight, -1 for an open one.
func (w TimeWindow) minutes() (from, to int) {
	at := func(clock string) int {
		t, err := time.Parse("15:04", clock)
		if err != nil {
			return -1
		}
		return t.Hour()*60 + t.Minute()
	}
	return at(w.After), at(w.Before)
}

// fitsTimeWindows holds each direction of a trip to its own windows. A round
// trip whose way back is chosen only at booking has no times to hold, so it
// does not pass a return window.
func fitsTimeWindows(f models.FlightResult, opts SearchOptions) bool {
	var out, back []models.FlightLeg
	for _, l := range f.Legs {
		if l.Direction == "inbound" {
			back = append(back, l)
		} else {
			out = append(out, l)
		}
	}
	fits := func(legs []models.FlightLeg, depart, arrive TimeWindow) bool {
		if len(legs) == 0 {
			return depart == (TimeWindow{}) && arrive == (TimeWindow{})
		}
		return depart.holds(legs[0].DepartureTime) && arrive.holds(legs[len(legs)-1].ArrivalTime)
	}
	return fits(out, opts.departWindow(), opts.Arrive) && (opts.ReturnDate == "" || fits(back, opts.ReturnDepart, opts.ReturnArrive))
}

func (o SearchOptions) departWindow() TimeWindow {
	return TimeWindow{After: o.DepartAfter, Before: o.DepartBefore}
}

func (o SearchOptions) hasTimeWindow() bool {
	return o.departWindow() != (TimeWindow{}) || o.Arrive != (TimeWindow{}) || o.ReturnDepart != (TimeWindow{}) || o.ReturnArrive != (TimeWindow{})
}

// wayBack turns the options of a round trip's outbound leg into those of its
// inbound leg.
func (o SearchOptions) wayBack() SearchOptions {
	o.DepartAfter, o.DepartBefore = o.ReturnDepart.After, o.ReturnDepart.Before
	o.Arrive = o.ReturnArrive
	return o
}

// longestWay is the travel time a duration limit is held against: of a round
// trip the longer direction, not the sum of both.
func longestWay(f models.FlightResult) int {
	var out, back int
	for _, l := range f.Legs {
		if l.Duration == 0 {
			return f.Duration // the source times the trip only
		}
		if l.Direction == "inbound" {
			back += l.Duration + l.LayoverMinutes
		} else {
			out += l.Duration + l.LayoverMinutes
		}
	}
	if back == 0 {
		return f.Duration
	}
	return max(out, back)
}

// keepFittingLegs drops one-way flights outside the time windows or over the
// duration limit, for carriers whose own search takes neither.
func keepFittingLegs(flights []models.FlightResult, opts SearchOptions) []models.FlightResult {
	return slices.DeleteFunc(flights, func(f models.FlightResult) bool {
		return !fitsTimeWindows(f, opts) || (opts.MaxDuration > 0 && longestWay(f) > opts.MaxDuration)
	})
}

// setKiwiFilters asks Kiwi itself for trips that fit, because it answers with
// 15 at most. It takes whole hours, so ends are rounded outwards and trvl
// checks the exact limits afterwards.
func setKiwiFilters(args map[string]any, opts SearchOptions) {
	for name, w := range map[string]TimeWindow{"dtime": opts.departWindow(), "atime": opts.Arrive} {
		from, to := w.minutes()
		if from >= 0 {
			args[name+"_from"] = from / 60
		}
		if up := (to + 59) / 60; to >= 0 && up < 24 {
			args[name+"_to"] = up
		}
	}
	if opts.MaxDuration > 0 {
		args["max_fly_duration"] = (opts.MaxDuration + 59) / 60
	}
	if len(opts.Airlines) > 0 {
		args["select_airlines"] = strings.Join(upperCodes(opts.Airlines), ",")
	}
	if at := upperCodes(opts.LayoverAt); len(at) > 0 {
		args["stopover_airports"] = strings.Join(at, ",")
	}
	switch opts.MaxStops {
	case models.NonStop:
		args["max_sector_stopovers"] = 0
	case models.OneStop:
		args["max_sector_stopovers"] = 1
	}
}

// setSkiplaggedTimes sends the outbound windows; Skiplagged has none for the
// way back. It cannot limit a whole journey, but no layover is longer than one.
func setSkiplaggedTimes(args map[string]any, opts SearchOptions) {
	if opts.MaxDuration > 0 {
		args["maxLayoverDuration"] = opts.MaxDuration
	}
	for name, w := range map[string]TimeWindow{"departureTime": opts.departWindow(), "arrivalTime": opts.Arrive} {
		from, to := w.minutes()
		if from >= 0 {
			args[name+"Earliest"] = from
		}
		if to >= 0 {
			args[name+"Latest"] = to
		}
	}
}
