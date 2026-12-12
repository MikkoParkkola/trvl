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

	full, err := json.Marshal(GroundStop{City: "Berlin", Station: "Berlin Hbf", Time: "t", ID: "station-1", Provider: "flixbus", Lat: 52.525, Lon: 13.369})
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
