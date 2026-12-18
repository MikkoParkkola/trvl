package main

import (
	"encoding/json"
	"strings"
	"testing"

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
	Marker  string  `json:"marker"`
	Output  string  `json:"output"`
}

// The run artifact is an allowlist of go test -json: order and timing of every test
// event, and for an output line that holds a refusal or skip phrase ONLY the phrase
// (the "marker") and the time of the line, never the line. Provider text that shares a
// line with a phrase therefore never leaves the run.
func TestTraceKeepsOrderTimingAndMarkersOnly(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	rep, err := classify(streamEvents(t,
		event{Action: "start", Package: pkg, Time: "2026-12-18T03:47:30Z"},
		event{Action: "run", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:40Z"},
		event{Action: "output", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:41Z", Output: "    x_test.go:1: google_refused status=200 token=SECRET-VALUE cooldown_s=900\n"},
		event{Action: "output", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:42Z", Output: "token=SECRET-OTHER provider chatter\n"},
		event{Action: "output", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:43Z", Output: "    x_test.go:9: skip reason: because the provider said so https://p.test/?key=SECRET-URL\n"},
		event{Action: "output", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:43Z", Output: "the provider hit its rate_limit today\n"},
		event{Action: "skip", Package: pkg, Test: "TestAllianceProbe", Time: "2026-12-18T03:47:44Z", Elapsed: 4.25},
		event{Action: "pause", Package: pkg, Test: "TestOtherProbe", Time: "2026-12-18T03:47:45Z"},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rep.Trace, "SECRET") || strings.Contains(rep.Trace, "cooldown_s") {
		t.Errorf("the trace carries text of a provider line: %q", rep.Trace)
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
	wantActions := []string{"run", "output", "output", "output", "skip"}
	if len(got) != len(wantActions) {
		t.Fatalf("trace has %d events, want %d: %q", len(got), len(wantActions), rep.Trace)
	}
	for i, a := range wantActions {
		if got[i].Action != a || got[i].Test != "TestAllianceProbe" || got[i].Package != pkg {
			t.Errorf("event %d = %+v, want action %s of TestAllianceProbe", i, got[i], a)
		}
		if got[i].Output != "" {
			t.Errorf("event %d keeps text of the line: %+v", i, got[i])
		}
	}
	if got[0].Time != "2026-12-18T03:47:40Z" || got[4].Elapsed != 4.25 {
		t.Errorf("order or timing lost: %+v", got)
	}
	for i, want := range map[int]string{1: "google_refused", 2: "skip reason:", 3: "rate_limit"} {
		if got[i].Marker != want || got[i].Time == "" {
			t.Errorf("event %d marker = %q at %q, want %q with its time", i, got[i].Marker, got[i].Time, want)
		}
	}
}

// go test's own framing lines ("=== RUN TestX", "--- SKIP: TestX") carry test NAMES,
// which can say Google or Quota without any provider having refused anything: they
// never name a cause.
func TestGoTestFramingNeverNamesACause(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	rep, err := classify(streamEvents(t,
		event{Action: "output", Package: pkg, Test: "TestGoogleQuotaProbe", Output: "=== RUN   TestGoogleQuotaProbe\n"},
		event{Action: "output", Package: pkg, Test: "TestGoogleQuotaProbe", Output: "    x_test.go:1: skip reason: transient provider noise: try later\n"},
		event{Action: "output", Package: pkg, Test: "TestGoogleQuotaProbe", Output: "--- SKIP: TestGoogleQuotaProbe (0.10s)\n"},
		event{Action: "skip", Package: pkg, Test: "TestGoogleQuotaProbe"},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	if want := "blocked flights.TestGoogleQuotaProbe\ttransient\n"; rep.Nights != want {
		t.Errorf("nights = %q, want %q", rep.Nights, want)
	}
}

// The trace holds only these keys, whatever else a future change tries to add.
func TestTraceRecordsCarryOnlyTheAllowedKeys(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	rep, err := classify(streamEvents(t,
		event{Action: "run", Package: pkg, Test: "TestAProbe", Time: "2026-12-18T03:47:40Z"},
		event{Action: "output", Package: pkg, Test: "TestAProbe", Time: "2026-12-18T03:47:41Z", Output: "x quota refusal y\n"},
		event{Action: "skip", Package: pkg, Test: "TestAProbe", Time: "2026-12-18T03:47:42Z", Elapsed: 1.5},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"time": true, "action": true, "package": true, "test": true, "elapsed": true, "marker": true}
	for _, l := range strings.Split(strings.TrimSpace(rep.Trace), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not JSON: %q", l)
		}
		for k := range m {
			if !allowed[k] {
				t.Errorf("trace record %q has the key %q", l, k)
			}
		}
	}
}

// The cause is the strongest one stated on ANY line of a skip: a Google refusal logged
// on a line of its own counts even when another line is what made the skip blocked.
func TestCategoryIsRankedAcrossTheLinesOfASkip(t *testing.T) {
	const pkg = "github.com/x/trvl/internal/flights"
	rep, err := classify(streamEvents(t,
		event{Action: "output", Package: pkg, Test: "TestAProbe", Output: "    google_refused status=200 cooldown_s=900\n"},
		event{Action: "output", Package: pkg, Test: "TestAProbe", Output: "    x_test.go:1: skip reason: transient provider noise: try later\n"},
		event{Action: "skip", Package: pkg, Test: "TestAProbe"},
		event{Action: "output", Package: pkg, Test: "TestBProbe", Output: "    the providers hit a rate limit\n"},
		event{Action: "output", Package: pkg, Test: "TestBProbe", Output: "    x_test.go:1: skip reason: transient provider noise: try later\n"},
		event{Action: "skip", Package: pkg, Test: "TestBProbe"},
	), "0")
	if err != nil {
		t.Fatal(err)
	}
	want := "blocked flights.TestAProbe\tgoogle-refusal\nblocked flights.TestBProbe\trate-limited\n"
	if rep.Nights != want {
		t.Errorf("nights =\n%s\nwant\n%s", rep.Nights, want)
	}
}
