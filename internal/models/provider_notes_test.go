package models

import (
	"strings"
	"testing"
)

// MIK-11488: a provider that answered but could not honour part of the search
// says so in the output. FILTER_UNSUPPORTED and NOT_ON_PAGE_ROUTE are printed
// whatever the provider's status; other hints are left to the failure lines.
func TestProviderNoteLines(t *testing.T) {
	statuses := []ProviderStatus{
		{ID: "google_flights", Name: "Google Flights", Status: StatusCheckedHit, FixHintCode: "FILTER_UNSUPPORTED", FixHint: "not applied by Google Flights: less emissions"},
		{ID: "native_roundtrip:google_flights", Name: "Google Flights round trip", Status: StatusSkipped, FixHintCode: "NOT_ON_PAGE_ROUTE", FixHint: "Google's single round-trip fares are not available; Google pairs are two one-way fares"},
		{ID: "kiwi", Name: "Kiwi", Status: StatusCheckedHit},
		{ID: "booking", Name: "Booking", Status: StatusFailed, FixHint: "sign in", Error: "blocked"},
	}
	got := ProviderNoteLines(statuses)
	for _, want := range []string{"Google Flights: not applied by Google Flights: less emissions", "Google Flights round trip: Google's single round-trip fares"} {
		if !strings.Contains(got, want) {
			t.Fatalf("notes %q lack %q", got, want)
		}
	}
	if strings.Contains(got, "Kiwi") || strings.Contains(got, "sign in") {
		t.Fatalf("notes %q include a provider without a stated limitation", got)
	}
	if ProviderNoteLines([]ProviderStatus{{ID: "kiwi", Status: StatusCheckedHit}}) != "" {
		t.Fatal("no limitation must give an empty note")
	}
}
