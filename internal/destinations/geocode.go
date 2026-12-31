// Package destinations provides travel intelligence: weather, country info,
// holidays, safety advisories, and currency exchange rates for any city.
//
// Country facts ship with trvl; the rest comes from free public APIs (no API keys required).
package destinations

import (
	"context"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/nominatim"
)

// GeoResult holds the geocoding result with country code for downstream APIs.
type GeoResult struct {
	Lat         float64
	Lon         float64
	DisplayName string
	CountryCode string // ISO 3166-1 alpha-2 (uppercase)
	Locality    string
}

// Geocode resolves a location name to coordinates and a country code. The lookup, its cache and its
// request limit live in internal/nominatim.
func Geocode(ctx context.Context, query string) (GeoResult, error) {
	p, err := nominatim.Lookup(ctx, query)
	if err != nil {
		return GeoResult{}, err
	}
	return GeoResult{
		Lat:         p.Lat,
		Lon:         p.Lon,
		DisplayName: p.DisplayName,
		CountryCode: p.CountryCode,
		Locality:    extractLocality(p.Address),
	}, nil
}

func extractLocality(address map[string]string) string {
	for _, key := range []string{"city", "town", "village", "municipality", "county", "state_district", "state"} {
		if value := strings.TrimSpace(address[key]); value != "" {
			return value
		}
	}
	return ""
}
