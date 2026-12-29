package weather

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// Hand-written examples of the sunrise-sunset.org v2 answer shape (flat, no
// "results" wrapper and no "status"; an event that does not happen is null),
// holding only the fields trvl reads. They are not recorded answers. The
// values follow issue #1080: Tromsø on 2026-12-21 (polar night: civil twilight
// 08:31 to 12:53 UTC, an hour later in local time) and 2026-06-21 (midnight sun: 24 hours of light). The
// normal day is TestParseSunTimes.
const (
	sunV2PolarNight = `{"date":"2026-12-21","tzid":"Europe/Oslo","sunrise":null,"sunset":null,"solar_noon":"2026-12-21T11:42:00+01:00","day_length":0,` +
		`"sun_status":"polar_night","civil_twilight_begin":"2026-12-21T09:31:00+01:00",` +
		`"civil_twilight_end":"2026-12-21T13:53:00+01:00"}`
	sunV2MidnightSun = `{"date":"2026-06-21","tzid":"Europe/Oslo","sunrise":null,"sunset":null,"solar_noon":"2026-06-21T12:46:00+02:00","day_length":86400,` +
		`"sun_status":"midnight_sun","civil_twilight_begin":null,"civil_twilight_end":null}`
	sunV2BadDate = `{"error":"invalid_date","message":"That is not a date the service can read."}`
)

