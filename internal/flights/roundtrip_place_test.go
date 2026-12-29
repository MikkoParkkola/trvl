package flights

import "testing"

func TestSamePlace(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"HEL", "HEL", true},
		{"LHR", "LGW", true},
		{"PDX", "PWM", false}, // Portland, Oregon and Portland, Maine
		{"SGF", "SPI", false}, // two Springfields
		{"HEL", "", false},
	} {
		if got := samePlace(tc.a, tc.b); got != tc.want {
			t.Errorf("samePlace(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
