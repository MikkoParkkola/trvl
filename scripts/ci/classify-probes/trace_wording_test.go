package main

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// MIK-11488: Google Flights refusals now say "blocked" and a skipped call says
// "not asked". The run artifact must record those phrases ahead of the generic
// skip marker on the same line, and the night must count as a Google refusal.
func TestTraceAndNightNameTheBlockedWording(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	for _, tc := range []struct{ phrase, line string }{
		{"google flights blocked the request", "google flights blocked the request (code 13); Google turns away automated flight searches"},
		{"google flights not asked", "google flights not asked: Google blocked an earlier request from this machine; retry after 03:47:40 UTC (in 900s)"},
	} {
		rep, err := classify(streamEvents(t,
			event{Action: "run", Package: pkg, Test: "TestBlockedProbe", Time: "2026-12-19T03:47:40Z"},
			event{Action: "output", Package: pkg, Test: "TestBlockedProbe", Time: "2026-12-19T03:47:41Z", Output: "    x_test.go:1: skip reason: transient provider noise: " + tc.line + "\n"},
			event{Action: "skip", Package: pkg, Test: "TestBlockedProbe", Time: "2026-12-19T03:47:42Z"},
		), "0")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(rep.Trace, `"marker":"`+tc.phrase+`"`) {
			t.Errorf("%s: trace marker is not the refusal phrase:\n%s", tc.phrase, rep.Trace)
		}
		if want := "blocked flights.TestBlockedProbe\tgoogle-refusal\n"; rep.Nights != want {
			t.Errorf("%s: nights = %q, want %q", tc.phrase, rep.Nights, want)
		}
	}
}

// An incomplete-search skip whose state is blocked and whose missing list names
// google is not a Google refusal: no refusal phrase was printed.
func TestIncompleteBlockedSummaryNamingGoogleIsNotARefusal(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	line := testutil.IncompleteSkipText(models.Completeness{State: models.CompletenessBlocked, Missing: []string{"google", "kiwi"}})
	rep, err := classify(streamEvents(t,
		event{Action: "output", Package: pkg, Test: "TestSummaryProbe", Output: "    x_test.go:1: " + line + "\n"},
		event{Action: "skip", Package: pkg, Test: "TestSummaryProbe"},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	if want := "blocked flights.TestSummaryProbe\tincomplete\n"; rep.Nights != want {
		t.Errorf("nights = %q, want %q", rep.Nights, want)
	}
}
