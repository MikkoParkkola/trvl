package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488: a date range priced one day at a time does not ask Google
// Flights, and says so. The dates tool carries that note both in the text an
// agent reads and in the structured result. The search is stubbed, so the
// test sends no request.
func TestSearchDatesToolCarriesTheSweepNote(t *testing.T) {
	const note = "Where dates were priced one by one, Google Flights was not asked."
	prev := searchCalendar
	t.Cleanup(func() { searchCalendar = prev })
	searchCalendar = func(context.Context, string, string, flights.CalendarOptions) (*models.DateSearchResult, error) {
		return &models.DateSearchResult{Success: true, Count: 1, Note: note,
			Dates: []models.DatePriceResult{{Date: "2027-03-01", Price: 99, Currency: "EUR"}}}, nil
	}
	content, structured, err := handleSearchDates(context.Background(), map[string]any{
		"origin": "HEL", "destination": "BCN", "start_date": "2027-03-01", "end_date": "2027-03-03",
	}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, c := range content {
		text.WriteString(c.Text)
	}
	if !strings.Contains(text.String(), note) {
		t.Fatalf("tool text lacks the note: %q", text.String())
	}
	if r, ok := structured.(*models.DateSearchResult); !ok || r.Note != note {
		t.Fatalf("structured result = %#v, want the note", structured)
	}
}

// A failed range is rendered as a failure with its reason, plus the note,
// never as "Found prices for 0 dates".
func TestSearchDatesToolRendersAFailure(t *testing.T) {
	prev := searchCalendar
	t.Cleanup(func() { searchCalendar = prev })
	searchCalendar = func(context.Context, string, string, flights.CalendarOptions) (*models.DateSearchResult, error) {
		return &models.DateSearchResult{Error: "no date priced; 2027-03-01: kiwi timed out", Note: "sweep note"}, nil
	}
	content, _, err := handleSearchDates(context.Background(), map[string]any{
		"origin": "HEL", "destination": "BCN", "start_date": "2027-03-01", "end_date": "2027-03-03",
	}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := content[0].Text
	for _, want := range []string{"failed", "kiwi timed out", "sweep note"} {
		if !strings.Contains(text, want) {
			t.Fatalf("summary %q lacks %q", text, want)
		}
	}
	if strings.Contains(text, "Found prices for 0") {
		t.Fatalf("a failed range reads as empty: %q", text)
	}
}

// MIK-11523 DATES.4: the days not fully searched reach the text an agent
// reads and the structured result.
func TestSearchDatesToolCarriesThePartialRange(t *testing.T) {
	const partial = "partial: 1 of 3 days not searched (2027-03-03)."
	prev := searchCalendar
	t.Cleanup(func() { searchCalendar = prev })
	searchCalendar = func(context.Context, string, string, flights.CalendarOptions) (*models.DateSearchResult, error) {
		return &models.DateSearchResult{Success: true, Count: 1, Partial: partial,
			Dates: []models.DatePriceResult{{Date: "2027-03-01", Price: 99, Currency: "EUR"}}}, nil
	}
	content, structured, err := handleSearchDates(context.Background(), map[string]any{
		"origin": "HEL", "destination": "BCN", "start_date": "2027-03-01", "end_date": "2027-03-03",
	}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content[0].Text, partial) {
		t.Fatalf("summary %q lacks the partial range", content[0].Text)
	}
	if r, ok := structured.(*models.DateSearchResult); !ok || r.Partial != partial {
		t.Fatalf("structured result = %#v, want the partial range", structured)
	}
}
