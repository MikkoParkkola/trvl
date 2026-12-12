package main

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11342: the holiday line says which days it covers, so a one-way trip is
// never told about holidays "during the stay" before its departure, and every
// label names its dates.
func TestFooterHolidayLineStatesItsWindow(t *testing.T) {
	info := &models.DestinationInfo{
		Location: "Barcelona, Spain",
		Holidays: []models.Holiday{{Name: "Day of Andalucía", Date: "2027-02-20"}},
	}
	for _, c := range []struct {
		name  string
		dates models.DateRange
		want  string
	}{
		{"stay", models.DateRange{CheckIn: "2027-02-12", CheckOut: "2027-02-25"}, "Holidays 2027-02-12 to 2027-02-25: Day of Andalucía (2027-02-20)"},
		{"one way", models.DateRange{CheckIn: "2027-02-12"}, "Holidays 2027-02-12 to 2027-02-26 (no return date): Day of Andalucía (2027-02-20)"},
		{"no dates", models.DateRange{}, "Holidays (all available dates): Day of Andalucía (2027-02-20)"},
	} {
		out := capture(t, func() { printDestinationFooter(info, c.dates) })
		if !strings.Contains(out, c.want) {
			t.Errorf("%s: footer lacks %q\n%s", c.name, c.want, out)
		}
		if strings.Contains(out, "during stay") {
			t.Errorf("%s: footer still says 'during stay': %s", c.name, out)
		}
	}
}
