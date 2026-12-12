package destinations

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11342: a one-way trip has no stay, so the holiday list covers the days
// after departure instead of the whole year.

func TestHolidayWindow(t *testing.T) {
	for _, c := range []struct {
		name       string
		in, out    string
		start, end string
		openEnded  bool
		wantErr    bool
	}{
		{"stay", "2027-02-12", "2027-02-15", "2027-02-12", "2027-02-15", false, false},
		{"one way", "2027-02-12", "", "2027-02-12", "2027-02-26", true, false},
		{"one way over a month end", "2027-02-20", "", "2027-02-20", "2027-03-06", true, false},
		{"no dates", "", "", "", "", false, false},
		{"return without departure", "", "2027-02-15", "", "", false, true},
		{"bad departure", "soon", "", "", "", false, true},
		{"bad return is not a one-way trip", "2027-02-12", "later", "", "", false, true},
	} {
		start, end, open, err := HolidayWindow(c.in, c.out)
		if (err != nil) != c.wantErr || start != c.start || end != c.end || open != c.openEnded {
			t.Errorf("%s: HolidayWindow(%q, %q) = %q, %q, %v, %v; want %q, %q, %v, error %v",
				c.name, c.in, c.out, start, end, open, err, c.start, c.end, c.openEnded, c.wantErr)
		}
	}
	if HolidayWindowDays != 14 {
		t.Errorf("HolidayWindowDays = %d, want 14", HolidayWindowDays)
	}
}

func TestFilterHolidays_OneWayKeepsTheDaysAfterDeparture(t *testing.T) {
	holidays := []models.Holiday{
		{Date: "2027-01-01", Name: "New Year's Day"},
		{Date: "2027-01-06", Name: "Epiphany"},
		{Date: "2027-02-12", Name: "Departure day"},
		{Date: "2027-02-26", Name: "Last day of the window"},
		{Date: "2027-02-27", Name: "One day past the window"},
		{Date: "2027-03-26", Name: "Good Friday"},
	}
	got := filterHolidays(holidays, "2027-02-12", "")
	if len(got) != 2 || got[0].Name != "Departure day" || got[1].Name != "Last day of the window" {
		t.Fatalf("one-way holidays = %+v, want the departure day and the last day of the window only", got)
	}
}

func TestFilterHolidays_NoDatesKeepsTheWholeList(t *testing.T) {
	holidays := []models.Holiday{{Date: "2027-01-01"}, {Date: "2027-12-25"}}
	if got := filterHolidays(holidays, "", ""); len(got) != 2 {
		t.Fatalf("no dates: kept %d, want 2", len(got))
	}
}

// A malformed return date is not "no return date": no window can be stated, so
// no holiday is claimed.
func TestFilterHolidays_MalformedReturnClaimsNothing(t *testing.T) {
	holidays := []models.Holiday{{Date: "2027-02-14", Name: "In any window"}}
	if got := filterHolidays(holidays, "2027-02-12", "later"); len(got) != 0 {
		t.Fatalf("malformed return kept %+v, want none", got)
	}
}

// A window that crosses New Year needs both years' holidays.
func TestFetchTripHolidays_WindowAcrossNewYear(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	byYear := map[string][]nagerHoliday{
		"/2026/FI": {{Date: "2026-12-25", Name: "Christmas Day"}, {Date: "2026-12-31", Name: "New Year's Eve"}},
		"/2027/FI": {{Date: "2027-01-01", Name: "New Year's Day"}, {Date: "2027-01-06", Name: "Epiphany"}, {Date: "2027-01-20", Name: "Past the window"}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(byYear[r.URL.Path])
	}))
	t.Cleanup(srv.Close)
	prevURL := nagerDateAPIURL
	nagerDateAPIURL = srv.URL
	t.Cleanup(func() { nagerDateAPIURL = prevURL })
	holidayCache.Lock()
	holidayCache.entries = make(map[string]holidayCacheEntry)
	holidayCache.Unlock()

	got, err := FetchTripHolidays(context.Background(), "FI", "2026-12-28", "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, h := range got {
		names = append(names, h.Name)
	}
	if want := "New Year's Eve,New Year's Day,Epiphany"; strings.Join(names, ",") != want {
		t.Fatalf("holidays = %v, want %s", names, want)
	}
	if len(paths) != 2 {
		t.Fatalf("fetched %v, want one request per year", paths)
	}
}
