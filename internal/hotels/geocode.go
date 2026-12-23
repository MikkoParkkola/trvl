// Package hotels provides hotel search and price lookup via Google's internal
// batchexecute API (rpcids AtySUc and yY52ce).
package hotels

import (
	"context"

	"github.com/MikkoParkkola/trvl/internal/nominatim"
	"github.com/MikkoParkkola/trvl/internal/providers"
)

// resolvedBounds returns the extent an earlier ResolveLocation found for the
// same query, or nil.
func resolvedBounds(query string) *providers.Bounds {
	if p, ok := nominatim.Cached(query); ok {
		return p.Bounds
	}
	return nil
}

// ResolveLocation converts a location name (e.g. "Helsinki") to lat/lon
// coordinates. The lookup, its cache and its request limit live in
// internal/nominatim, shared with every other package.
func ResolveLocation(ctx context.Context, query string) (lat, lon float64, err error) {
	p, err := nominatim.Lookup(ctx, query)
	if err != nil {
		return 0, 0, err
	}
	return p.Lat, p.Lon, nil
}
