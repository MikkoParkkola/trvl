package trip

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11523 DATES.3/4: a failed date range reaches the trip optimizer and
// smart dates as a failure with its reason, never as "no prices", and the
// days not fully searched reach them unchanged.

var (
	failedRange = &models.DateSearchResult{Error: "no date priced; 2027-03-01: kiwi: HTTP 500", Partial: "partial: 1 of 1 days not searched (2027-03-01)."}
	pricedRange = &models.DateSearchResult{Success: true, Count: 1, Partial: "partial: 1 searched in part (2027-03-02).",
		Dates: []models.DatePriceResult{{Date: "2027-03-02", ReturnDate: "2027-03-09", Price: 100, Currency: "EUR"}}}
)

func TestSmartDatesKeepTheDateOutcome(t *testing.T) {
	target := mustDate(t, "2027-03-02")
	if r := assembleDateResult("HEL", "BCN", target, failedRange); r.Success || !strings.Contains(r.Error, "kiwi: HTTP 500") || r.Partial != failedRange.Partial {
		t.Fatalf("failed range reached smart dates as %+v", r)
	}
	if r := assembleDateResult("HEL", "BCN", target, pricedRange); !r.Success || r.Partial != pricedRange.Partial {
		t.Fatalf("priced range with gaps reached smart dates as %+v", r)
	}
}

func TestTripOptimizerKeepsTheDateOutcome(t *testing.T) {
	in := OptimizeTripDatesInput{Origin: "HEL", Destination: "BCN", FromDate: "2027-03-01", ToDate: "2027-03-03", TripLength: 7}
	for _, cal := range []*models.DateSearchResult{failedRange, pricedRange} {
		stubCalendar(t, cal)
		r, err := OptimizeTripDates(context.Background(), in)
		if err != nil || r.Success != cal.Success || r.Partial != cal.Partial {
			t.Fatalf("range %+v reached the trip optimizer as %+v, err %v", cal, r, err)
		}
		if !cal.Success && !strings.Contains(r.Error, "kiwi: HTTP 500") {
			t.Fatalf("failed range read as %q, want its reason", r.Error)
		}
	}
}

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func stubCalendar(t *testing.T, res *models.DateSearchResult) {
	t.Helper()
	prev := searchCalendar
	t.Cleanup(func() { searchCalendar = prev })
	searchCalendar = func(context.Context, string, string, flights.CalendarOptions) (*models.DateSearchResult, error) {
		return res, nil
	}
}
