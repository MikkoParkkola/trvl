// Package hotels provides hotel search and price lookup via Google's internal
// batchexecute API (rpcids AtySUc and yY52ce).
package hotels

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/nominatim"
	"github.com/MikkoParkkola/trvl/internal/providers"
)

// The Nominatim address and its request limit live in internal/nominatim.

// nominatimResult represents a single result from the Nominatim API.
type nominatimResult struct {
	Lat         string `json:"lat"`
	Lon         string `json:"lon"`
	DisplayName string `json:"display_name"`
	// BoundingBox is [south, north, west, east] as decimal strings.
	BoundingBox []string `json:"boundingbox"`
}

// geoCache stores resolved coordinates to avoid repeated Nominatim calls.
var geoCache = struct {
	sync.RWMutex
	entries map[string]geoEntry
}{entries: make(map[string]geoEntry)}

type geoEntry struct {
	lat, lon float64
	bounds   *providers.Bounds // the place's extent; nil when Nominatim gave none
}

// resolvedBounds returns the extent cached by an earlier ResolveLocation for
// the same query, or nil.
func resolvedBounds(query string) *providers.Bounds {
	geoCache.RLock()
	defer geoCache.RUnlock()
	return geoCache.entries[query].bounds
}

// ResolveLocation converts a location name (e.g. "Helsinki") to lat/lon
// coordinates using the Nominatim (OpenStreetMap) geocoding API.
//
// Results are cached in memory so repeated queries for the same location
// do not hit the external API.
func ResolveLocation(ctx context.Context, query string) (lat, lon float64, err error) {
	// Check cache first.
	geoCache.RLock()
	if entry, ok := geoCache.entries[query]; ok {
		geoCache.RUnlock()
		return entry.lat, entry.lon, nil
	}
	geoCache.RUnlock()

	entry, err := nominatimLookup(ctx, query)
	if err != nil {
		return 0, 0, err
	}
	geoCache.Lock()
	geoCache.entries[query] = entry
	geoCache.Unlock()
	return entry.lat, entry.lon, nil
}

// nominatimLookup performs the actual HTTP call to Nominatim.
//
// Coverage exclusion: HTTP call to external Nominatim API.
// Tested indirectly via destinations/info_test.go with URL override and
// hotels/search_extra_test.go with cache-based mock.
func nominatimLookup(ctx context.Context, query string) (geoEntry, error) {
	u, _ := url.Parse(nominatim.SearchURL())
	q := u.Query()
	q.Set("q", query)
	q.Set("format", "json")
	q.Set("limit", "1")
	u.RawQuery = q.Encode()
	if err := nominatim.Wait(ctx, u.String()); err != nil {
		return geoEntry{}, err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return geoEntry{}, fmt.Errorf("create nominatim request: %w", err)
	}
	// Nominatim requires a meaningful User-Agent per their usage policy.
	req.Header.Set("User-Agent", "trvl/1.0 (hotel search tool)")

	resp, err := client.Do(req)
	if err != nil {
		return geoEntry{}, fmt.Errorf("nominatim request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return geoEntry{}, fmt.Errorf("read nominatim response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return geoEntry{}, fmt.Errorf("nominatim returned status %d", resp.StatusCode)
	}
	return parseNominatim(body, query)
}

// parseNominatim reads the first hit's centre and, when present, its extent.
func parseNominatim(body []byte, query string) (geoEntry, error) {
	var hits []nominatimResult
	if err := json.Unmarshal(body, &hits); err != nil {
		return geoEntry{}, fmt.Errorf("parse nominatim response: %w", err)
	}
	if len(hits) == 0 {
		return geoEntry{}, fmt.Errorf("no geocoding results for %q", query)
	}
	first := hits[0]
	var e geoEntry
	if _, err := fmt.Sscanf(first.Lat, "%f", &e.lat); err != nil {
		return geoEntry{}, fmt.Errorf("parse latitude %q: %w", first.Lat, err)
	}
	if _, err := fmt.Sscanf(first.Lon, "%f", &e.lon); err != nil {
		return geoEntry{}, fmt.Errorf("parse longitude %q: %w", first.Lon, err)
	}
	if len(first.BoundingBox) == 4 {
		var v [4]float64
		ok := true
		for i, s := range first.BoundingBox {
			if _, err := fmt.Sscanf(s, "%f", &v[i]); err != nil {
				ok = false
			}
		}
		if ok {
			e.bounds = &providers.Bounds{South: v[0], North: v[1], West: v[2], East: v[3]}
		}
	}
	return e, nil
}
