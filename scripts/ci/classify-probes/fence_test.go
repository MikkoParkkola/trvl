package main

import (
	"strings"
	"testing"
)

// Provider output quoted into a public alert issue must not close its code
// block early: a response containing ``` would otherwise turn the rest into
// live markdown (links, mentions) in the drift issue (threat review F2).
func TestFailureSectionFenceOutlastsBackticksInOutput(t *testing.T) {
	logs := []string{"body: ```\n", "[click](https://example.invalid) @someone\n", "````` end\n"}
	got := failureSection(key{"github.com/x/trvl/internal/flights", "TestProbe"}, logs)
	open, close := got[2], got[4]
	if open != close {
		t.Fatalf("opening fence %q differs from closing fence %q", open, close)
	}
	if len(open) <= 5 || strings.Trim(open, "`") != "" {
		t.Fatalf("fence %q must be backticks longer than the longest run (5) in the output", open)
	}
	if strings.Contains(got[3], open) {
		t.Fatalf("output %q contains the fence %q", got[3], open)
	}
}

// Output with no backtick run keeps the plain three-backtick fence, so alerts
// without backticks are unchanged.
func TestFailureSectionPlainFenceWithoutBackticks(t *testing.T) {
	got := failureSection(key{"github.com/x/trvl/internal/flights", "TestProbe"}, []string{"status 503\n"})
	if got[2] != "```" || got[4] != "```" {
		t.Fatalf("fences = %q / %q, want ```", got[2], got[4])
	}
}
