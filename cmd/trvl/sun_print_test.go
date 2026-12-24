package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/weather"
)

// `trvl sun` prints "none" for an event that does not happen, one plain line
// for the polar night and the midnight sun, and a 24-hour day in the midnight
// sun (#1080). Built from values, not from an answer body.
func TestSunTextForEachStatus(t *testing.T) {
	cases := []struct {
		name    string
		times   weather.SunTimes
		want    []string
		notWant []string
	}{
		{"normal", weather.SunTimes{Sunrise: "06:10", Sunset: "19:40", SolarNoon: "12:55", DayLength: 48600,
			SunStatus: "normal", CivilTwilightBegin: "05:35", CivilTwilightEnd: "20:15"},
			[]string{"  Sunrise      : 06:10", "  Sunset       : 19:40", "  Day length   : 13h 30m"},
			[]string{"none", "polar night", "midnight sun"}},
		{"normal, the sun does not set on this date", weather.SunTimes{Sunrise: "23:58", SolarNoon: "10:50", DayLength: 86100,
			SunStatus: "normal", CivilTwilightBegin: "22:40", CivilTwilightEnd: ""},
			[]string{"  Sunrise      : 23:58", "  Sunset       : none", "  Day length   : 23h 55m"},
			[]string{"polar night", "midnight sun"}},
		{"polar night", weather.SunTimes{SolarNoon: "10:42", SunStatus: "polar_night",
			CivilTwilightBegin: "08:31", CivilTwilightEnd: "12:53"},
			[]string{"The sun does not rise on this day (polar night).", "  Sunrise      : none", "  Sunset       : none",
				"  Dawn (civil) : 08:31", "  Day length   : 0h 00m"},
			nil},
		{"midnight sun", weather.SunTimes{SolarNoon: "10:46", DayLength: 86400, SunStatus: "midnight_sun"},
			[]string{"The sun does not set on this day (midnight sun).", "  Sunrise      : none", "  Dawn (civil) : none",
				"  Dusk (civil) : none", "  Day length   : 24h 00m"},
			nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			printSunTimes(&out, &weather.SunTimesResult{Success: true, City: "Tromsø", SunTimes: tc.times, Attribution: weather.SunAttribution})
			text := out.String()
			for _, w := range append(tc.want, weather.SunAttribution) {
				if !strings.Contains(text, w) {
					t.Errorf("output lacks %q:\n%s", w, text)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(text, w) {
					t.Errorf("output has %q:\n%s", w, text)
				}
			}
		})
	}
}
