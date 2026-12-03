package ground

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// transport.opendata.ch: keyless Swiss public-transport timetable API
// (robots.txt "Allow: /"). It carries no fares; the ÖBB shop prices the same
// trains, and ResolveGroundSources folds the two rows into one priced route.
const swissTransportBase = "https://transport.opendata.ch/v1/"

var swissTransportLimiter = newProviderLimiter(2 * time.Second)

var swissTransportClient = &http.Client{Timeout: 30 * time.Second}

type swissTransportResponse struct {
	Connections []struct {
		From      swissTransportStop `json:"from"`
		To        swissTransportStop `json:"to"`
		Duration  string             `json:"duration"` // "00d02:51:00"
		Transfers int                `json:"transfers"`
		Sections  []struct {
			Journey *struct {
				Category string `json:"category"`
				Name     string `json:"name"` // train number, zero-padded: "000512"
			} `json:"journey"`
			Walk      *struct{}          `json:"walk"`
			Departure swissTransportStop `json:"departure"`
			Arrival   swissTransportStop `json:"arrival"`
		} `json:"sections"`
	} `json:"connections"`
}

type swissTransportStop struct {
	Station struct {
		Name string `json:"name"`
	} `json:"station"`
	Departure string `json:"departure"`
	Arrival   string `json:"arrival"`
}

// swissStationID returns the UIC number of a Swiss city in the ÖBB station
// table. Querying by number keeps station names identical to the ÖBB rows.
func swissStationID(city string) (string, bool) {
	st, ok := LookupOebbStation(city)
	if !ok || !strings.HasPrefix(st.ExtID, "85") {
		return "", false
	}
	return st.ExtID, true
}

// HasSwissTransportRoute reports whether either endpoint is a known Swiss station.
// ponytail: static gate, so trips between two towns outside the table are not
// launched (Transitous still answers them); add a country-aware geocode if needed.
func HasSwissTransportRoute(from, to string) bool {
	_, fromSwiss := swissStationID(from)
	_, toSwiss := swissStationID(to)
	return fromSwiss || toSwiss
}

// swissTransportGet fetches one API path and returns the body of a 200 reply.
func swissTransportGet(ctx context.Context, path string, q url.Values) ([]byte, error) {
	if werr := swissTransportLimiter.Wait(ctx); werr != nil {
		return nil, fmt.Errorf("swiss_transport rate limiter: %w", werr)
	}
	req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, swissTransportBase+path+"?"+q.Encode(), nil)
	if rerr != nil {
		return nil, rerr
	}
	// snalltagetUserAgent is the shared trvl identity string.
	req.Header = http.Header{"Accept": {"application/json"}, "User-Agent": {snalltagetUserAgent}}
	resp, derr := swissTransportClient.Do(req)
	if derr != nil {
		return nil, fmt.Errorf("swiss_transport %s: %w", path, derr)
	}
	defer func() { _ = resp.Body.Close() }()
	body, berr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	switch {
	case berr != nil:
		return nil, fmt.Errorf("swiss_transport %s read: %w", path, berr)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("swiss_transport %s: HTTP %d: %.200s", path, resp.StatusCode, body)
	}
	return body, nil
}

// SearchSwissTransport returns Swiss timetable connections (unpriced) when at
// least one endpoint is a known Swiss station; the other endpoint may be any
// name the API resolves.
func SearchSwissTransport(ctx context.Context, from, to, date string) ([]models.GroundRoute, error) {
	fromArg, fromSwiss := swissStationID(from)
	toArg, toSwiss := swissStationID(to)
	if !fromSwiss && !toSwiss {
		return nil, fmt.Errorf("swiss_transport: %s→%s has no Swiss endpoint: %w", from, to, models.ErrNotApplicable)
	}
	if !fromSwiss {
		fromArg = from
	}
	if !toSwiss {
		toArg = to
	}
	body, err := swissTransportGet(ctx, "connections", url.Values{
		"from": {fromArg}, "to": {toArg}, "date": {date}, "time": {"08:00"}, "limit": {"8"},
	})
	if err != nil {
		return nil, err
	}
	return parseSwissTransportConnections(body, from, to)
}

