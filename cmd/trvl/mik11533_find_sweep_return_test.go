package main

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// sweepSearches runs `trvl find` with args through a fake search and returns
// each searched departure date with the return date it was searched with, and
// the output.
func sweepSearches(t *testing.T, args ...string) (map[string]string, string) {
	t.Helper()
	models.UseColor = false
	withTempHome(t)
	var mu sync.Mutex
	got := map[string]string{}
	stubFindSearch(t, func(_ context.Context, _, _ []string, date string, opts flights.SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		got[date] = opts.ReturnDate
		mu.Unlock()
		fare := bundleFrom("AMS", "EUR", 150)
		fare.Legs[0].DepartureTime = date + "T09:00"
		return &models.FlightSearchResult{Success: true, Count: 1, Flights: []models.FlightResult{fare}}, nil
	})
	cmd := findCmd()
	cmd.SetArgs(append([]string{"AMS", "PRG", "2026-10-17", "--within", "14", "--no-calendar"}, args...))
	out := captureStdout(t, func() {
		if err := cmd.Execute(); err != nil {
			t.Errorf("find: %v", err)
		}
	})
	return got, out
}

// With --return-nights the return moves with each swept departure, so every
// date compares the same trip length.
func TestMIK11533_FindSweepReturnMovesWithEachDate(t *testing.T) {
	got, _ := sweepSearches(t, "--return-nights", "3")
	want := map[string]string{"2026-10-17": "2026-10-20", "2026-10-24": "2026-10-27", "2026-10-31": "2026-11-03"}
	for dep, ret := range want {
		if got[dep] != ret {
			t.Errorf("departure %s searched with return %q, want %q (all: %v)", dep, got[dep], ret, got)
		}
	}
}

// An explicit --return stays fixed; a swept departure after it is named and
// not searched.
func TestMIK11533_FindSweepNamesDatesAfterTheReturn(t *testing.T) {
	got, out := sweepSearches(t, "--return", "2026-10-26")
	if got["2026-10-17"] != "2026-10-26" || got["2026-10-24"] != "2026-10-26" {
		t.Errorf("searches = %v, want 2026-10-17 and 2026-10-24 with return 2026-10-26", got)
	}
	if _, searched := got["2026-10-31"]; searched {
		t.Errorf("2026-10-31 departs after the return 2026-10-26 but was searched")
	}
	if !strings.Contains(out, "2026-10-31") || !strings.Contains(out, "after the return date 2026-10-26") {
		t.Errorf("output = %q, want 2026-10-31 named as after the return date", out)
	}
}

// When every swept date departs after the return, nothing is searched, and the
// table and the JSON say so and why instead of reporting no flights.
func TestMIK11533_FindSweepWithNoDateBeforeTheReturn(t *testing.T) {
	got, out := sweepSearches(t, "--return", "2026-10-10")
	if len(got) != 0 {
		t.Errorf("searched %v, want none: every date departs after 2026-10-10", got)
	}
	if !strings.Contains(out, "No date searched") || strings.Contains(out, "Swept 0") {
		t.Errorf("table = %q, want it to say no date was searched", out)
	}
	_, out = sweepSearches(t, "--return", "2026-10-10", "--format", "json")
	if !strings.Contains(out, `"success": false`) || !strings.Contains(out, "No date searched") {
		t.Errorf("json = %q, want success false and the reason", out)
	}
}

// A --return that is not a date is refused before any search, not compared
// with the swept dates as text.
func TestMIK11533_FindRefusesAReturnThatIsNotADate(t *testing.T) {
	withTempHome(t)
	stubFindSearch(t, func(context.Context, []string, []string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		t.Error("searched with a return that is not a date")
		return &models.FlightSearchResult{Success: true}, nil
	})
	cmd := findCmd()
	cmd.SetArgs([]string{"AMS", "PRG", "2026-10-17", "--within", "14", "--no-calendar", "--return", "2026-02-31"})
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "return") {
		t.Errorf("err = %v, want the return date refused", err)
	}
}
