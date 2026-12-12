package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11195: a leg stop in the MCP answer keeps its identity and coordinates,
// and still leaves out a city the route already names.
func TestCompactGroundRouteKeepsStopIdentity(t *testing.T) {
	lat, lon := 48.14, 0.0
	stop := func(city, at string) models.GroundStop {
		return models.GroundStop{City: city, Station: "S", Time: at, ID: "id-1", Provider: "p", Lat: &lat, Lon: &lon}
	}
	route := models.GroundRoute{
		Provider: "p", Type: "train",
		Departure: models.GroundStop{City: "Munich", Time: "t0"},
		Arrival:   models.GroundStop{City: "Berlin", Time: "t3"},
		Legs: []models.GroundLeg{
			{Type: "train", Provider: "p", Departure: stop("Munich", "t0"), Arrival: stop("Leipzig", "t1")},
			{Type: "train", Provider: "p", Departure: stop("Leipzig", "t1"), Arrival: stop("Berlin", "t3")},
		},
	}
	b, err := json.Marshal(compactGroundRoute(route))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Legs []map[string]any `json:"legs"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Legs) != 2 {
		t.Fatalf("legs = %d in %s", len(out.Legs), b)
	}
	dep, _ := out.Legs[0]["departure"].(map[string]any)
	if _, has := dep["city"]; has {
		t.Errorf("the route's own city was repeated on the leg stop: %v", dep)
	}
	if dep["id"] != "id-1" || dep["provider"] != "p" || dep["lat"] != 48.14 {
		t.Errorf("leg stop lost its identity: %v", dep)
	}
	if v, has := dep["lon"]; !has || v != 0.0 {
		t.Errorf("a real 0 longitude must print: %v", dep)
	}
	if arr, _ := out.Legs[0]["arrival"].(map[string]any); arr["city"] != "Leipzig" {
		t.Errorf("a city the route does not name must stay: %v", arr)
	}
	if !strings.Contains(string(b), `"id":"id-1"`) {
		t.Errorf("no id in %s", b)
	}
}
