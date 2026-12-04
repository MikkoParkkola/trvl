package main

import (
	"strings"
	"testing"
)

// Provider output quoted into a public alert issue must not close its code
// block: a response containing ``` would otherwise turn the rest into live
// markdown (links, mentions) in the drift issue (threat review F2). A longer
// fence is no defence, since GitHub's renderer ignores fences past 255
// backticks, so backtick runs inside the output are defused instead.
func TestFailureSectionOutputCannotCloseItsFence(t *testing.T) {
	long := strings.Repeat("`", 300)
	logs := []string{"body: ```\n", "[click](https://example.invalid) @someone\n", long + " end\n"}
	got := failureSection(key{"github.com/x/trvl/internal/flights", "TestProbe"}, logs)
	if got[2] != "```" || got[4] != "```" {
		t.Fatalf("fences = %q / %q, want ```", got[2], got[4])
	}
	if strings.Contains(got[3], "```") {
		t.Fatalf("quoted output still holds a backtick run of three: %q", got[3])
	}
	if !strings.Contains(got[3], "[click](https://example.invalid) @someone") {
		t.Fatalf("output text lost: %q", got[3])
	}
}

// Output with no backtick run is quoted unchanged, so alerts without
// backticks stay byte-identical.
func TestFailureSectionLeavesPlainOutputAlone(t *testing.T) {
	got := failureSection(key{"github.com/x/trvl/internal/flights", "TestProbe"}, []string{"status 503 `x` ``y``\n"})
	if got[3] != "status 503 `x` ``y``" {
		t.Fatalf("output = %q", got[3])
	}
}
