package hacks

import (
	"strings"
	"testing"
)

// MIK-11941: the limits are for one traveller, the fare is the party's total.
// HEL to BCN one way: below 60 is a flash sale, 30 or less an error fare.
func TestDetectErrorFare_ComparesTheFareOfOneTraveller(t *testing.T) {
	for _, c := range []struct {
		total      float64
		people     int
		want, text string
	}{
		{60, 3, "error_fare", "EUR 20 per traveller"},
		{120, 3, "flash_sale", "EUR 40 per traveller"},
		{180, 3, "", ""},
		{20, 0, "error_fare", "EUR 20 for"},
		{20, 1, "error_fare", "EUR 20 for"},
	} {
		got := detectErrorFare(t.Context(), DetectorInput{Origin: "HEL", Destination: "BCN", NaivePrice: c.total, Passengers: c.people})
		if c.want == "" {
			if len(got) != 0 {
				t.Errorf("%v for %d: %q, want no tip", c.total, c.people, got[0].Title)
			}
			continue
		}
		if len(got) != 1 || got[0].Type != c.want || !strings.Contains(got[0].Title, c.text) {
			t.Errorf("%v for %d: %+v, want %s with %q", c.total, c.people, got, c.want, c.text)
		}
	}
}
