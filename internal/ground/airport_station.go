package ground

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/MikkoParkkola/trvl/internal/models"
)

const transitousStopsEndpoint = "https://api.transitous.org/api/v1/map/stops"

const (
	stationSearchKm = 3.0 // how far a station of the airport may lie from its middle
	stationWalkKm   = 1.0 // up to here a station counts whatever its name is
)

// AirportStop is where public transport leaves an airport. Station is empty, and
// Lat and Lon are zero, when only the airport's time zone is known.
type AirportStop struct {
	Station  string
	Lat, Lon float64
	Zone     *time.Location
}

type transitousMapStop struct {
	Name  string   `json:"name"`
	Lat   float64  `json:"lat"`
	Lon   float64  `json:"lon"`
	Tz    string   `json:"tz"`
	Modes []string `json:"modes"`
}

// AirportStation finds the train, metro or tram station of an airport. An
// airport's own coordinates are the middle of its runways, from where the
// station is often out of walking reach.
func AirportStation(ctx context.Context, airport models.Airport) (AirportStop, error) {
	dLat := stationSearchKm / 111
	dLon := dLat / math.Max(math.Cos(airport.Latitude*math.Pi/180), 0.1)
	params := url.Values{
		"min": {fmt.Sprintf("%.5f,%.5f", airport.Latitude-dLat, airport.Longitude-dLon)},
		"max": {fmt.Sprintf("%.5f,%.5f", airport.Latitude+dLat, airport.Longitude+dLon)},
	}
	if err := transitousLimiter.Wait(ctx); err != nil {
		return AirportStop{}, fmt.Errorf("transitous rate limiter: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, transitousStopsEndpoint+"?"+params.Encode(), nil)
	if err != nil {
		return AirportStop{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "trvl/1.0 (travel agent; github.com/MikkoParkkola/trvl)")
	resp, err := transitousClient.Do(req)
	if err != nil {
		return AirportStop{}, fmt.Errorf("transitous stops: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return AirportStop{}, fmt.Errorf("transitous stops: HTTP %d", resp.StatusCode)
	}
	var stops []transitousMapStop
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&stops); err != nil {
		return AirportStop{}, fmt.Errorf("transitous stops decode: %w", err)
	}
	return pickAirportStation(airport, stops)
}

// pickAirportStation takes the nearest station that is named after the airport,
// or else one close enough to be meant for it.
func pickAirportStation(airport models.Airport, stops []transitousMapStop) (AirportStop, error) {
	var best AirportStop
	bestNamed, bestKm := false, math.Inf(1)
	for _, s := range stops {
		zone, err := time.LoadLocation(s.Tz)
		if err != nil || s.Tz == "" {
			continue
		}
		if best.Zone == nil {
			best.Zone = zone
		}
		if !slices.ContainsFunc(s.Modes, isRailMode) {
			continue
		}
		named, km := namesAirport(s.Name, airport), airport.KmFrom(s.Lat, s.Lon)
		if !named && km > stationWalkKm {
			continue
		}
		if best.Station == "" || (named && !bestNamed) || (named == bestNamed && km < bestKm) {
			best = AirportStop{Station: s.Name, Lat: s.Lat, Lon: s.Lon, Zone: zone}
			bestNamed, bestKm = named, km
		}
	}
	if best.Zone == nil {
		return AirportStop{}, fmt.Errorf("no public transport stop found near %s", airport.Code)
	}
	return best, nil
}

func isRailMode(mode string) bool {
	switch mode {
	case "RAIL", "HIGHSPEED_RAIL", "LONG_DISTANCE", "NIGHT_RAIL", "REGIONAL_RAIL", "REGIONAL_FAST_RAIL",
		"SUBURBAN", "METRO", "SUBWAY", "TRAM":
		return true
	}
	return false
}

// airportWords are parts of the word for an airport in station names.
var airportWords = []string{
	"airport", "aero", "aéro", "αερο", "flughafen", "lufthavn", "lufthamn", "flygplats", "lento",
	"luchthaven", "lotnisko", "letišt", "repülőt", "havaliman", "havaalan", "аэропорт", "аеропорт",
	"空港", "机场", "機場", "공항", "terminal",
}

// namesAirport reports whether a station's name holds a word for airport or the
// airport's code. Its own name is no guide: Parco Leonardo is a shopping centre
// near Rome's Leonardo da Vinci airport.
func namesAirport(station string, airport models.Airport) bool {
	name := strings.ToLower(station)
	return slices.ContainsFunc(airportWords, func(w string) bool { return strings.Contains(name, w) }) ||
		slices.Contains(strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) }), strings.ToLower(airport.Code))
}
