package watch

import "testing"

func TestFlightRouteKey(t *testing.T) {
	cases := []struct {
		name, o, d, out, ret, want string
	}{
		{"one-way equals RouteKey", "ams", "VLC", "2027-01-15", "", RouteKey("flight", "ams", "VLC", "2027-01-15")},
		{"blank return is one-way", "AMS", "VLC", "2027-01-15", "   ", "FLIGHT|AMS|VLC|2027-01-15"},
		{"round trip", "ams", " vlc ", "2027-01-15", "2027-01-20", "FLIGHT-ROUNDTRIP|AMS|VLC|2027-01-15/2027-01-20"},
		{"spaced dates trimmed", "AMS", "VLC", " 2027-01-15 ", " 2027-01-20 ", "FLIGHT-ROUNDTRIP|AMS|VLC|2027-01-15/2027-01-20"},
	}
	for _, c := range cases {
		for _, adults := range []int{0, 1} {
			if got := FlightRouteKey(c.o, c.d, c.out, c.ret, adults); got != c.want {
				t.Errorf("%s, %d adults: FlightRouteKey = %q, want %q", c.name, adults, got, c.want)
			}
		}
		// A party's fare is a total: it has a series of its own (MIK-11941).
		two, three := FlightRouteKey(c.o, c.d, c.out, c.ret, 2), FlightRouteKey(c.o, c.d, c.out, c.ret, 3)
		if two == c.want || three == c.want || two == three {
			t.Errorf("%s: party keys %q and %q must differ from each other and from %q", c.name, two, three, c.want)
		}
	}
}
