package models

import (
	"strings"
	"testing"
)

func codesFor(q string) string {
	var c []string
	for _, a := range AirportsInCity(q) {
		c = append(c, a.Code)
	}
	return strings.Join(c, ",")
}

// TestAirportsInCity_CatalogLabels pins that cities the catalog itself names
// (display names, search-city labels, CSV municipality parts) resolve.
func TestAirportsInCity_CatalogLabels(t *testing.T) {
	for q, want := range map[string]string{
		"Luton":      "LTN",
		"Nottingham": "EMA",
		"San Jose":   "SJO,SYQ,SJD,SJI,SJC",
		"San José":   "SJO,SYQ,SJD,SJI,SJC",
		"Venezia":    "VCE",
		"Stansted":   "STN",
		"Bergamo":    "BGY",
		"Bali":       "DPS",
		"Denpasar":   "DPS",
	} {
		if got := codesFor(q); got != want {
			t.Errorf("AirportsInCity(%q) = %q, want %q", q, got, want)
		}
	}
}

// TestCityAirports_EveryNamedAirportReachable pins that when two display names
// fold to the same city, both airports stay reachable through that city (the
// map used to keep whichever came first in map order).
func TestCityAirports_EveryNamedAirportReachable(t *testing.T) {
	for code, display := range AirportNames {
		label := airportSearchCities[code]
		if label == "" {
			label = display
			if i := strings.LastIndex(display, " "); i >= 0 && IsIATACode(display[i+1:]) {
				label = display[:i]
			}
		}
		found := false
		for _, c := range ResolveCityToAirports(label) {
			found = found || c == code
		}
		if !found {
			t.Errorf("%s is not reachable through its own city label %q", code, label)
		}
	}
}

func TestLookupAirports_SuggestsOnMiss(t *testing.T) {
	res := LookupAirports("Berlim")
	if res.Success || len(res.Suggestions) == 0 || res.Suggestions[0] != "berlin" {
		t.Errorf("LookupAirports(Berlim) = %+v, want a miss suggesting berlin", res)
	}
	if res := LookupAirports("Berlin"); len(res.Suggestions) != 0 {
		t.Errorf("a hit carries suggestions: %+v", res.Suggestions)
	}
}
