package models

import (
	"slices"
	"strings"
	"testing"
)

func TestLookupAirports_CityCodes(t *testing.T) {
	for query, want := range map[string]string{
		"LON": "LCY LGW LHR LTN SEN STN", "nyc": "EWR JFK LGA", " PAR ": "BVA CDG ORY", "STO": "ARN BMA NYO VST", "BUH": "BBU OTP",
		"MIL": "BGY LIN MXP", "TYO": "HND NRT",
		"QQQ": "", "HEL": "HEL",
	} {
		got := LookupAirports(query)
		var codes []string
		for _, a := range got.Airports {
			codes = append(codes, a.Code)
		}
		slices.Sort(codes)
		if strings.Join(codes, " ") != want || got.Success != (want != "") {
			t.Errorf("LookupAirports(%q) = %v, want %q", query, codes, want)
		}
	}
	for code, members := range metroAirports {
		if _, airport := LookupAirport(code); airport {
			t.Errorf("%s is an airport, so it cannot stand for a city", code)
		}
		if got := LookupAirports(code); got.Count != len(members) {
			t.Errorf("%s: %d airports, want %v", code, got.Count, members)
		}
	}
}
