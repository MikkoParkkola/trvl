package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/trip"
)

// MIK-11547 part 2: only a table on a terminal gets the second pass; JSON, a
// pipe and a file get the one answer.
func TestMultiCityAsksGoogleForMoreOnlyOnATerminal(t *testing.T) {
	optimise, terminal, left, add := optimizeMultiCity, stdoutIsTerminal, googleLegsLeft, addGoogleFares
	t.Cleanup(func() {
		optimizeMultiCity, stdoutIsTerminal, googleLegsLeft, addGoogleFares = optimise, terminal, left, add
	})
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for name, tc := range map[string]struct {
		onTerminal bool
		format     string
		legs       int
		passes     int
	}{
		"table on a terminal":         {true, "table", 2, 1},
		"table to a pipe or file":     {false, "table", 2, 0},
		"json on a terminal":          {true, "json", 2, 0},
		"nothing left to ask Google":  {true, "table", 0, 0},
		"json to a pipe, for scripts": {false, "json", 2, 0},
	} {
		t.Run(name, func(t *testing.T) {
			passes := 0
			optimizeMultiCity = func(context.Context, string, []string, trip.MultiCityOptions) (*trip.MultiCityResult, error) {
				return &trip.MultiCityResult{
					Success: true, HomeAirport: "HEL", OptimalOrder: []string{"BCN"}, Currency: "EUR", TotalCost: 200, Permutations: 1,
					Segments:       []trip.Segment{{From: "HEL", To: "BCN", Price: 100, Currency: "EUR", Source: "google_flights"}, {From: "BCN", To: "HEL", Price: 100, Currency: "EUR", Source: "kiwi"}},
					GoogleNotAsked: []string{"BCN->HEL"},
				}, nil
			}
			stdoutIsTerminal = func() bool { return tc.onTerminal }
			googleLegsLeft = func(*trip.MultiCityResult) int { return tc.legs }
			addGoogleFares = func(_ context.Context, r *trip.MultiCityResult, _ trip.MultiCityOptions, _ int) {
				passes++
				r.TotalCost, r.GoogleNotAsked = 170, nil
			}
			out := captureStdout(t, func() {
				cmd := multiCityCmd()
				cmd.SetArgs([]string{"HEL", "--visit", "BCN", "--dates", "2027-07-01", "--format", tc.format})
				if err := cmd.Execute(); err != nil {
					t.Error(err)
				}
			})
			if passes != tc.passes {
				t.Fatalf("%d second passes, want %d", passes, tc.passes)
			}
			if tc.format != "table" {
				return
			}
			if !strings.Contains(out, "Source") || !strings.Contains(out, "Kiwi") || !strings.Contains(out, "No Google Flights fare for: BCN->HEL") {
				t.Errorf("the first table lacks the sources or the leg Google was not asked for:\n%s", out)
			}
			if again := strings.Contains(out, "170"); again != (tc.passes == 1) {
				t.Errorf("the updated total is shown: %v, want %v:\n%s", again, tc.passes == 1, out)
			}
		})
	}
}
