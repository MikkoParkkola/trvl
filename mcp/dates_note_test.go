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
