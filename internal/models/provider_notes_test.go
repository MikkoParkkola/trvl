package models

import (
	"strings"
	"testing"
)

// MIK-11488: a provider that answered but could not honour part of the search
// says so in the output. FILTER_UNSUPPORTED is printed whatever the provider's
// status; other hints are left to the failure lines.
func TestProviderNoteLines(t *testing.T) {
	statuses := []ProviderStatus{
		{ID: "google_flights", Name: "Google Flights", Status: StatusCheckedHit, FixHintCode: "FILTER_UNSUPPORTED", FixHint: "not applied by Google Flights: less emissions"},
		{ID: "kiwi", Name: "Kiwi", Status: StatusCheckedHit},
		{ID: "booking", Name: "Booking", Status: StatusFailed, FixHint: "sign in", Error: "blocked"},
	}
	got := ProviderNoteLines(statuses)
	if !strings.Contains(got, "Google Flights: not applied by Google Flights: less emissions") {
		t.Fatalf("notes %q lack the Google Flights filter line", got)
	}
	if strings.Contains(got, "Kiwi") || strings.Contains(got, "sign in") {
		t.Fatalf("notes %q include a provider without a stated limitation", got)
	}
	if ProviderNoteLines([]ProviderStatus{{ID: "kiwi", Status: StatusCheckedHit}}) != "" {
		t.Fatal("no limitation must give an empty note")
	}
}
