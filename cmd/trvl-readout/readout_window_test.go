package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestReturnUseCountsInstallsOnTwoOrMoreDays(t *testing.T) {
	rows := []Row{
		{"A", "2026-12-01", nonceA, "other:1:0:0"},
		{"B", "2026-12-01", nonceA, "other:1:0:0"}, {"B", "2026-12-02", nonceA, "other:1:0:0"},
		{"C", "2026-12-02", nonceA, "other:1:0:0"}, {"C", "2026-12-03", nonceA, "other:1:0:0"},
	}
	got, err := Compute(rows, "2026-12-03", 3, today)
	if err != nil {
		t.Fatal(err)
	}
	if got.Installs != 3 || got.ActiveTwoPlus != 2 {
		t.Errorf("installs %d, on two or more days %d; want 3 and 2", got.Installs, got.ActiveTwoPlus)
	}
	if got.Start != "2026-12-01" || got.End != "2026-12-03" || got.Days != 3 {
		t.Errorf("window %s..%s (%d days)", got.Start, got.End, got.Days)
	}
}

func TestAWindowWithAnEmptyDayIsRefused(t *testing.T) {
	var rows []Row
	for _, d := range []string{"2026-12-14", "2026-12-15", "2026-12-16", "2026-12-18", "2026-12-19", "2026-12-20"} {
		rows = append(rows, Row{"A", d, nonceA, "other:1:0:0"})
	}
	_, err := Compute(rows, "2026-12-20", 7, "2026-12-21")
	var short *WindowError
	if !errors.As(err, &short) || short.Days != 7 || short.Have != 6 {
		t.Fatalf("want a *WindowError with 6 of 7 days, got %v", err)
	}
	if !strings.Contains(err.Error(), "only 6 of 7 days") {
		t.Errorf("message %q", err)
	}
}

func TestTodayIsNeverInTheWindow(t *testing.T) {
	rows := []Row{{"A", today, nonceA, "other:1:0:0"}}
	_, err := Compute(rows, today, 1, today)
	var short *WindowError
	if !errors.As(err, &short) {
		t.Fatalf("a window ending today must be refused, got %v", err)
	}
}

func TestABadRowIsCountedNotSummedAndGivesNoDay(t *testing.T) {
	_, err := Compute([]Row{{"A", day, nonceA, "nope:1:0:0"}}, day, 1, today)
	var short *WindowError
	if !errors.As(err, &short) || short.Have != 0 {
		t.Fatalf("a day with only a bad row has no report: %v", err)
	}
	got := one(t, []Row{{"A", day, nonceA, "nope:1:0:0"}, {"B", day, nonceA, "search_cars:2:0:0"}})
	if got.BadRows != 1 || got.PerCapability["search_cars"] != (Count{2, 0, 0}) || len(got.PerCapability) != 1 {
		t.Errorf("bad rows %d, per capability %v", got.BadRows, got.PerCapability)
	}
}

func TestNDJSONKeepsTrvlUsageOnly(t *testing.T) {
	file := strings.Join([]string{
		`{"project":"trvl","event":"heartbeat","version":"1.33.0","runtime":"linux/amd64","install_id":"x","install_date":"","machine_id":""}`,
		`{"project":"other","event":"usage","install_id":"i","usage_day":"2026-12-03","usage_nonce":"aaaaaaaaaaaaaaaa","usage":"other:1:0:0"}`,
		``,
		`{"project":"trvl","event":"usage","install_id":"i1","usage_day":"2026-12-03","usage_nonce":"aaaaaaaaaaaaaaaa","usage":"search_cars:2:0:0"}`,
	}, "\n")
	rows, err := ReadNDJSON(strings.NewReader(file))
	if err != nil || len(rows) != 1 || rows[0] != (Row{"i1", "2026-12-03", "aaaaaaaaaaaaaaaa", "search_cars:2:0:0"}) {
		t.Fatalf("rows %v, err %v", rows, err)
	}
	if _, err := ReadNDJSON(strings.NewReader("{not json}\n")); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("a malformed line must name its line: %v", err)
	}
}

// The readout must read every usage string the receiver accepts: the shared
// corpus of both receivers is the reference (a stricter readout would drop
// real data without a word).
func TestEveryUsageStringTheCorpusAcceptsIsRead(t *testing.T) {
	raw, err := os.ReadFile("../../workers/heartbeat/contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name   string `json:"name"`
		Body   string `json:"body"`
		Status int    `json:"status"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, c := range cases {
		if c.Status != 204 {
			continue
		}
		var body map[string]any
		if json.Unmarshal([]byte(c.Body), &body) != nil || body["event"] != "usage" {
			continue
		}
		usage, _ := body["usage"].(string)
		if _, ok := ParseUsage(usage); !ok {
			t.Errorf("%s: the receiver accepts %q, the readout does not", c.Name, usage)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("the corpus holds no accepted usage row: the test checks nothing")
	}
}

// The readout consumes rows the receivers already accepted, and those can
// belong to any reporting project, so it must validate against the union of
// every project's approved capabilities -- not against trvl's list alone.
func TestParseUsageAcceptsEveryReportingProject(t *testing.T) {
	if _, ok := ParseUsage("ipv6_bypass:4:0:1"); !ok {
		t.Fatal("the readout rejects a nowifi technique row the receiver accepts")
	}
	if _, ok := ParseUsage("search_flights:3:1:1"); !ok {
		t.Fatal("the readout rejects a trvl row it always accepted")
	}
	if _, ok := ParseUsage("search_flights:3:1:1,ipv6_bypass:2:0:0"); !ok {
		t.Fatal("the readout rejects a mixed trvl and nowifi row")
	}
	if _, ok := ParseUsage("not_a_tool:1:0:0"); ok {
		t.Fatal("the readout parses a capability no project may report")
	}
}
