package destinations

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11342: a one-way trip has no stay, so the holiday list covers the days
// after departure instead of the whole year.

func TestHolidayWindow(t *testing.T) {
	for _, c := range []struct {
		name              string
		in, out           string
		start, end        string
		openEnded, wanted bool
	}{
		{"stay", "2027-02-12", "2027-02-15", "2027-02-12", "2027-02-15", false, true},
		{"one way", "2027-02-12", "", "2027-02-12", "2027-02-26", true, true},
		{"no dates", "", "", "", "", false, false},
		{"return without departure", "", "2027-02-15", "", "", false, false},
		{"bad departure", "soon", "", "", "", false, false},
	} {
		start, end, open, ok := HolidayWindow(c.in, c.out)
		if ok != c.wanted || start != c.start || end != c.end || open != c.openEnded {
			t.Errorf("%s: HolidayWindow(%q, %q) = %q, %q, %v, %v; want %q, %q, %v, %v",
				c.name, c.in, c.out, start, end, open, ok, c.start, c.end, c.openEnded, c.wanted)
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
