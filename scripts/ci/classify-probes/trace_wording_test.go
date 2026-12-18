package main

import (
	"strings"
	"testing"
)

// MIK-11488: the message for Google's wrb.fr status 13 no longer says "quota
// refusal", because nobody recorded that 13 means a quota. The run artifact must
// still carry a refusal-specific marker for the new wording, and the probe must
// still count as blocked by a Google refusal.
func TestTraceNamesTheRefusalInTheNewCode13Wording(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	line := "google flights refused the request (code 13, reason not published)\n"
	rep, err := classify(streamEvents(t,
		event{Action: "run", Package: pkg, Test: "TestNewWordingProbe", Time: "2026-12-19T03:47:40Z"},
		event{Action: "output", Package: pkg, Test: "TestNewWordingProbe", Time: "2026-12-19T03:47:41Z", Output: "    x_test.go:1: skip reason: transient provider noise: " + line},
		event{Action: "skip", Package: pkg, Test: "TestNewWordingProbe", Time: "2026-12-19T03:47:42Z"},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep.Trace, "refused the request") {
		t.Errorf("trace holds no marker for the new refusal wording:\n%s", rep.Trace)
	}
	if want := "blocked flights.TestNewWordingProbe\tgoogle-refusal\n"; rep.Nights != want {
		t.Errorf("nights = %q, want %q", rep.Nights, want)
	}
}
