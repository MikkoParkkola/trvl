package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/weather"
)

// `trvl sun` prints "none" for an event that does not happen, one plain line
// for the polar night and the midnight sun, and a 24-hour day in the midnight
// sun (#1080). Built from values, not from an answer body.
func TestSunTextShowsTheCitysOwnTime(t *testing.T) {
	var out bytes.Buffer
	printSunTimes(&out, &weather.SunTimesResult{Success: true, City: "Helsinki", SunTimes: weather.SunTimes{
		Date: "2026-06-21", TimeZone: "Europe/Helsinki", SunStatus: "normal", DayLength: 68160,
		Sunrise: "2026-06-21T03:54:02+03:00", Sunset: "2026-06-21T22:50:12+03:00",
		SolarNoon: "2026-06-21T13:22:07+03:00", CivilTwilightEnd: "2026-06-22T00:38:00+03:00",
	}})
	for _, want := range []string{
		"2026-06-21, local time (Europe/Helsinki)", "  Sunrise      : 03:54\n", "  Sunset       : 22:50\n",
		"  Dusk (civil) : 00:38 on 2026-06-22\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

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

func TestFailedLookupIsAnError(t *testing.T) {
	res := &weather.SunTimesResult{City: "Nowhere", Error: "city not found"}

	var text bytes.Buffer
	if err := endLookup(&text, "", res, "sun times", res.Error); err == nil || text.Len() != 0 {
		t.Errorf("text: err = %v, output = %q", err, text.String())
	}

	var out bytes.Buffer
	err := endLookup(&out, "json", res, "sun times", res.Error)
	var own ownJSONError
	if !errors.As(err, &own) {
		t.Errorf("json: err = %v, want a failure that prints no second object", err)
	}
	if !json.Valid(out.Bytes()) {
		t.Errorf("json: not one object: %s", out.String())
	}

	if err := endLookup(&out, "json", &weather.SunTimesResult{Success: true}, "sun times", ""); err != nil {
		t.Errorf("a lookup that worked: %v", err)
	}
}
