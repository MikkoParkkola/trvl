package main

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11348: the count of rows dropped for an absurd price shows up beside the
// monthly-rental note, in the table and in the empty-list message.
func TestHotelsNoteCountsImplausiblePrices(t *testing.T) {
	r := &models.HotelSearchResult{MonthlyOmitted: 2, ImplausibleOmitted: 1}
	note := hotelsOmissionNotes(r)
	if !strings.Contains(note, "Left out 2 monthly rentals") || !strings.Contains(note, "Left out 1 hotel") {
		t.Fatalf("note = %q", note)
	}
	if msg := hotelsEmptyMessage(r); !strings.Contains(msg, "Left out 1 hotel") {
		t.Fatalf("empty message = %q", msg)
	}
}
