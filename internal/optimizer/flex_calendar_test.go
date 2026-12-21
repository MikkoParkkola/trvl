package optimizer

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11523 OPT.1: the flex-date hint prices each day of the window with one
// flight search, so it costs the budget one unit per day, and a failed or
// partial range is reported instead of dropped.

func flexInput() OptimizeInput {
	return OptimizeInput{Origin: "HEL", Destination: "BCN", DepartDate: "2027-03-10", FlexDays: 3}
}

func flexCandidate(date string) *candidate {
	return &candidate{origin: "HEL", dest: "BCN", departDate: date, hackTypes: []string{"date_flex"}}
}

func stubFlexCalendar(t *testing.T, res *models.DateSearchResult) {
	t.Helper()
	prev := searchCalendar
	t.Cleanup(func() { searchCalendar = prev })
	searchCalendar = func(context.Context, string, string, flights.CalendarOptions) (*models.DateSearchResult, error) {
		return res, nil
	}
}

func TestFlexHintCostsOneUnitPerDay(t *testing.T) {
	stubFlexCalendar(t, &models.DateSearchResult{Success: true, Count: 1,
		Dates: []models.DatePriceResult{{Date: "2027-03-09", Price: 80, Currency: "EUR"}}})
	c := flexCandidate("2027-03-09")
	var used atomic.Int64
	resolveFlexDatesViaCalendar(context.Background(), []*candidate{c}, flexInput(), &used, 15)
	if used.Load() != 7 || !c.searched {
		t.Fatalf("hint charged %d units (searched %v); want 7, one per day of the +/-3 window", used.Load(), c.searched)
	}
}

func TestFlexHintSkippedWhenTheBudgetCannotCoverIt(t *testing.T) {
	stubFlexCalendar(t, &models.DateSearchResult{Success: true})
	for _, start := range []int64{10, 8} { // 8 + 7 = 15 would leave nothing for the baseline
		var used atomic.Int64
		used.Store(start)
		resolveFlexDatesViaCalendar(context.Background(), []*candidate{flexCandidate("2027-03-09")}, flexInput(), &used, 15)
		if used.Load() != start {
			t.Fatalf("from %d used: hint charged %d units; want none (the flex days are searched one by one)", start, used.Load()-start)
		}
	}
}

func TestFlexHintReportsAFailedOrPartialRange(t *testing.T) {
	for _, res := range []*models.DateSearchResult{
		{Error: "no date priced; 2027-03-07: kiwi: HTTP 500"},
		{Success: true, Partial: "partial: 1 of 7 days not searched (2027-03-13)."},
	} {
		stubFlexCalendar(t, res)
		var used atomic.Int64
		note := resolveFlexDatesViaCalendar(context.Background(), []*candidate{flexCandidate("2027-03-09")}, flexInput(), &used, 15)
		want := res.Error
		if want == "" {
			want = res.Partial
		}
		if !strings.Contains(note, want) {
			t.Fatalf("range %+v: note %q, want it to carry %q", res, note, want)
		}
	}
}
