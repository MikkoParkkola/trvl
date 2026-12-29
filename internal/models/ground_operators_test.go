package models

import "testing"

func TestOperatorsNamesWhoRunsTheRoute(t *testing.T) {
	legs := func(names ...string) (out []GroundLeg) {
		for _, n := range names {
			out = append(out, GroundLeg{Provider: n})
		}
		return out
	}
	for _, tc := range []struct {
		name  string
		route GroundRoute
		want  string
	}{
		{"a company sells its own route", GroundRoute{Provider: "flixbus", Legs: legs("x")}, "flixbus"},
		{"one operator", GroundRoute{Provider: "transitous", Legs: legs("Trenitalia", "Trenitalia")}, "Trenitalia"},
		{"two operators", GroundRoute{Provider: "transitous", Legs: legs("DB", "SNCF")}, "DB + SNCF"},
		{"many operators", GroundRoute{Provider: "transitous", Legs: legs("DB", "SNCF", "RATP")}, "DB + 2 more"},
		{"no operator known", GroundRoute{Provider: "transitous", Legs: legs("", "transitous")}, "transitous"},
	} {
		if got := tc.route.Operators(); got != tc.want {
			t.Errorf("%s: Operators() = %q, want %q", tc.name, got, tc.want)
		}
	}
}
