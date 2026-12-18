package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// MIK-11474: the nights file names WHY each probe is blocked, as one of a closed set
// of categories, so a reader of the standing issue sees one cause where five probes
// were skipped by one Google refusal. Which skips count as blocked is unchanged (the
// three phrases of throttledSkips); only the category is new.
func TestNightsCarryTheBlockedCategory(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	skip := func(test, line string) []event {
		return []event{
			{Action: "output", Package: pkg, Test: test, Output: "    x_test.go:1: skip reason: " + line + "\n"},
			{Action: "skip", Package: pkg, Test: test},
		}
	}
	incomplete := testutil.IncompleteSkipText(models.Completeness{State: models.CompletenessPartial, Missing: []string{"skiplagged"}})
	var evs []event
	add := func(es []event) { evs = append(evs, es...) }
	add(skip("TestAllianceProbe", "transient provider noise: google flights quota refusal (code 13)"))
	add(skip("TestRoundTripProbe", "transient provider noise: providers are rate-limiting right now"))
	add(skip("TestIncompleteProbe", incomplete))
	add(skip("TestTransientProbe", "transient provider noise: status 429"))
	add(skip("TestOtherProbe", "provider throttled the request"))
	add(skip("TestAdvancedProbe/a", "Google throttled an earlier call in this run"))
	add(skip("TestMixedProbe/x", "transient provider noise: providers are rate-limiting"))
	add(skip("TestMixedProbe/y", "transient provider noise: google flights quota refusal (code 13)"))
	evs = append(evs, event{Action: "pass", Package: pkg, Test: "TestFlightsProbe"})

	rep, err := classify(streamEvents(t, evs...), "0")
	if err != nil {
		t.Fatal(err)
	}
	want := "blocked flights.TestAdvancedProbe\tgoogle-refusal\n" +
		"blocked flights.TestAllianceProbe\tgoogle-refusal\n" +
		"blocked flights.TestIncompleteProbe\tincomplete\n" +
		"blocked flights.TestMixedProbe\tgoogle-refusal\n" +
		"blocked flights.TestOtherProbe\tthrottled\n" +
		"blocked flights.TestRoundTripProbe\trate-limited\n" +
		"blocked flights.TestTransientProbe\ttransient\n" +
		"passed flights.TestFlightsProbe\n"
	if rep.Nights != want {
		t.Errorf("nights =\n%s\nwant\n%s", rep.Nights, want)
	}
}

// A skip whose text carries none of the three blocked phrases is not blocked, whatever
// else it says: the set of blocked probes did not change with the category.
func TestStandalonePhrasesAreStillNotBlocked(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	rep, err := classify(streamEvents(t,
		event{Action: "output", Package: pkg, Test: "TestAProbe", Output: "    x_test.go:1: skip reason: google_refused status=200\n"},
		event{Action: "skip", Package: pkg, Test: "TestAProbe"},
		event{Action: "output", Package: pkg, Test: "TestBProbe", Output: "    x_test.go:1: skip reason: the quota refusal came back\n"},
		event{Action: "skip", Package: pkg, Test: "TestBProbe"},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Nights != "" {
		t.Errorf("nights = %q, want none", rep.Nights)
	}
}

type traceLine struct {
	Time    string  `json:"time"`
	Action  string  `json:"action"`
	Package string  `json:"package"`
	Test    string  `json:"test"`
	Elapsed float64 `json:"elapsed"`
	Output  string  `json:"output"`
}

// The run artifact is an allowlist of go test -json: order and timing of every test
// event, and the output line only where it is a refusal or skip marker, cut to 300
// characters. Other output (provider diagnostics) never leaves the run.
func TestTraceKeepsOrderTimingAndMarkerLinesOnly(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	long := "    x_test.go:9: skip reason: transient provider noise: quota refusal " + strings.Repeat("é", 400) + "\n"
	rep, err := classify(streamEvents(t,
		event{Action: "start", Package: pkg, Time: "2026-12-18T03:47:30Z"},
		event{Action: "run", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:40Z"},
		event{Action: "output", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:41Z", Output: "    x_test.go:1: google_refused status=200 cooldown_s=900\n"},
		event{Action: "output", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:42Z", Output: "token=SECRET-VALUE other provider chatter\n"},
		event{Action: "output", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:43Z", Output: long},
		event{Action: "skip", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:44Z", Elapsed: 4.25},
		event{Action: "pause", Package: pkg, Test: "TestOtherProbe", Time: "2026-12-18T03:47:45Z"},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rep.Trace, "SECRET") {
		t.Errorf("the trace carries provider chatter: %q", rep.Trace)
	}
	var got []traceLine
	for _, l := range strings.Split(strings.TrimSpace(rep.Trace), "\n") {
		if l == "" {
			continue
		}
		var tl traceLine
		if err := json.Unmarshal([]byte(l), &tl); err != nil {
			t.Fatalf("trace line is not JSON: %q: %v", l, err)
		}
		got = append(got, tl)
	}
	wantActions := []string{"run", "output", "output", "skip"}
	if len(got) != len(wantActions) {
		t.Fatalf("trace has %d events, want %d: %q", len(got), len(wantActions), rep.Trace)
	}
	for i, a := range wantActions {
		if got[i].Action != a || got[i].Test != "TestAllianceProbe" || got[i].Package != pkg {
			t.Errorf("event %d = %+v, want action %s of TestAllianceProbe", i, got[i], a)
		}
	}
	if got[0].Time != "2026-12-18T03:47:40Z" || got[3].Elapsed != 4.25 {
		t.Errorf("order or timing lost: %+v", got)
	}
	if n := utf8.RuneCountInString(got[2].Output); n > 300 || n < 100 {
		t.Errorf("the long marker line has %d characters, want it cut to at most 300", n)
	}
}
