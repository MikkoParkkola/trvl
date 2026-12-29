package mcp

import (
	"strings"
	"testing"
)

// A shared name must come back with airports to choose from, never as a guess;
// a city outside the hand-made table must work like any other.
func TestValidateAirportList_WholeAirportList(t *testing.T) {
	if got, err := validateAirportList("Sacramento"); err != nil || got != "SMF" {
		t.Errorf("validateAirportList(Sacramento) = %q, %v; want SMF", got, err)
	}
	_, err := validateAirportList("Springfield")
	if err == nil || !strings.Contains(err.Error(), `"Springfield" fits several places`) || !strings.Contains(err.Error(), "SGF (") || !strings.Contains(err.Error(), "SPI (") {
		t.Errorf("err = %v, want both Springfield airports", err)
	}
}
