package hotels

import "testing"

func TestParseNominatimKeepsBoundingBox(t *testing.T) {
	body := []byte(`[{"lat":"38.7077507","lon":"-9.1365919","display_name":"Lisboa, Portugal",
		"boundingbox":["38.6913994","38.7967584","-9.2298356","-9.0863328"]}]`)
	got, err := parseNominatim(body, "Lisbon")
	if err != nil {
		t.Fatal(err)
	}
	if got.lat != 38.7077507 || got.lon != -9.1365919 {
		t.Errorf("centre = %v,%v", got.lat, got.lon)
	}
	b := got.bounds
	if b == nil || b.South != 38.6913994 || b.North != 38.7967584 || b.West != -9.2298356 || b.East != -9.0863328 {
		t.Fatalf("bounds = %+v", b)
	}
}

func TestParseNominatimWithoutBoundingBox(t *testing.T) {
	got, err := parseNominatim([]byte(`[{"lat":"1","lon":"2"}]`), "x")
	if err != nil {
		t.Fatal(err)
	}
	if got.bounds != nil {
		t.Errorf("bounds = %+v, want nil when Nominatim sends none", got.bounds)
	}
	if _, err := parseNominatim([]byte(`[]`), "x"); err == nil {
		t.Error("empty result list must be an error")
	}
}

func TestResolveBoundsReadsCache(t *testing.T) {
	geoCache.Lock()
	geoCache.entries["BoundsCity"] = geoEntry{lat: 1, lon: 2, bounds: nil}
	geoCache.Unlock()
	t.Cleanup(func() {
		geoCache.Lock()
		delete(geoCache.entries, "BoundsCity")
		geoCache.Unlock()
	})
	if b := resolvedBounds("BoundsCity"); b != nil {
		t.Errorf("bounds = %+v, want nil", b)
	}
	if b := resolvedBounds("NeverResolved"); b != nil {
		t.Errorf("unknown place bounds = %+v, want nil", b)
	}
}
