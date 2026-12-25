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
		{60, 3, "error_fare", "EUR 60 in total for 3 travellers, unusually low"},
		{120, 3, "flash_sale", "EUR 120 in total for 3 travellers, unusually low"},
		{180, 3, "", ""},
		{20, 0, "error_fare", "EUR 20, unusually low"},
		{45, 1, "flash_sale", "EUR 45, unusually low"},
	} {
		got := detectErrorFare(t.Context(), DetectorInput{Origin: "HEL", Destination: "BCN", NaivePrice: c.total, Passengers: c.people})
		if c.want == "" {
			if len(got) != 0 {
				t.Errorf("%v for %d: %q, want no tip", c.total, c.people, got[0].Title)
			}
			continue
		}
		if len(got) != 1 || got[0].Type != c.want || !strings.Contains(got[0].Title, c.text) {
			t.Fatalf("%v for %d: %+v, want %s with %q", c.total, c.people, got, c.want, c.text)
		}
		// Nothing else was priced: no percentage and no typical price.
		if text := got[0].Title + got[0].Description; strings.Contains(text, "%") || strings.Contains(text, "typical") ||
			strings.Count(text, "EUR ") != 2 || !strings.Contains(got[0].Description, c.text) {
			t.Errorf("%v for %d: text claims more than the fare seen: %s", c.total, c.people, text)
		}
	}
}
