package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// MIK-11195: a ground stop can say which stop it is (the provider's own id and
// the provider) and where it is, and says nothing it was not told.
func TestGroundStopCarriesProviderIdentityAndCoordinates(t *testing.T) {
	bare, err := json.Marshal(GroundStop{City: "Helsinki", Station: "Helsinki Central", Time: "2027-03-01T08:00:00"})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"id"`, `"provider"`, `"lat"`, `"lon"`} {
		if strings.Contains(string(bare), field) {
			t.Errorf("a stop with no identity must not print %s: %s", field, bare)
		}
	}

	lat, lon := 52.525, 13.369
	full, err := json.Marshal(GroundStop{City: "Berlin", Station: "Berlin Hbf", Time: "t", ID: "station-1", Provider: "flixbus", Lat: &lat, Lon: &lon})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(full, &got); err != nil {
		t.Fatal(err)
	}
	if got["id"] != "station-1" || got["provider"] != "flixbus" || got["lat"] != 52.525 || got["lon"] != 13.369 {
		t.Errorf("identity fields = %v", got)
	}
}

// A coordinate of 0 is a place (the equator, the prime meridian), not "none".
func TestGroundStopKeepsAZeroCoordinate(t *testing.T) {
	zero, one := 0.0, 51.5
	b, err := json.Marshal(GroundStop{Time: "t", Lat: &one, Lon: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"lon":0`) {
		t.Errorf("a real 0 longitude was dropped: %s", b)
	}
}

// Coordinates come as a pair: one half alone is dropped, never half a point.
func TestStopCoordinatesNeedBothHalves(t *testing.T) {
	v := 1.5
	if la, lo := StopCoordinates(&v, nil); la != nil || lo != nil {
		t.Errorf("half a pair kept: %v %v", la, lo)
	}
	if la, lo := StopCoordinates(&v, &v); la == nil || lo == nil || *la != 1.5 {
		t.Errorf("full pair lost: %v %v", la, lo)
	}
	a, b := GroundStop{Lat: &v, Lon: &v}, GroundStop{Lat: ptrCopy(v), Lon: ptrCopy(v)}
	if !a.Equal(b) {
		t.Error("equal coordinates held in different pointers must compare equal")
	}
}

func ptrCopy(v float64) *float64 { return &v }