// A normal day with exactly one event missing is shown as it is: near the
// start or end of the midnight sun or the polar night the sun can rise
// without setting on that date, or the reverse. Only a normal day with neither
// is refused (in TestSunAnswerWithoutStatusOrNoonFails).
func TestSunNormalDayWithOneEventMissing(t *testing.T) {
	for _, tc := range []struct{ body, sunrise, sunset string }{
		{`{"date":"2026-05-18","tzid":"Europe/Oslo","sunrise":"2026-05-18T01:58:00+02:00","sunset":null,"solar_noon":"2026-05-18T12:50:00+02:00","day_length":86100,"sun_status":"normal"}`,
			"2026-05-18T01:58:00+02:00", ""},
		{`{"date":"2026-07-27","tzid":"Europe/Oslo","sunrise":null,"sunset":"2026-07-27T00:05:00+02:00","solar_noon":"2026-07-27T12:52:00+02:00","day_length":86200,"sun_status":"normal"}`,
			"", "2026-07-27T00:05:00+02:00"},
	} {
		res, err := sunResult("Tromsø", http.StatusOK, []byte(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if !res.Success || res.Sunrise != tc.sunrise || res.Sunset != tc.sunset || res.SunStatus != "normal" {
			t.Errorf("%s: got %+v (success %v)", tc.body, res.SunTimes, res.Success)
		}
	}
}

func TestSunV2PolarDaysAreRead(t *testing.T) {
	cases := []struct {
		name string
		body string
		want SunTimes
	}{
		{"polar night", sunV2PolarNight, SunTimes{City: "Tromsø", Date: "2026-12-21", TimeZone: "Europe/Oslo", SolarNoon: "2026-12-21T11:42:00+01:00",
			SunStatus: "polar_night", CivilTwilightBegin: "2026-12-21T09:31:00+01:00", CivilTwilightEnd: "2026-12-21T13:53:00+01:00"}},
		{"midnight sun", sunV2MidnightSun, SunTimes{City: "Tromsø", Date: "2026-06-21", TimeZone: "Europe/Oslo", SolarNoon: "2026-06-21T12:46:00+02:00",
			DayLength: 86400, SunStatus: "midnight_sun"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := sunResult("Tromsø", http.StatusOK, []byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if !res.Success || res.SunTimes != tc.want || res.Attribution != SunAttribution {
				t.Errorf("got %+v (success %v, credit %q), want %+v", res.SunTimes, res.Success, res.Attribution, tc.want)
			}
		})
	}
}

// An event that does not happen is an empty string in JSON, under its usual
// key, and the answer names its sun status.
func TestSunTimesJSONKeys(t *testing.T) {
	res, err := sunResult("Tromsø", http.StatusOK, []byte(sunV2MidnightSun))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"sunrise", "sunset", "civil_twilight_begin", "civil_twilight_end"} {
		if v, ok := got[k]; !ok || v != "" {
			t.Errorf("%s = %v (present %v), want an empty string", k, v, ok)
		}
	}
	if got["sun_status"] != "midnight_sun" || got["day_length"] != 86400.0 {
		t.Errorf("JSON = %s", raw)
	}
}

// A 200 answer without a known sun status or without a solar noon is not a
// sun-times answer: it fails, never a success with empty times.
func TestSunAnswerWithoutStatusOrNoonFails(t *testing.T) {
	for _, body := range []string{
		`{"date":"2026-12-21","tzid":"Europe/Oslo","solar_noon":"2026-12-21T11:42:00+01:00","day_length":0}`,
		`{"date":"2026-12-21","tzid":"Europe/Oslo","solar_noon":"2026-12-21T11:42:00+01:00","sun_status":"eclipse"}`,
		`{"date":"2026-12-21","tzid":"Europe/Oslo","sunrise":null,"day_length":0,"sun_status":"polar_night"}`,
		// A normal day has a sunrise or a sunset.
		`{"date":"2026-12-21","tzid":"Europe/Oslo","sunrise":null,"sunset":null,"solar_noon":"2026-03-20T12:00:00+00:00","day_length":0,"sun_status":"normal"}`,
		// No date, or no time zone: the times could not be called local.
		`{"tzid":"Europe/Oslo","solar_noon":"2026-12-21T11:42:00+01:00","day_length":0,"sun_status":"polar_night"}`,
		`{"date":"2026-12-21","solar_noon":"2026-12-21T11:42:00+01:00","day_length":0,"sun_status":"polar_night"}`,
	} {
		res, err := sunResult("Tromsø", http.StatusOK, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if res.Success || res.Error == "" || res.Attribution != "" {
			t.Errorf("%s: got %+v, want a failure with no credit", body, res)
		}
	}
}

// A refused request names the service's own message, length-capped.
func TestSunBadRequestNamesTheMessage(t *testing.T) {
	res, err := sunResult("Tromsø", http.StatusBadRequest, []byte(sunV2BadDate))
	if err != nil {
		t.Fatal(err)
	}
	if res.Success || !strings.Contains(res.Error, "HTTP 400") || !strings.Contains(res.Error, "That is not a date the service can read.") {
		t.Errorf("error = %q", res.Error)
	}
	long := `{"error":"x","message":"` + strings.Repeat("a", 2000) + `"}`
	res, _ = sunResult("Tromsø", http.StatusBadRequest, []byte(long))
	if len(res.Error) > 400 {
		t.Errorf("error is %d bytes, want it capped", len(res.Error))
	}
	wide := `{"error":"x","message":"a` + strings.Repeat("ø", 300) + `"}` // "a" then two bytes each: the cap falls mid-character
	res, _ = sunResult("Tromsø", http.StatusBadRequest, []byte(wide))
	if !utf8.ValidString(res.Error) || len(res.Error) > 400 {
		t.Errorf("capped error is not whole characters or too long: %q", res.Error)
	}
	res, _ = sunResult("Tromsø", http.StatusBadGateway, []byte("<html>"))
	if res.Success || res.Error != "sunrise-sunset: HTTP 502" {
		t.Errorf("error = %q", res.Error)
	}
	// A control character in the message cannot reach the terminal.
	res, _ = sunResult("Tromsø", http.StatusBadRequest, []byte(`{"message":"bad\u001b[2Jdate\r\nnext"}`))
	if strings.ContainsAny(res.Error, "\x1b\r\n") || !strings.Contains(res.Error, "bad") || !strings.Contains(res.Error, "date") {
		t.Errorf("error = %q, want the control characters replaced", res.Error)
	}
}

// The request names no time zone, so the times come in the place's own time,
// and names the date only when one is given.
func TestSunTimesURL(t *testing.T) {
	u, err := url.Parse(sunTimesURL(69.6496, 18.956, "2026-12-21"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "https" || u.Host != "api.sunrise-sunset.org" || u.Path != "/v2" ||
		q.Get("lat") != "69.649600" || q.Get("lng") != "18.956000" || q.Has("tz") ||
		q.Get("date") != "2026-12-21" || q.Has("formatted") {
		t.Errorf("url = %s", u)
	}
	u, _ = url.Parse(sunTimesURL(60.17, 24.94, ""))
	if u.Query().Has("date") {
		t.Errorf("url without a date = %s", u)
	}
}
