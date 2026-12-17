package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// streamOf builds a go test -json stream in which one probe skips with the given
// output line.
func streamOf(t *testing.T, test, outputLine string) *strings.Reader {
	t.Helper()
	var sb strings.Builder
	for _, ev := range []event{
		{Action: "run", Package: "github.com/x/trvl/internal/flights", Test: test},
		{Action: "output", Package: "github.com/x/trvl/internal/flights", Test: test, Output: outputLine + "\n"},
		{Action: "skip", Package: "github.com/x/trvl/internal/flights", Test: test},
	} {
		b, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	return strings.NewReader(sb.String())
}

// A probe that skips because the search was partial or blocked is a throttled or
// transient skip: it counts in that group and is listed with the others. The skip
// text comes from the helper the probes call, so the two cannot drift apart.
func TestIncompleteSearchSkipCountsAsThrottled(t *testing.T) {
	for _, c := range []models.Completeness{
		{State: models.CompletenessPartial, Missing: []string{"google_flights", "skiplagged"}},
		{State: models.CompletenessBlocked, Missing: []string{"google_flights"}},
		{}, // a result that carries no state is read as incomplete too
	} {
		t.Run("state "+c.State, func(t *testing.T) {
			text := testutil.NotCompleteSkipText(c)
			if text == "" {
				t.Fatal("the helper gave no skip text for an incomplete search")
			}
			rep, err := classify(streamOf(t, "TestUnitedCanaryProbe", "    united_canary_probe_test.go:50: "+text), "0")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(rep.Summary, "- skipped: 1 (throttled/transient: 1)") {
				t.Errorf("summary = %q", rep.Summary)
			}
			if !strings.Contains(rep.Summary, "Throttled/transient skips") || !strings.Contains(rep.Summary, "TestUnitedCanaryProbe") {
				t.Errorf("the skip is not listed with the throttled skips: %q", rep.Summary)
			}
		})
	}
}

// A skip for any other reason stays out of the throttled group.
func TestOtherSkipIsNotThrottled(t *testing.T) {
	rep, err := classify(streamOf(t, "TestXProbe", "    x_test.go:1: skip reason: set TRVL_TEST_LIVE_PROBES=1"), "0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep.Summary, "- skipped: 1 (throttled/transient: 0)") {
		t.Errorf("summary = %q", rep.Summary)
	}
}
