package models

import (
	"errors"
	"strings"
	"testing"
)

// MIK-11488: a provider that answered but could not honour part of the search
// says so in the output. FILTER_UNSUPPORTED is printed whatever the provider's
// status; other hints are left to the failure lines.
// MIK-11488 RT.2: rows a source sent that the result does not show are listed
// with the source's name, so the table never reads as that source answering
// nothing.
func TestProviderNoteLinesNamesRowsLeftOut(t *testing.T) {
	got := ProviderNoteLines([]ProviderStatus{{Name: "Google Flights (native round-trip)", Status: StatusOK, FixHintCode: FixHintRowsLeftOut, FixHint: "12 of 12 Google round-trip rows left out of the result"}})
	if !strings.Contains(got, "- Google Flights (native round-trip): 12 of 12 Google round-trip rows left out") {
		t.Fatalf("note lines %q do not name the rows left out", got)
	}
}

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

// TestProviderNoticeKeepsItsCause: the caveat carries its hint code and still
// unwraps to the error the status is read from.
func TestProviderNoticeKeepsItsCause(t *testing.T) {
	err := error(&ProviderNotice{FixHint: NoBrowserHint, FixHintCode: FixHintNeedsBrowser, Err: ErrRateLimited})
	var notice *ProviderNotice
	if !errors.As(err, &notice) || notice.FixHintCode != FixHintNeedsBrowser {
		t.Errorf("notice = %+v, want the code %s", notice, FixHintNeedsBrowser)
	}
	if !errors.Is(err, ErrRateLimited) || ClassifyProviderError(err) != StatusRateLimited {
		t.Errorf("status = %q, want the cause's %q", ClassifyProviderError(err), StatusRateLimited)
	}
}

// TestProviderFailureLinesNamesTheMissingBrowser: an empty search says what to
// install, and no other failure's hint joins the line.
func TestProviderFailureLinesNamesTheMissingBrowser(t *testing.T) {
	got := ProviderFailureLines([]ProviderStatus{
		{Name: "Booking.com", Status: StatusFailed, Error: "no token", FixHint: NoBrowserHint, FixHintCode: FixHintNeedsBrowser},
		{Name: "Trivago", Status: StatusFailed, Error: "http 500", FixHint: "not here"},
	})
	if !strings.Contains(got, "(no token)\n  Fix: "+NoBrowserHint) || strings.Contains(got, "not here") {
		t.Errorf("lines = %q", got)
	}
}