func parseSwissTransportConnections(body []byte, from, to string) ([]models.GroundRoute, error) {
	var res swissTransportResponse
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("swiss_transport decode: %w", err)
	}
	var routes []models.GroundRoute
	for _, c := range res.Connections {
		start, end := oebbShopParseTime(c.From.Departure), oebbShopParseTime(c.To.Arrival)
		route := models.GroundRoute{
			Provider:  "swiss_transport",
			Duration:  swissTransportDuration(c.Duration, start, end),
			Transfers: c.Transfers,
			Departure: models.GroundStop{City: from, Station: c.From.Station.Name, Time: start},
			Arrival:   models.GroundStop{City: to, Station: c.To.Station.Name, Time: end},
		}
		for _, sec := range c.Sections {
			var leg models.GroundLeg
			leg.Departure.Station, leg.Departure.Time = sec.Departure.Station.Name, oebbShopParseTime(sec.Departure.Departure)
			leg.Arrival.Station, leg.Arrival.Time = sec.Arrival.Station.Name, oebbShopParseTime(sec.Arrival.Arrival)
			switch {
			case sec.Journey != nil:
				leg.Type = swissTransportLegType(sec.Journey.Category)
				leg.Provider = strings.TrimSpace(sec.Journey.Category + " " + strings.TrimLeft(sec.Journey.Name, "0"))
			case sec.Walk != nil && leg.Departure.Station != leg.Arrival.Station:
				// Walking between two stations is part of the trip; a
				// same-station walk is only platform time.
				leg.Type, leg.Provider = "walk", "walk"
			default:
				continue
			}
			leg.Duration = computeDurationMinutes(leg.Departure.Time, leg.Arrival.Time)
			route.Legs = append(route.Legs, leg)
		}
		route.Type = swissTransportRouteType(route.Legs)
		if route.Type == "" {
			continue // nothing ridden: a walk-only answer is not a connection
		}
		routes = append(routes, route)
	}
	return routes, nil
}

// swissTransportLegType maps HAFAS categories; anything not listed is rail.
func swissTransportLegType(category string) string {
	switch strings.ToUpper(category) {
	case "B", "BUS", "NFB", "KB", "EXB", "BN":
		return "bus"
	case "T", "TRAM", "NFT", "M", "PB", "GB", "SL", "FUN", "CC":
		return "tram"
	case "BAT", "FAE", "KAT":
		return "ferry"
	default:
		return "train"
	}
}

// swissTransportRouteType follows classifyTransitousType: rail with a bus leg
// is mixed, rail with trams or boats stays train; "" when nothing is ridden.
func swissTransportRouteType(legs []models.GroundLeg) string {
	seen := map[string]bool{}
	for _, l := range legs {
		if l.Type != "walk" {
			seen[l.Type] = true
		}
	}
	switch {
	case seen["train"] && seen["bus"]:
		return "mixed"
	case seen["train"]:
		return "train"
	case len(seen) == 1:
		for mode := range seen {
			return mode
		}
	case len(seen) > 1:
		return "mixed"
	}
	return ""
}

// swissTransportDuration parses "00d02:51:00", falling back to the times.
func swissTransportDuration(s, start, end string) int {
	days, clock, ok := strings.Cut(s, "d")
	parts := strings.Split(clock, ":")
	if ok && len(parts) == 3 {
		d, errD := strconv.Atoi(days)
		h, errH := strconv.Atoi(parts[0])
		m, errM := strconv.Atoi(parts[1])
		if errD == nil && errH == nil && errM == nil {
			return d*24*60 + h*60 + m
		}
	}
	return computeDurationMinutes(start, end)
}

// lookupSwissStationName returns the transport.opendata.ch name for a UIC id;
// the live table test uses it to catch drift in the ÖBB station table.
func lookupSwissStationName(ctx context.Context, id string) (string, error) {
	body, err := swissTransportGet(ctx, "stationboard", url.Values{"id": {id}, "limit": {"1"}})
	if err != nil {
		return "", err
	}
	var res struct {
		Station struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"station"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return "", err
	}
	if res.Station.ID != id {
		return "", fmt.Errorf("transport.opendata.ch has no station %s", id)
	}
	return res.Station.Name, nil
}
