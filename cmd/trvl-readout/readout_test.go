package main

import (
	"math"
	"strings"
	"testing"
)

const (
	day    = "2026-12-03"
	today  = "2026-12-04"
	nonceA = "aaaaaaaaaaaaaaaa"
	nonceB = "bbbbbbbbbbbbbbbb"
)

func one(t *testing.T, rows []Row) Result {
	t.Helper()
	got, err := Compute(rows, day, 1, today)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	return got
}

func TestParseUsage(t *testing.T) {
	good, ok := ParseUsage("search_flights:3:1:0,other:2:0:1")
	if !ok || len(good) != 2 || good[0] != (Entry{"search_flights", 3, 1, 0}) || good[1] != (Entry{"other", 2, 0, 1}) {
		t.Fatalf("a valid string was read as %v, %v", good, ok)
	}
	for _, bad := range []string{
		"", "search_flights", "search_flights:3:1", "search_flights:3:1:0:0",
		"nope:1:0:0", "search_flights:0:0:0", "search_flights:3:2:2",
		"search_flights:100000:0:0", "search_flights:-1:0:0", "search_flights:1:0:0,search_flights:2:0:0",
		"search_flights:1:0:0,", "search_flights:a:0:0", "search_flights:01:0:0",
	} {
		if _, ok := ParseUsage(bad); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestDedupeKeepsTheWholeBestEntry(t *testing.T) {
	rows := []Row{
		// Most calls wins whole: never per-field maxima (calls 5, empty 3).
		{"i1", day, nonceA, "search_route:5:0:0"}, {"i1", day, nonceA, "search_route:3:3:0"},
		// A tie on calls: the most empty decides.
		{"i2", day, nonceA, "search_hotels:4:1:0"}, {"i2", day, nonceA, "search_hotels:4:2:0"},
		// A tie on calls and empty: the most errors decides.
		{"i3", day, nonceA, "search_dates:4:1:1"}, {"i3", day, nonceA, "search_dates:4:1:2"},
		// Another nonce is another process: its counts add.
		{"i4", day, nonceA, "search_cars:2:0:0"}, {"i4", day, nonceB, "search_cars:2:0:0"},
	}
	got := one(t, rows)
	want := map[string]Count{
		"search_route": {5, 0, 0}, "search_hotels": {4, 2, 0},
		"search_dates": {4, 1, 2}, "search_cars": {4, 0, 0},
	}
	for name, count := range want {
		if got.PerCapability[name] != count {
			t.Errorf("%s = %v, want %v", name, got.PerCapability[name], count)
		}
	}
}

func TestUsefulRateCountsSearchesOnly(t *testing.T) {
	got := one(t, []Row{
		{"i1", day, nonceA, "search_flights:10:2:1,search_hotels:10:0:0,other:100:0:0,get_weather:10:10:0"},
	})
	if got.SearchCalls != 20 || got.SearchUseful != 17 {
		t.Errorf("search calls %d useful %d, want 20 and 17", got.SearchCalls, got.SearchUseful)
	}
	if strings.Join(got.SearchNames, ",") != "search_flights,search_hotels" {
		t.Errorf("search names %v", got.SearchNames)
	}
	if got.PerCapability["get_weather"] != (Count{10, 10, 0}) {
		t.Errorf("a non-search capability keeps its own counts: %v", got.PerCapability["get_weather"])
	}
}

func TestMixKeepsAllCallsSorted(t *testing.T) {
	got := one(t, []Row{{"i1", day, nonceA, "other:6:0:0,search_flights:3:0:0,get_weather:1:0:0"}})
	if len(got.Mix) != 3 || got.Mix[0].Name != "other" || got.Mix[1].Name != "search_flights" || got.Mix[2].Name != "get_weather" {
		t.Fatalf("mix order: %v", got.Mix)
	}
	sum := 0.0
	for _, m := range got.Mix {
		sum += m.Share
	}
	if math.Abs(sum-1) > 1e-9 || math.Abs(got.Mix[0].Share-0.6) > 1e-9 {
		t.Errorf("shares %v sum %v", got.Mix, sum)
	}
}
