package destinations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// --- EnrichHotelFromOSM (0% -> covered via httptest) ---

func TestEnrichHotelFromOSM_Match(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := overpassResponse{
			Elements: []overpassElement{
				{
					Type: "node",
					ID:   100,
					Lat:  41.385,
					Lon:  2.173,
					Tags: map[string]string{
						"name":       "Grand Hotel Barcelona",
						"tourism":    "hotel",
						"stars":      "4",
						"website":    "https://grandhotel.example.com",
						"wheelchair": "yes",
						"phone":      "+34 555 1234",
						"operator":   "Grand Hotels Inc",
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	origURL := setTestOverpassURL(server.URL)
	clearAllCaches()
	defer setTestOverpassURL(origURL)

	ctx := context.Background()
	enrich := EnrichHotelFromOSM(ctx, "Grand Hotel Barcelona", 41.385, 2.173)
	if enrich == nil {
		t.Fatal("expected enrichment, got nil")
	}
	if enrich.Stars != 4 {
		t.Errorf("Stars = %d, want 4", enrich.Stars)
	}
	if enrich.Website != "https://grandhotel.example.com" {
		t.Errorf("Website = %q", enrich.Website)
	}
	if enrich.Wheelchair != "yes" {
		t.Errorf("Wheelchair = %q", enrich.Wheelchair)
	}
	if enrich.Phone != "+34 555 1234" {
		t.Errorf("Phone = %q", enrich.Phone)
	}
	if enrich.Operator != "Grand Hotels Inc" {
		t.Errorf("Operator = %q", enrich.Operator)
	}
}

func TestEnrichHotelFromOSM_ContactFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := overpassResponse{
			Elements: []overpassElement{
				{
					Type: "node",
					ID:   101,
					Lat:  41.385,
					Lon:  2.173,
					Tags: map[string]string{
						"name":            "Test Hotel",
						"tourism":         "hotel",
						"contact:website": "https://test.example.com",
						"contact:phone":   "+34 555 9999",
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	origURL := setTestOverpassURL(server.URL)
	clearAllCaches()
	defer setTestOverpassURL(origURL)

	ctx := context.Background()
	enrich := EnrichHotelFromOSM(ctx, "Test Hotel", 41.385, 2.173)
	if enrich == nil {
		t.Fatal("expected enrichment, got nil")
	}
	if enrich.Website != "https://test.example.com" {
		t.Errorf("Website = %q, want contact:website fallback", enrich.Website)
	}
	if enrich.Phone != "+34 555 9999" {
		t.Errorf("Phone = %q, want contact:phone fallback", enrich.Phone)
	}
}

func TestEnrichHotelFromOSM_EmptyName(t *testing.T) {
	result := EnrichHotelFromOSM(context.Background(), "", 41.385, 2.173)
	if result != nil {
		t.Error("expected nil for empty hotel name")
	}
}

func TestEnrichHotelFromOSM_ZeroCoords(t *testing.T) {
	result := EnrichHotelFromOSM(context.Background(), "Hotel", 0, 0)
	if result != nil {
		t.Error("expected nil for zero coordinates")
	}
}

func TestEnrichHotelFromOSM_NoMatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := overpassResponse{
			Elements: []overpassElement{
				{
					Type: "node",
					ID:   102,
					Lat:  41.385,
					Lon:  2.173,
					Tags: map[string]string{
						"name":    "Completely Different Place",
						"tourism": "hotel",
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	origURL := setTestOverpassURL(server.URL)
	clearAllCaches()
	defer setTestOverpassURL(origURL)

	ctx := context.Background()
	enrich := EnrichHotelFromOSM(ctx, "Nonexistent Hotel Unique", 41.385, 2.173)
	if enrich != nil {
		t.Error("expected nil for no name match")
	}
}

func TestEnrichHotelFromOSM_NoElements(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(overpassResponse{})
	}))
	defer server.Close()

	origURL := setTestOverpassURL(server.URL)
	clearAllCaches()
	defer setTestOverpassURL(origURL)

	ctx := context.Background()
	enrich := EnrichHotelFromOSM(ctx, "Any Hotel", 41.385, 2.173)
	if enrich != nil {
		t.Error("expected nil when no elements returned")
	}
}

func TestEnrichHotelFromOSM_ServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	origURL := setTestOverpassURL(server.URL)
	clearAllCaches()
	defer setTestOverpassURL(origURL)

	ctx := context.Background()
	enrich := EnrichHotelFromOSM(ctx, "Any Hotel", 41.385, 2.173)
	if enrich != nil {
		t.Error("expected nil on server error")
	}
}

func TestEnrichHotelFromOSM_StarsVariants(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := overpassResponse{
			Elements: []overpassElement{
				{
					Type: "node",
					ID:   103,
					Lat:  41.385,
					Lon:  2.173,
					Tags: map[string]string{
						"name":    "Star Hotel Test",
						"tourism": "hotel",
						"stars":   "5S", // common variant with suffix
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	origURL := setTestOverpassURL(server.URL)
	clearAllCaches()
	defer setTestOverpassURL(origURL)

	ctx := context.Background()
	enrich := EnrichHotelFromOSM(ctx, "Star Hotel Test", 41.385, 2.173)
	if enrich == nil {
		t.Fatal("expected enrichment")
	}
	if enrich.Stars != 5 {
		t.Errorf("Stars = %d, want 5 (parsed from '5S')", enrich.Stars)
	}
}

// --- GetNearbyPlaces (0% -> covered via httptest) ---

func TestGetNearbyPlaces_DefaultRadius(t *testing.T) {
	// A developer's own provider keys must not route this test to live APIs.
	for _, k := range []string{"FOURSQUARE_API_KEY", "GEOAPIFY_API_KEY", "OPENTRIPMAP_API_KEY", "TICKETMASTER_API_KEY"} {
		t.Setenv(k, "")
	}
	// OSM server.
	osmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := overpassResponse{
			Elements: []overpassElement{
				{Type: "node", ID: 1, Lat: 41.381, Lon: 2.172,
					Tags: map[string]string{"name": "Test POI", "amenity": "cafe"}},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer osmServer.Close()

	origOverpass := setTestOverpassURL(osmServer.URL)
	clearAllCaches()
	defer func() {
		setTestOverpassURL(origOverpass)
	}()

	ctx := context.Background()
	result, err := GetNearbyPlaces(ctx, 41.38, 2.17, 0, "cafe")
	if err != nil {
		t.Fatalf("GetNearbyPlaces: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.POIs) != 1 {
		t.Errorf("expected 1 POI, got %d", len(result.POIs))
	}
}

// --- parseOverpassElements edge cases ---

func TestParseOverpassElements_WayWithCenter(t *testing.T) {
	elements := []overpassElement{
		{
			Type:   "way",
			ID:     999,
			Lat:    0, // node lat is 0 for ways
			Lon:    0,
			Center: &overpassCenter{Lat: 41.385, Lon: 2.173},
			Tags:   map[string]string{"name": "Way Place", "tourism": "museum"},
		},
	}
	pois := parseOverpassElements(elements, 41.38, 2.17, "museum")
	if len(pois) != 1 {
		t.Fatalf("expected 1 POI from way with center, got %d", len(pois))
	}
	if pois[0].Name != "Way Place" {
		t.Errorf("Name = %q", pois[0].Name)
	}
	if pois[0].Type != "museum" {
		t.Errorf("Type = %q, want museum", pois[0].Type)
	}
}

func TestParseOverpassElements_SkipsZeroCoords(t *testing.T) {
	elements := []overpassElement{
		{
			Type: "node",
			ID:   1,
			Lat:  0,
			Lon:  0,
			Tags: map[string]string{"name": "Zero Coords", "amenity": "cafe"},
		},
	}
	pois := parseOverpassElements(elements, 41.38, 2.17, "cafe")
	if len(pois) != 0 {
		t.Errorf("expected 0 POIs for zero coords, got %d", len(pois))
	}
}

func TestParseOverpassElements_NilTags(t *testing.T) {
	elements := []overpassElement{
		{Type: "node", ID: 1, Lat: 41.385, Lon: 2.173},
	}
	pois := parseOverpassElements(elements, 41.38, 2.17, "all")
	if len(pois) != 0 {
		t.Errorf("expected 0 POIs for nil tags, got %d", len(pois))
	}
}

func TestParseOverpassElements_FallbackCategory(t *testing.T) {
	elements := []overpassElement{
		{
			Type: "node",
			ID:   1,
			Lat:  41.385,
			Lon:  2.173,
			Tags: map[string]string{"name": "Generic Place"},
		},
	}
	pois := parseOverpassElements(elements, 41.38, 2.17, "restaurant")
	if len(pois) != 1 {
		t.Fatalf("expected 1 POI, got %d", len(pois))
	}
	// No amenity or tourism tag -> falls back to category parameter.
	if pois[0].Type != "restaurant" {
		t.Errorf("Type = %q, want fallback to 'restaurant'", pois[0].Type)
	}
}

// --- buildOverpassQuery unknown category ---

func TestBuildOverpassQuery_UnknownCategory(t *testing.T) {
	q := buildOverpassQuery(41.38, 2.17, 500, "injection_attempt")
	// Unknown category should fall back to safe generic query.
	if q == "" {
		t.Error("query should not be empty")
	}
	// Should NOT contain the injection attempt.
	for i := 0; i <= len(q)-len("injection_attempt"); i++ {
		if q[i:i+len("injection_attempt")] == "injection_attempt" {
			t.Error("unknown category should not be interpolated into query")
		}
	}
}

func TestBuildOverpassQuery_Empty(t *testing.T) {
	q := buildOverpassQuery(41.38, 2.17, 500, "")
	// Empty string treated like "all".
	if q == "" {
		t.Error("query should not be empty")
	}
}

func cov2TestNow() time.Time { return time.Now() }

// unused reference to keep the import used
var _ = cov2TestNow
