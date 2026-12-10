package models

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFlightSearchResult_ImplausibleDroppedJSON(t *testing.T) {
	with, err := json.Marshal(FlightSearchResult{ImplausibleDropped: map[string]int{"wrong_direction": 2}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(with), `"implausible_dropped":{"wrong_direction":2}`) {
		t.Errorf("counts must appear under implausible_dropped, got %s", with)
	}

	without, err := json.Marshal(FlightSearchResult{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(without), "implausible_dropped") {
		t.Errorf("the field must be absent when nothing was dropped, got %s", without)
	}
}
