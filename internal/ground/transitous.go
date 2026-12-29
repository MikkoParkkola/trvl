package ground

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"golang.org/x/time/rate"
)

// Transitous provides the MOTIS 2 API for pan-European public transit routing.
// API docs: https://transitous.org/api/
// OpenAPI: https://github.com/motis-project/motis/blob/master/openapi.yaml
const transitousEndpoint = "https://api.transitous.org/api/v1/plan"

// transitousLimiter enforces a conservative rate limit: 10 req/min.
// Transitous is a community-run service with limited resources. Two requests may
// go out together: an airport transfer looks up the station, then the trains.
var transitousLimiter = rate.NewLimiter(rate.Every(6*time.Second), 2)

// transitousClient is a dedicated HTTP client for Transitous API calls.
var transitousClient = newGuardedHTTPClient()

// transitousResponse is the top-level response from the MOTIS plan endpoint.
type transitousResponse struct {
	Itineraries []transitousItinerary `json:"itineraries"`
	From        transitousPlace       `json:"from"`
	To          transitousPlace       `json:"to"`
}

type transitousItinerary struct {
	Duration  int             `json:"duration"`  // seconds
	StartTime string          `json:"startTime"` // ISO 8601
	EndTime   string          `json:"endTime"`   // ISO 8601
	Transfers int             `json:"transfers"`
	Legs      []transitousLeg `json:"legs"`
}

type transitousLeg struct {
	Mode      string           `json:"mode"` // WALK, BUS, TRAM, SUBWAY, RAIL, REGIONAL_RAIL, etc.
	From      transitousPlace  `json:"from"`
	To        transitousPlace  `json:"to"`
	Duration  int              `json:"duration"` // seconds
	StartTime string           `json:"startTime"`
	EndTime   string           `json:"endTime"`
	Route     *transitousRoute `json:"route,omitempty"`
	TripId    string           `json:"tripId,omitempty"`
	HeadSign  string           `json:"headsign,omitempty"`
}

type transitousPlace struct {
	Name      string   `json:"name"`
	Tz        string   `json:"tz,omitempty"`
	Lat       *float64 `json:"lat"`
	Lon       *float64 `json:"lon"`
	StopID    string   `json:"stopId,omitempty"`
	Departure string   `json:"departure,omitempty"`
	Arrival   string   `json:"arrival,omitempty"`
}

type transitousRoute struct {
	ShortName string `json:"shortName,omitempty"`
	LongName  string `json:"longName,omitempty"`
	Agency    string `json:"agency,omitempty"`
	Mode      string `json:"mode,omitempty"`
}

