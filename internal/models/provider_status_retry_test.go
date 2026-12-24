package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestProviderStatusRetryAfter pins the retry_after field: present with its
// time when set, absent when empty (MIK-11488).
func TestProviderStatusRetryAfter(t *testing.T) {
	b, _ := json.Marshal(ProviderStatus{ID: "google_flights", RetryAfter: "2026-12-24T14:32:00Z"})
	if !strings.Contains(string(b), `"retry_after":"2026-12-24T14:32:00Z"`) {
		t.Errorf("json = %s", b)
	}
	b, _ = json.Marshal(ProviderStatus{ID: "kiwi"})
	if strings.Contains(string(b), "retry_after") {
		t.Errorf("an empty retry time must be left out: %s", b)
	}
}

// A Google row without fares prints its retry time and link as a note.
func TestGoogleRetryLinkIsPrintedAsANote(t *testing.T) {
	lines := ProviderNoteLines([]ProviderStatus{{Name: "Google Flights", Status: StatusError,
		FixHintCode: FixHintGoogleRetryLink, FixHint: "open this search in your browser: https://www.google.com/travel/flights?tfs=x"}})
	if !strings.Contains(lines, "Google Flights: open this search in your browser: https://www.google.com/travel/flights?tfs=x") {
		t.Errorf("note lines = %q", lines)
	}
}
