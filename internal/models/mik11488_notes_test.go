package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// A search Google Flights was not asked for is a stated limitation: it is
// printed under "Not covered by this search", whatever the status says, and
// an unrelated hint is not (MIK-11488 RT.7).
func TestProviderNoteLinesNamesGoogleNotAsked(t *testing.T) {
	got := ProviderNoteLines([]ProviderStatus{
		{ID: "google_flights", Name: "Google Flights", Status: StatusSkipped,
			FixHintCode: FixHintGoogleNotAsked, FixHint: "Google Flights was not asked"},
		{ID: "kiwi", Name: "Kiwi", Status: StatusOK, FixHintCode: "SOMETHING_ELSE", FixHint: "not a limitation"},
	})
	want := "Not covered by this search:\n- Google Flights: Google Flights was not asked"
	if got != want {
		t.Fatalf("ProviderNoteLines = %q, want %q", got, want)
	}
}

// A route answer with no notes carries no notes field; one with a note
// carries it.
func TestRouteSearchResultNotesOnlyWhenSet(t *testing.T) {
	empty, err := json.Marshal(RouteSearchResult{Success: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(empty), `"notes"`) {
		t.Errorf("empty notes are in the JSON: %s", empty)
	}
	set, err := json.Marshal(RouteSearchResult{Success: true, Notes: []string{"Google Flights was not asked"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(set), `"notes":["Google Flights was not asked"]`) {
		t.Errorf("a set note is missing from the JSON: %s", set)
	}
}
