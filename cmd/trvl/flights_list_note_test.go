package main

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A Google fare from a round-trip list page carries the whole-list warning
// (MIK-11488 M1); the CLI shows it in the Notes column, which reads every
// fare's warnings. A fare without it shows no such note.
func TestNotesColumnShowsTheWholeListWarning(t *testing.T) {
	const note = "round-trip price for your whole list: the flight home may leave from or land at another airport of your list"
	listFare := models.FlightResult{Provider: "google_flights", Warnings: []string{note}}
	if got := flightWarnings(listFare); !strings.Contains(got, note) {
		t.Fatalf("Notes column %q lacks the whole-list warning", got)
	}
	if got := flightWarnings(models.FlightResult{Provider: "kiwi"}); strings.Contains(got, "whole list") {
		t.Fatalf("another provider's fare shows %q", got)
	}
}
