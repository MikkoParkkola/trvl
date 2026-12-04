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
		if got := FlightRouteKey(c.o, c.d, c.out, c.ret); got != c.want {
			t.Errorf("%s: FlightRouteKey = %q, want %q", c.name, got, c.want)
		}
	}
}
