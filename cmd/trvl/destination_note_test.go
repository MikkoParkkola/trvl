package main

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A placeholder (Note set) prints its note and none of the data lines; a real answer prints no note.
func TestPrintDestinationFooterShowsAnUnavailableNote(t *testing.T) {
	out := capture(t, func() {
		printDestinationFooter(&models.DestinationInfo{Location: "Oslo", Note: "Destination info unavailable right now."}, models.DateRange{})
	})
	if !strings.Contains(out, "Destination info unavailable right now.") || strings.Contains(out, "Weather:") {
		t.Fatalf("footer = %q", out)
	}
}
