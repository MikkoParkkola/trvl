package nominatim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/providers"
)

const (
	userAgent    = "trvl/1.0 (travel agent; github.com/MikkoParkkola/trvl)"
	maxBodyBytes = 1 << 20
)

// reply is the part of one Nominatim hit that trvl reads.
type reply struct {
	Lat         string            `json:"lat"`
	Lon         string            `json:"lon"`
	DisplayName string            `json:"display_name"`
	Address     map[string]string `json:"address"`
	BoundingBox []string          `json:"boundingbox"` // south, north, west, east
}

// fetch asks the configured server for one place, after waiting for its turn on the public server.
func fetch(ctx context.Context, base, query string) (Place, error) {
	apiURL := requestURL(base, url.Values{"q": {query}, "format": {"json"}, "limit": {"1"}, "addressdetails": {"1"}})
	if err := wait(ctx, apiURL); err != nil {
		return Place{}, fmt.Errorf("nominatim: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return Place{}, fmt.Errorf("create nominatim request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		// A transport error can name the request URL (query included) or a redirect's Location. The
		// configured address may hold a credential and the message reaches CLI and MCP output, so keep
		// only causes that carry no URL: cancellation, deadline, a refused destination, a dial failure.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		var dial *net.OpError
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !errors.As(err, &dial) {
			err = errors.New("the server could not be reached or answered badly")
		}
		return Place{}, fmt.Errorf("nominatim request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return Place{}, fmt.Errorf("read nominatim response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Place{}, fmt.Errorf("nominatim returned status %d", resp.StatusCode)
	}
	return parse(body, query)
}

// parse reads the first hit: its centre, country, name and, when present, its extent.
func parse(body []byte, query string) (Place, error) {
	var hits []reply
	if err := json.Unmarshal(body, &hits); err != nil {
		return Place{}, fmt.Errorf("parse nominatim response: %w", err)
	}
	if len(hits) == 0 {
		return Place{}, fmt.Errorf("no geocoding results for %q", query)
	}
	h := hits[0]
	lat, err := strconv.ParseFloat(strings.TrimSpace(h.Lat), 64)
	if err != nil {
		return Place{}, fmt.Errorf("parse latitude %q: %w", h.Lat, err)
	}
	lon, err := strconv.ParseFloat(strings.TrimSpace(h.Lon), 64)
	if err != nil {
		return Place{}, fmt.Errorf("parse longitude %q: %w", h.Lon, err)
	}
	p := Place{Lat: lat, Lon: lon, DisplayName: h.DisplayName, CountryCode: strings.ToUpper(h.Address["country_code"]), Address: h.Address}
	if len(h.BoundingBox) == 4 {
		var v [4]float64
		ok := true
		for i, s := range h.BoundingBox {
			if v[i], err = strconv.ParseFloat(strings.TrimSpace(s), 64); err != nil {
				ok = false
			}
		}
		if ok {
			p.Bounds = &providers.Bounds{South: v[0], North: v[1], West: v[2], East: v[3]}
		}
	}
	return p, nil
}
