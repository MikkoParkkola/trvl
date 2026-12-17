package main

import (
	"os"
	"testing"
)

const nightsPkg = "github.com/x/trvl/internal/flights"

// A probe that FAILED is in neither list, even when a sibling subtest skipped as
// blocked: a failure is alerted on its own, and must not feed a blocked streak.
func TestFailedProbeIsInNeitherList(t *testing.T) {
	rep, err := classify(streamEvents(t,
		event{Action: "output", Package: nightsPkg, Test: "TestAllianceProbe/STAR", Output: "    x_test.go:2: skip reason: transient provider noise (not a regression): 429\n"},
		event{Action: "skip", Package: nightsPkg, Test: "TestAllianceProbe/STAR"},
		event{Action: "fail", Package: nightsPkg, Test: "TestAllianceProbe/ONEWORLD"},
		event{Action: "fail", Package: nightsPkg, Test: "TestAllianceProbe"},
	), "1")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Nights != "" {
		t.Errorf("nights = %q, want none", rep.Nights)
	}
}

// A parent whose subtests all passed is passed; one whose subtests all skipped for
// another reason ran nothing and is in neither list.
func TestSubtestParentsPassedOrSkipped(t *testing.T) {
	rep, err := classify(streamEvents(t,
		event{Action: "pass", Package: nightsPkg, Test: "TestBagsProbe/a"},
		event{Action: "pass", Package: nightsPkg, Test: "TestBagsProbe/b"},
		event{Action: "pass", Package: nightsPkg, Test: "TestBagsProbe"},
		event{Action: "output", Package: nightsPkg, Test: "TestFiltersProbe/a", Output: "    x_test.go:1: skip reason: set TRVL_TEST_LIVE_PROBES=1\n"},
		event{Action: "skip", Package: nightsPkg, Test: "TestFiltersProbe/a"},
		event{Action: "pass", Package: nightsPkg, Test: "TestFiltersProbe"},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	if want := "passed flights.TestBagsProbe\n"; rep.Nights != want {
		t.Errorf("nights = %q, want %q", rep.Nights, want)
	}
}

// The counter's input reaches the file the workflow reads, and a failure to write it
// is returned, not fatal: the classification must still finish.
func TestWriteNightsWritesTheFileAndReturnsFailures(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := writeNights("blocked flights.TestA\n"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("probe-nights.txt")
	if err != nil || string(got) != "blocked flights.TestA\n" {
		t.Fatalf("file = %q, err %v", got, err)
	}
	if err := os.Remove("probe-nights.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("probe-nights.txt", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeNights("x\n"); err == nil {
		t.Error("writing over a directory must return an error")
	}
}
