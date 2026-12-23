package flights

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// One airport per side must stay exactly today's page (MIK-11488 M1): these
// addresses were printed by GooglePageURL at PR 1044's head (da1daced) before
// the list encoder existed, and the single-pair path must keep producing them
// byte for byte.
var onePlaceGolden = []struct {
	name string
	opts SearchOptions
	want string
}{
	{"one way", SearchOptions{}, "https://www.google.com/travel/flights?hl=en&tfs=CBwQAhoeEgoyMDI3LTA0LTA4agcIARIDQU1TcgcIARIDQkNOQAFIAXABmAEC"},
	{"round trip", SearchOptions{ReturnDate: "2027-04-15"}, "https://www.google.com/travel/flights?hl=en&tfs=CBwQAhoeEgoyMDI3LTA0LTA4agcIARIDQU1TcgcIARIDQkNOGh4SCjIwMjctMDQtMTVqBwgBEgNCQ05yBwgBEgNBTVNAAUgBcAGYAQE"},
	{"one way EUR nonstop", SearchOptions{Currency: "EUR", MaxStops: models.NonStop}, "https://www.google.com/travel/flights?curr=EUR&gl=FI&hl=en&tfs=CBwQAhogEgoyMDI3LTA0LTA4KABqBwgBEgNBTVNyBwgBEgNCQ05AAUgBcAGYAQI"},
	{"round trip EUR two adults business", SearchOptions{Currency: "EUR", ReturnDate: "2027-04-15", Adults: 2, CabinClass: models.Business}, "https://www.google.com/travel/flights?curr=EUR&gl=FI&hl=en&tfs=CBwQAhoeEgoyMDI3LTA0LTA4agcIARIDQU1TcgcIARIDQkNOGh4SCjIwMjctMDQtMTVqBwgBEgNCQ05yBwgBEgNBTVNAAUABSANwAZgBAQ"},
}

// The list encoder (M1): repeated field-13/14 entries in typed order, the
// return segment mirroring them, and the same query GooglePageURL builds.
// The P4 address is the one the operator approved: AMS,RTM to BCN,GRO one
// way, one adult, economy, asked in EUR.
func TestListPageAddress(t *testing.T) {
	p4 := GoogleListPageURL([]string{"AMS", "RTM"}, []string{"BCN", "GRO"}, "2027-02-10", SearchOptions{Currency: "EUR"})
	if want := "https://www.google.com/travel/flights?curr=EUR&gl=FI&hl=en&tfs=CBwQAhowEgoyMDI3LTAyLTEwagcIARIDQU1TagcIARIDUlRNcgcIARIDQkNOcgcIARIDR1JPQAFIAXABmAEC"; p4 != want {
		t.Errorf("P4:\n got %s\nwant %s", p4, want)
	}
	// P2's address, as the scratch probe sent it and Google served it.
	p2 := GoogleListPageURL([]string{"AMS", "RTM"}, []string{"BCN", "GRO"}, "2027-02-10", SearchOptions{ReturnDate: "2027-02-17"})
	if want := "https://www.google.com/travel/flights?hl=en&tfs=CBwQAhowEgoyMDI3LTAyLTEwagcIARIDQU1TagcIARIDUlRNcgcIARIDQkNOcgcIARIDR1JPGjASCjIwMjctMDItMTdqBwgBEgNCQ05qBwgBEgNHUk9yBwgBEgNBTVNyBwgBEgNSVE1AAUgBcAGYAQE"; p2 != want {
		t.Errorf("P2:\n got %s\nwant %s", p2, want)
	}
	for _, c := range onePlaceGolden {
		if got := GoogleListPageURL([]string{"AMS"}, []string{"BCN"}, "2027-04-08", c.opts); got != c.want {
			t.Errorf("one-place list %s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestOnePlacePerSideAddressIsToday(t *testing.T) {
	for _, c := range onePlaceGolden {
		got := GooglePageURL("AMS", "BCN", "2027-04-08", c.opts)
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}
