package ground

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// flixbusEnrichBudget bounds the whole station-coordinate lookup of one search,
// rate-limit waits included; routes come back with whatever was collected.
var flixbusEnrichBudget = 8 * time.Second

// flixbusStationItem is one entry of FlixBus's stations autocomplete: a JSON
// list of {id, name, address, location{lat,lon}, city{name}, country{code}}.
// The shape follows Traviorel trvl.py:66-92; TestLiveProbe_FlixBusStationCoordinates
// checks it against the live answer. The id arrives as a string or a number.
type flixbusStationItem struct {
	ID       json.RawMessage `json:"id"`
	Location *struct {
		Lat *float64 `json:"lat"`
		Lon *float64 `json:"lon"`
	} `json:"location"`
}

// flixbusStationCoords asks the stations autocomplete about each city name and
// returns the coordinates of every station it lists, keyed by station id. The
// search answer carries ids only, so this is the one source of station
// coordinates. It is optional: a failed query is logged and skipped, so a
// search never fails for want of coordinates, and a station the autocomplete
// does not list or lists without a location stays bare.
func flixbusStationCoords(ctx context.Context, cityNames map[string]string) map[string][2]float64 {
	coords := map[string][2]float64{}
	asked := map[string]bool{}
	for _, name := range cityNames {
		if name == "" || asked[name] {
			continue
		}
		asked[name] = true
		items, err := flixbusStationsFor(ctx, name)
		if err != nil {
			slog.Debug("flixbus station coordinates skipped", "city", name, "err", err)
			continue
		}
		for _, it := range items {
			id := flixbusStationID(it.ID)
			if id == "" || it.Location == nil || it.Location.Lat == nil || it.Location.Lon == nil {
				continue
			}
			coords[id] = [2]float64{*it.Location.Lat, *it.Location.Lon}
		}
	}
	return coords
}

// flixbusStationsFor lists the stations FlixBus's autocomplete matches to text.
func flixbusStationsFor(ctx context.Context, text string) ([]flixbusStationItem, error) {
	query := url.Values{}
	query.Set("q", text)
	query.Set("locale", "en")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, flixbusBaseURL+flixbusStations+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := rateLimitedDo(ctx, flixbusLimiter, req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var list []flixbusStationItem
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	return list, nil
}

// flixbusStationID reads a station id that is a JSON string or number.
func flixbusStationID(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}

// flixbusGroundStop builds a stop from a search answer's endpoint: the station id,
// its provider, and the coordinates when the stations lookup knew them.
func flixbusGroundStop(city, when, stationID string, coords map[string][2]float64) models.GroundStop {
	stop := models.GroundStop{City: city, Time: when, ID: stationID, Provider: flixbusStopProvider(stationID)}
	if c, ok := coords[stationID]; ok && stationID != "" {
		lat, lon := c[0], c[1]
		stop.Lat, stop.Lon = models.StopCoordinates(&lat, &lon)
	}
	return stop
}
