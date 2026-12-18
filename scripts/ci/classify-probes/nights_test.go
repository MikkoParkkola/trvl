package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

func streamEvents(t *testing.T, evs ...event) *strings.Reader {
	t.Helper()
	var sb strings.Builder
	for _, ev := range evs {
		b, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	return strings.NewReader(sb.String())
}

// The nightly writes one "blocked" or "passed" line per top-level probe for the
// probe-blind counter: blocked when a throttled, transient or incomplete-search skip
// sits under it (subtests included), passed when it ran and passed. Any other
// outcome (a skip for another reason, a failure) is in neither list.
func TestNightsListBlockedAndPassedProbes(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	incomplete := testutil.IncompleteSkipText(models.Completeness{State: models.CompletenessPartial, Missing: []string{"skiplagged"}})
	rep, err := classify(streamEvents(t,
		event{Action: "output", Package: pkg, Test: "TestUnitedCanaryProbe", Output: "    x_test.go:1: " + incomplete + "\n"},
		event{Action: "skip", Package: pkg, Test: "TestUnitedCanaryProbe"},
		event{Action: "output", Package: pkg, Test: "TestAllianceProbe/STAR", Output: "    x_test.go:2: skip reason: transient provider noise (not a regression): 429\n"},
		event{Action: "skip", Package: pkg, Test: "TestAllianceProbe/STAR"},
		event{Action: "pass", Package: pkg, Test: "TestAllianceProbe/ONEWORLD"},
		event{Action: "pass", Package: pkg, Test: "TestAllianceProbe"},
		event{Action: "pass", Package: pkg, Test: "TestFlightsProbe"},
		event{Action: "output", Package: pkg, Test: "TestBagsProbe", Output: "    x_test.go:3: skip reason: set TRVL_TEST_LIVE_PROBES=1\n"},
		event{Action: "skip", Package: pkg, Test: "TestBagsProbe"},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	want := "blocked flights.TestAllianceProbe\ttransient\nblocked flights.TestUnitedCanaryProbe\tincomplete\npassed flights.TestFlightsProbe\n"
	if rep.Nights != want {
		t.Errorf("nights =\n%s\nwant\n%s", rep.Nights, want)
	}
}