// SearchTransitous searches Transitous (MOTIS 2) for transit connections
// between two coordinate pairs. date is YYYY-MM-DD (departure date), or an RFC
// 3339 time to search from.
func SearchTransitous(ctx context.Context, fromLat, fromLon, toLat, toLon float64, date string) ([]models.GroundRoute, error) {
	params := url.Values{
		"fromPlace":      {fmt.Sprintf("%.6f,%.6f", fromLat, fromLon)},
		"toPlace":        {fmt.Sprintf("%.6f,%.6f", toLat, toLon)},
		"time":           {transitousStart(date, fromLon, time.Now())},
		"numItineraries": {"5"},
		// A city-centre point reaches the main station by local transit, and
		// local feeds often end weeks before rail timetables; with MOTIS's
		// 15-minute default a search a month out found no itinerary at all.
		// An hour's walk at each end keeps the long-distance train reachable.
		"maxPreTransitTime":  {"3600"},
		"maxPostTransitTime": {"3600"},
	}

	apiURL := transitousEndpoint + "?" + params.Encode()

	if err := transitousLimiter.Wait(ctx); err != nil {
		return nil, fmt.Errorf("transitous rate limiter: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "trvl/1.0 (travel agent; github.com/MikkoParkkola/trvl)")

	slog.Debug("transitous search",
		"from", fmt.Sprintf("%.4f,%.4f", fromLat, fromLon),
		"to", fmt.Sprintf("%.4f,%.4f", toLat, toLon),
		"date", date)

	resp, err := transitousClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("transitous search: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("transitous search: HTTP %d: %s", resp.StatusCode, respBody)
	}

	var result transitousResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("transitous decode: %w", err)
	}

	var routes []models.GroundRoute
	for _, itin := range result.Itineraries {
		if isWalkOnly(itin) || hasFlight(itin) {
			continue
		}

		route := models.GroundRoute{
			Provider:  "transitous",
			Type:      classifyTransitousType(itin),
			Price:     0, // Transitous does not provide pricing
			Currency:  "",
			Duration:  itin.Duration / 60, // seconds to minutes
			Transfers: itin.Transfers,
			Departure: models.GroundStop{
				City: result.From.Name,
				Time: localTime(itin.StartTime, result.From.Tz),
			},
			Arrival: models.GroundStop{
				City: result.To.Name,
				Time: localTime(itin.EndTime, result.To.Tz),
			},
		}

		// Build legs from non-walk segments.
		for _, leg := range itin.Legs {
			if leg.Mode == "WALK" {
				continue
			}
			groundLeg := models.GroundLeg{
				Type:      motisModeTo(leg.Mode),
				Provider:  transitousLegProvider(leg),
				Departure: transitousStop(leg.From, leg.StartTime),
				Arrival:   transitousStop(leg.To, leg.EndTime),
				Duration:  leg.Duration / 60,
			}
			route.Legs = append(route.Legs, groundLeg)
		}

		// The summary names the first and last station, so it takes their
		// times too: the itinerary's own start and end include the walk to
		// and from the city point, up to an hour each way.
		if len(route.Legs) > 0 {
			first, last := route.Legs[0], route.Legs[len(route.Legs)-1]
			route.Departure.Station = first.Departure.Station
			route.Arrival.Station = last.Arrival.Station
			// Identity follows the station the summary names.
			route.Departure.ID, route.Departure.Provider = first.Departure.ID, first.Departure.Provider
			route.Departure.Lat, route.Departure.Lon = first.Departure.Lat, first.Departure.Lon
			route.Arrival.ID, route.Arrival.Provider = last.Arrival.ID, last.Arrival.Provider
			route.Arrival.Lat, route.Arrival.Lon = last.Arrival.Lat, last.Arrival.Lon
			dep, err1 := time.Parse(time.RFC3339, first.Departure.Time)
			arr, err2 := time.Parse(time.RFC3339, last.Arrival.Time)
			if err1 == nil && err2 == nil && !arr.Before(dep) {
				route.Departure.Time, route.Arrival.Time = first.Departure.Time, last.Arrival.Time
				route.Duration = int(arr.Sub(dep).Minutes())
			}
		}

		routes = append(routes, route)
	}

	return routes, nil
}

// transitousStop turns a MOTIS place into a ground stop. The id and coordinates
// are the ones the feed named; a place without them yields a stop without them.
func transitousStop(p transitousPlace, at string) models.GroundStop {
	stop := models.GroundStop{Station: p.Name, Time: localTime(at, p.Tz), ID: p.StopID}
	stop.Lat, stop.Lon = models.StopCoordinates(p.Lat, p.Lon)
	if stop.ID != "" {
		stop.Provider = "transitous"
	}
	return stop
}

// localTime writes a time of the service, which answers in UTC, as the clock at
// the stop shows it. Without a known zone the time stays as it came.
func localTime(at, zone string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil || zone == "" {
		return at
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return at
	}
	return t.In(loc).Format(time.RFC3339)
}

// transitousStart is when a search begins: the morning of the date at the place
// of departure, but not before now. A date that already names a time is kept.
// ponytail: the longitude gives the clock to within an hour or two, enough to
// pick a morning; look the zone up if a search must start at an exact time.
func transitousStart(date string, lon float64, now time.Time) string {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	start := day.Add(7*time.Hour - time.Duration(math.Round(lon/15))*time.Hour)
	if now.After(start) && now.Before(start.Add(17*time.Hour)) {
		start = now
	}
	return start.UTC().Format(time.RFC3339)
}

// hasFlight reports an itinerary that takes a plane. A search for trains and
// buses does not want to go from one end of a city to the other by way of
// another country.
func hasFlight(itin transitousItinerary) bool {
	return slices.ContainsFunc(itin.Legs, func(l transitousLeg) bool { return l.Mode == "AIRPLANE" })
}

// isWalkOnly returns true if all legs in the itinerary are walking.
func isWalkOnly(itin transitousItinerary) bool {
	for _, leg := range itin.Legs {
		if leg.Mode != "WALK" {
			return false
		}
	}
	return true
}

// classifyTransitousType determines the transport type from itinerary legs.
func classifyTransitousType(itin transitousItinerary) string {
	hasTrain := false
	hasBus := false
	hasTram := false

	for _, leg := range itin.Legs {
		switch leg.Mode {
		case "WALK":
			continue
		case "BUS", "COACH":
			hasBus = true
		case "TRAM", "CABLE_CAR", "GONDOLA", "FUNICULAR":
			hasTram = true
		default:
			// RAIL, REGIONAL_RAIL, SUBURBAN, SUBWAY, HIGHSPEED_RAIL, METRO, etc.
			hasTrain = true
		}
	}

	switch {
	case hasTrain && hasBus:
		return "mixed"
	case hasTrain:
		return "train"
	case hasTram:
		return "tram"
	case hasBus:
		return "bus"
	default:
		return "transit"
	}
}

// motisModeTo maps MOTIS mode strings to our simpler type vocabulary.
func motisModeTo(mode string) string {
	switch mode {
	case "BUS", "COACH":
		return "bus"
	case "TRAM", "CABLE_CAR", "GONDOLA", "FUNICULAR":
		return "tram"
	case "SUBWAY", "METRO":
		return "metro"
	default:
		return "train"
	}
}

// transitousLegProvider extracts the operator/agency from a leg.
func transitousLegProvider(leg transitousLeg) string {
	if leg.Route != nil && leg.Route.Agency != "" {
		return leg.Route.Agency
	}
	return "transitous"
}

// BuildTransitousURL constructs a query URL for the Transitous web interface.
func BuildTransitousURL(fromLat, fromLon, toLat, toLon float64) string {
	return fmt.Sprintf("https://transitous.org/?from=%.6f,%.6f&to=%.6f,%.6f",
		fromLat, fromLon, toLat, toLon)
}
