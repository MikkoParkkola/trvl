package ground

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"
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

// flixbusGroundStop builds a stop from a search answer's endpoint: the station
// id and whose id it is. Coordinates are added later, if the lookup finds them.
func flixbusGroundStop(city, when, stationID string) models.GroundStop {
	return models.GroundStop{City: city, Time: when, ID: stationID, Provider: flixbusStopProvider(stationID)}
}

// flixbusAddStationCoordinates puts coordinates on the stops of the routes it
// is given. The search answer carries station ids only, so the stations
// autocomplete is the one source. It is asked about the given city names (the
// search answer names no city, so the caller supplies the two it searched), one
// query each, in turn, inside flixbusEnrichBudget, and only when some stop has a
// station id. It is optional: a failed or late query is logged and skipped, so a
// search never fails for want of coordinates, and a station that is not listed,
// or is listed without both coordinates, stays bare.
func flixbusAddStationCoordinates(ctx context.Context, routes []models.GroundRoute, cityNames []string) {
	haveID := false
	forEachStop(routes, func(s *models.GroundStop) { haveID = haveID || s.ID != "" })
	if !haveID {
		return
	}
	seen := map[string]bool{}
	var names []string
	for _, name := range cityNames {
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)

	ctx, cancel := context.WithTimeout(ctx, flixbusEnrichBudget)
	defer cancel()
	coords := map[string][2]float64{}
	for _, name := range names {
		items, err := flixbusStationsFor(ctx, name)
		if err != nil {
			slog.Debug("flixbus station coordinates skipped", "city", name, "err", logredact.Err(err))
			if ctx.Err() != nil {
				break
			}
			continue
		}
		for _, it := range items {
			id := flixbusStationID(it.ID)
			if id != "" && it.Location != nil && it.Location.Lat != nil && it.Location.Lon != nil {
				coords[id] = [2]float64{*it.Location.Lat, *it.Location.Lon}
			}
		}
	}
	forEachStop(routes, func(s *models.GroundStop) {
		if c, ok := coords[s.ID]; ok && s.ID != "" {
			lat, lon := c[0], c[1]
			s.Lat, s.Lon = models.StopCoordinates(&lat, &lon)
		}
	})
}

// forEachStop visits the departure and arrival of every route and of every leg.
func forEachStop(routes []models.GroundRoute, visit func(*models.GroundStop)) {
	for i := range routes {
		visit(&routes[i].Departure)
		visit(&routes[i].Arrival)
		for j := range routes[i].Legs {
			visit(&routes[i].Legs[j].Departure)
			visit(&routes[i].Legs[j].Arrival)
		}
	}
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
