package models

import "testing"

// Google answered when it gave fares or none at all, one way or as a round
// trip; a refusal, a failure and a search that skipped it are no answer.
func TestGoogleAnswered(t *testing.T) {
	for status, want := range map[string]bool{
		StatusOK: true, StatusCheckedHit: true, StatusCheckedNoHit: true,
		StatusSkipped: false, StatusRateLimited: false, StatusError: false, StatusTimeout: false, "": false,
	} {
		for _, id := range []string{"google_flights", "native_roundtrip:google_flights"} {
			if got := GoogleAnswered([]ProviderStatus{{ID: "kiwi", Status: StatusOK}, {ID: id, Status: status}}); got != want {
				t.Errorf("%s %q: answered = %v, want %v", id, status, got, want)
			}
		}
	}
	if GoogleAnswered([]ProviderStatus{{ID: "google_flights_alternatives", Status: StatusOK}}) || GoogleAnswered(nil) {
		t.Error("only the Google Flights row itself counts")
	}
}
