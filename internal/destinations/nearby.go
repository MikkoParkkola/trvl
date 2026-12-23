package destinations

import (
	"context"
	"os"
	"sync"

	"github.com/MikkoParkkola/trvl/internal/credits"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// NearbyResult aggregates POI data from multiple sources.
type NearbyResult struct {
	POIs        []models.NearbyPOI  `json:"pois"`
	RatedPlaces []models.RatedPlace `json:"rated_places,omitempty"`
	Attractions []models.Attraction `json:"attractions,omitempty"`
	// Attribution names the data source whose terms ask for a credit line.
	Attribution string `json:"attribution,omitempty"`
}

// nearbyCredits returns the credit line for the POI sources that answered.
// Geoapify results are OpenStreetMap data, so either source brings OSM's line.
// Geoapify's terms make its credit mandatory but give no wording, so the line
// is plain words of our own, joined after OSM's.
func nearbyCredits(osm, geoapify bool) string {
	switch {
	case geoapify:
		return credits.Lines(credits.OpenStreetMap, credits.Geoapify)
	case osm:
		return credits.Lines(credits.OpenStreetMap)
	}
	return ""
}

// GetNearbyPlaces aggregates POI data from OSM, Foursquare, Geoapify, and OpenTripMap.
// Always uses OSM Overpass (free). Optional sources enrich results if API keys are set.
func GetNearbyPlaces(ctx context.Context, lat, lon float64, radiusMeters int, category string) (*NearbyResult, error) {
	if radiusMeters <= 0 {
		radiusMeters = 500
	}

	result := &NearbyResult{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var usedOSM, usedGeoapify bool

	// Always: OSM Overpass for basic POIs.
	wg.Add(1)
	go func() {
		defer wg.Done()
		pois, err := GetNearbyPOIs(ctx, lat, lon, radiusMeters, category)
		if err != nil {
			return
		}
		mu.Lock()
		// Geoapify may have answered first: keep its POIs, OSM ones first.
		result.POIs = deduplicatePOIs(pois, result.POIs)
		usedOSM = len(pois) > 0
		mu.Unlock()
	}()

	// Rated places: Foursquare if API key is set, otherwise Google Maps (zero keys).
	wg.Add(1)
	go func() {
		defer wg.Done()
		if os.Getenv("FOURSQUARE_API_KEY") != "" {
			places, err := GetRatedPlaces(ctx, lat, lon, category, 10)
			if err != nil || places == nil {
				return
			}
			mu.Lock()
			result.RatedPlaces = places
			mu.Unlock()
		} else {
			query := category
			if query == "all" || query == "" {
				query = "restaurants"
			}
			places, err := SearchGoogleMapsPlaces(ctx, lat, lon, query, 10)
			if err != nil || places == nil {
				return
			}
			mu.Lock()
			result.RatedPlaces = places
			mu.Unlock()
		}
	}()

	// Optional: Geoapify for walkable POIs (enrich OSM results).
	wg.Add(1)
	go func() {
		defer wg.Done()
		pois, err := GetWalkablePOIs(ctx, lat, lon, radiusMeters/80, category) // approx minutes from meters
		if err != nil || pois == nil {
			return
		}
		mu.Lock()
		// Merge Geoapify POIs that aren't duplicates of OSM results.
		result.POIs = deduplicatePOIs(result.POIs, pois)
		usedGeoapify = len(pois) > 0
		mu.Unlock()
	}()

	// Optional: OpenTripMap for tourist attractions.
	if category == "all" || category == "attraction" || category == "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			attractions, err := GetAttractions(ctx, lat, lon, radiusMeters)
			if err != nil || attractions == nil {
				return
			}
			mu.Lock()
			result.Attractions = attractions
			mu.Unlock()
		}()
	}

	wg.Wait()

	result.Attribution = nearbyCredits(usedOSM, usedGeoapify)
	return result, nil
}

// deduplicatePOIs merges new POIs into existing ones, skipping duplicates
// within 50 meters of an existing POI.
func deduplicatePOIs(existing, incoming []models.NearbyPOI) []models.NearbyPOI {
	merged := make([]models.NearbyPOI, len(existing))
	copy(merged, existing)

	for _, poi := range incoming {
		isDuplicate := false
		for _, e := range merged {
			dist := haversineMeters(e.Lat, e.Lon, poi.Lat, poi.Lon)
			if dist < 50 {
				isDuplicate = true
				break
			}
		}
		if !isDuplicate {
			merged = append(merged, poi)
		}
	}

	return merged
}

// ProximityMatch checks if two points are within the given distance in meters.
func ProximityMatch(lat1, lon1, lat2, lon2 float64, thresholdMeters int) bool {
	dist := haversineMeters(lat1, lon1, lat2, lon2)
	return dist <= thresholdMeters
}
