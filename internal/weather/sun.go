package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/MikkoParkkola/trvl/internal/credits"
)

// SunTimes holds sunrise/sunset and twilight times for a city on a given day.
// All times are ISO-8601 in the city's own time, with its UTC offset. An event
// that does not happen that day (no sunrise in the polar night, no twilight in the
// midnight sun) is an empty string; SunStatus says which kind of day it is:
// normal, polar_night or midnight_sun.
//
// Data source: sunrise-sunset.org (free, no API key). Attribution required —
// callers MUST surface the "sunrise-sunset.org" credit in user-facing output.
type SunTimes struct {
	City               string `json:"city"`
	Date               string `json:"date"`      // the day in the city, YYYY-MM-DD
	TimeZone           string `json:"time_zone"` // e.g. Asia/Tokyo
	Sunrise            string `json:"sunrise"`   // "" when the sun does not rise
	Sunset             string `json:"sunset"`    // "" when the sun does not set
	SolarNoon          string `json:"solar_noon"`
	DayLength          int    `json:"day_length"`           // seconds; 86400 in the midnight sun
	CivilTwilightBegin string `json:"civil_twilight_begin"` // dawn; "" when there is none
	CivilTwilightEnd   string `json:"civil_twilight_end"`   // dusk; "" when there is none
	SunStatus          string `json:"sun_status"`           // normal, polar_night or midnight_sun
}

// SunTimesResult is the output of a sun-times lookup.
type SunTimesResult struct {
	Success bool   `json:"success"`
	City    string `json:"city"`
	SunTimes
	Attribution string `json:"attribution,omitempty"`
	Error       string `json:"error,omitempty"`
}

// SunAttribution is the credit line sunrise-sunset.org asks for next to its data.
var SunAttribution = credits.Line(credits.SunriseSunset)

// sunResponse is the v2 answer: flat, no wrapper and no status field; an
// event that does not happen is null, which decodes to "".
type sunResponse struct {
	Date               string `json:"date"`
	TimeZone           string `json:"tzid"`
	Sunrise            string `json:"sunrise"`
	Sunset             string `json:"sunset"`
	SolarNoon          string `json:"solar_noon"`
	DayLength          int    `json:"day_length"`
	SunStatus          string `json:"sun_status"`
	CivilTwilightBegin string `json:"civil_twilight_begin"`
	CivilTwilightEnd   string `json:"civil_twilight_end"`
}

// sunStatuses are the kinds of day v2 names.
var sunStatuses = map[string]bool{"normal": true, "polar_night": true, "midnight_sun": true}

// GetSunTimes fetches sunrise/sunset for a city on the given date (YYYY-MM-DD;
// empty = today) via sunrise-sunset.org (free, no API key). Attribution required.
func GetSunTimes(ctx context.Context, city, date string) (*SunTimesResult, error) {
	coord, err := geocodeCity(ctx, city)
	if err != nil {
		return &SunTimesResult{Success: false, City: city, Error: fmt.Sprintf("geocode: %v", err)}, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sunTimesURL(coord.lat, coord.lon, date), nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return &SunTimesResult{Success: false, City: city, Error: fmt.Sprintf("sunrise-sunset: %v", err)}, nil
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	if err != nil && resp.StatusCode != http.StatusOK {
		body = nil // the status still names the refusal; its message is optional
	} else if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return sunResult(city, resp.StatusCode, body)
}

// sunTimesURL is the v2 request for one place and day (date "" = today there).
// Without a tz the service answers in the place's own time and calendar day.
func sunTimesURL(lat, lon float64, date string) string {
	params := url.Values{
		"lat": {strconv.FormatFloat(lat, 'f', 6, 64)},
		"lng": {strconv.FormatFloat(lon, 'f', 6, 64)},
	}
	if date != "" {
		params.Set("date", date)
	}
	return "https://api.sunrise-sunset.org/v2?" + params.Encode()
}

// maxSunErrorMessage caps the service's own message in an error.
const maxSunErrorMessage = 200

// sunResult reads one answer: its HTTP status and body. A refused request
// (HTTP 400 for a bad date or place) names the service's message.
func sunResult(city string, status int, body []byte) (*SunTimesResult, error) {
	if status != http.StatusOK {
		msg := fmt.Sprintf("sunrise-sunset: HTTP %d", status)
		var refusal struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &refusal) == nil && strings.TrimSpace(refusal.Message) != "" {
			// The service's text goes to a terminal: no control characters.
			m := strings.TrimSpace(strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return ' '
				}
				return r
			}, refusal.Message))
			if len(m) > maxSunErrorMessage {
				m = m[:maxSunErrorMessage]
				for !utf8.ValidString(m) { // never end on half a character
					m = m[:len(m)-1]
				}
				m += "…"
			}
			msg += ": " + m
		}
		return &SunTimesResult{Success: false, City: city, Error: msg}, nil
	}
	return parseSunTimes(city, body)
}

// parseSunTimes decodes a v2 answer body. An answer without a known sun status,
// a solar noon, a date or a time zone is no sun-times answer (an old v1 body,
// say): it fails, never a success with empty times.
func parseSunTimes(city string, body []byte) (*SunTimesResult, error) {
	var raw sunResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode sun-times response: %w", err)
	}
	// A normal day may lack one of sunrise and sunset: near the start or end of
	// the midnight sun or the polar night the sun can rise without setting on
	// that date, or the reverse, and the missing one prints "none". A normal
	// day with neither is no answer.
	if !sunStatuses[raw.SunStatus] || raw.SolarNoon == "" || raw.Date == "" || raw.TimeZone == "" ||
		(raw.SunStatus == "normal" && raw.Sunrise == "" && raw.Sunset == "") {
		return &SunTimesResult{Success: false, City: city,
			Error: fmt.Sprintf("sunrise-sunset: unexpected answer (sun_status %q, solar_noon %q, date %q, tzid %q)",
				raw.SunStatus, raw.SolarNoon, raw.Date, raw.TimeZone)}, nil
	}
	return &SunTimesResult{
		Success:     true,
		City:        city,
		Attribution: SunAttribution,
		SunTimes: SunTimes{
			City:               city,
			Date:               raw.Date,
			TimeZone:           raw.TimeZone,
			Sunrise:            raw.Sunrise,
			Sunset:             raw.Sunset,
			SolarNoon:          raw.SolarNoon,
			DayLength:          raw.DayLength,
			CivilTwilightBegin: raw.CivilTwilightBegin,
			CivilTwilightEnd:   raw.CivilTwilightEnd,
			SunStatus:          raw.SunStatus,
		},
	}, nil
}
