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

// An airport outside the hand-made table is confirmed only by itself: a page
// that names a city with that code instead was not asked for the airport.
func TestPlaceIs_AirportOfTheWholeList(t *testing.T) {
	table := placeTable{cityCode: map[string]string{"/m/city": "SMF"}}
	if !placeIs(echoPlace{code: "SMF", kind: 0}, "SMF", table) {
		t.Error("the airport itself was refused")
	}
	if placeIs(echoPlace{code: "/m/city", kind: 4}, "SMF", table) {
		t.Error("a city was accepted for the airport SMF")
	}
}
