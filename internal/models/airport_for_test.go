package models

import (
	"strings"
	"testing"
)

func TestAirportFor(t *testing.T) {
	for typed, want := range map[string]string{"hel": "HEL", " Helsinki ": "HEL", "JFK": "JFK"} {
		if got, err := AirportFor(typed); err != nil || got != want {
			t.Errorf("AirportFor(%q) = %q, %v, want %q", typed, got, err, want)
		}
	}
	for typed, want := range map[string]string{"London": "LHR (", "xx": "not an IATA airport code", "": "not an IATA airport code"} {
		if got, err := AirportFor(typed); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("AirportFor(%q) = %q, %v, want an error with %q", typed, got, err, want)
		}
	}
}
