package models

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSafetySummary(t *testing.T) {
	rated := SafetyInfo{Level: 2, LevelMax: 4, Advisory: "Exercise Increased Caution", Source: "US State Department", LastUpdated: "2026-08-25"}
	if got, want := rated.Summary(), "Level 2 of 4 - Exercise Increased Caution (US State Department, updated 2026-08-25)"; got != want {
		t.Errorf("rated = %q, want %q", got, want)
	}
	unrated := SafetyInfo{Advisory: "No advice published for this place.", Source: "US State Department"}
	if got, want := unrated.Summary(), "No advice published for this place. (US State Department)"; got != want {
		t.Errorf("unrated = %q, want %q", got, want)
	}
}

func TestMissingFactsAreNamedAndNeverZero(t *testing.T) {
	d := &DestinationInfo{Missing: []string{"currency", "safety"}}
	if got := d.MissingLine(); got != "Not available: currency, safety" {
		t.Errorf("missing line = %q", got)
	}
	if got := (&DestinationInfo{}).MissingLine(); got != "" {
		t.Errorf("missing line with every fact there = %q", got)
	}
	out, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, zero := range []string{`"level"`, `"level_max"`, `"exchange_rate"`} {
		if strings.Contains(string(out), zero) {
			t.Errorf("%s stands in the JSON without a value: %s", zero, out)
		}
	}

	cp := d.Clone()
	cp.Missing[0] = "changed"
	if d.Missing[0] != "currency" {
		t.Error("a change to the copy reached the original")
	}
}
