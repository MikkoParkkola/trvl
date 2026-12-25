package models

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestFareAgeLinesNameTheTimeAndTheAge(t *testing.T) {
	now := time.Date(2026, 6, 1, 13, 5, 0, 0, time.UTC)
	cases := map[string]string{
		"2026-06-01T11:05:00Z": "Google fares from 11:05, 2 h ago",
		"2026-06-01T12:23:00Z": "Google fares from 12:23, 42 min ago",
		"2026-06-01T13:04:40Z": "Google fares from 13:04, under 1 min ago",
		"2026-06-01T10:35:00Z": "Google fares from 10:35, 2 h 30 min ago",
	}
	for at, want := range cases {
		got := FareAgeLines([]ProviderStatus{{ID: "google_flights", RetrievedAt: at}}, now, time.UTC)
		if got != want {
			t.Errorf("retrieved %s: %q, want %q", at, got, want)
		}
	}
}

func TestFareAgeLinesIgnoreRowsWithoutAStoredAge(t *testing.T) {
	now := time.Date(2026, 6, 1, 13, 5, 0, 0, time.UTC)
	statuses := []ProviderStatus{{ID: "kiwi"}, {ID: "google_flights", RetrievedAt: "not a time"}}
	if got := FareAgeLines(statuses, now, time.UTC); got != "" {
		t.Fatalf("got %q, want no line", got)
	}
}

func TestRetrievedAtIsInTheJSONOnlyWhenSet(t *testing.T) {
	set, _ := json.Marshal(ProviderStatus{ID: "google_flights", RetrievedAt: "2026-06-01T11:05:00Z"})
	if !strings.Contains(string(set), `"retrieved_at":"2026-06-01T11:05:00Z"`) {
		t.Fatalf("json = %s", set)
	}
	unset, _ := json.Marshal(ProviderStatus{ID: "google_flights"})
	if strings.Contains(string(unset), "retrieved_at") {
		t.Fatalf("json = %s, want no retrieved_at", unset)
	}
}
