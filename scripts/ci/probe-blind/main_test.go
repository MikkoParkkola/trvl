package main

import (
	"strings"
	"testing"
)

const probe = "flights.TestUnitedCanaryProbe"

func blockedNight(date string, probes ...string) Night { return Night{Date: date, Blocked: probes} }

func fresh() State { return State{Counts: map[string]int{}} }

// run applies nights in order, returning every result.
func run(prev State, nights ...Night) []Result {
	var out []Result
	for _, n := range nights {
		r := Step(prev, n)
		out = append(out, r)
		prev = r.State
	}
	return out
}

// BLIND.1: a probe skipped three nights running is reported once, and again at seven;
// the other nights say nothing, and the count rises by one a night.
func TestStreakIsReportedAtThreeAndSeven(t *testing.T) {
	var nights []Night
	for _, d := range []string{"2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06", "2026-12-07"} {
		nights = append(nights, blockedNight(d, probe))
	}
	for i, r := range run(fresh(), nights...) {
		night := i + 1
		if got := r.State.Counts[probe]; got != night {
			t.Errorf("night %d: count = %d, want %d", night, got, night)
		}
		if !r.Changed {
			t.Errorf("night %d: the state comment must be written", night)
		}
		wantAlert := night == 3 || night == 7
		if (r.Alert != "") != wantAlert {
			t.Errorf("night %d: alert = %q, want an alert: %v", night, r.Alert, wantAlert)
		}
		if wantAlert && (!strings.Contains(r.Alert, probe) || !strings.Contains(r.Alert, "blocked on "+string(rune('0'+night))+" observed nights")) {
			t.Errorf("night %d: alert %q lacks the probe or the night count", night, r.Alert)
		}
	}
}

// BLIND.2: a probe that ran and passed after a reported streak is reported as
// recovered and leaves the state; one that had not been reported recovers silently.
func TestRecoveryNeedsAPassAndResetsTheCount(t *testing.T) {
	week := []Night{
		blockedNight("2026-12-01", probe), blockedNight("2026-12-02", probe), blockedNight("2026-12-03", probe),
	}
	rs := run(fresh(), week...)
	r := Step(rs[2].State, Night{Date: "2026-12-04", Passed: []string{probe}})
	if !strings.Contains(r.Alert, "recovered") || !strings.Contains(r.Alert, probe) || !strings.Contains(r.Alert, "3 observed nights") {
		t.Errorf("recovery alert = %q", r.Alert)
	}
	if _, still := r.State.Counts[probe]; still || !r.Changed {
		t.Errorf("counts = %v changed = %v: the recovered probe must leave the state", r.State.Counts, r.Changed)
	}

	quiet := Step(rs[1].State, Night{Date: "2026-12-03", Passed: []string{probe}})
	if quiet.Alert != "" {
		t.Errorf("a probe never reported recovers silently, got %q", quiet.Alert)
	}
	if _, still := quiet.State.Counts[probe]; still {
		t.Errorf("counts = %v: the count must reset", quiet.State.Counts)
	}
}

// A probe absent from the night (not run, failed, or skipped for another reason) is
// unobserved, not recovered: its count is held and nothing is said.
func TestAbsentProbeHoldsItsCount(t *testing.T) {
	rs := run(fresh(), blockedNight("2026-12-01", probe), blockedNight("2026-12-02", probe), blockedNight("2026-12-03", probe), blockedNight("2026-12-04", probe))
	r := Step(rs[3].State, Night{Date: "2026-12-05"})
	if r.Alert != "" || r.State.Counts[probe] != 4 {
		t.Errorf("alert = %q count = %d, want no alert and a held count of 4", r.Alert, r.State.Counts[probe])
	}
}

// An unobserved night holds the count, so a failed alert is retried: the state that
// was not advanced (count 2, last night 12-02) meets the next observed night (12-04)
// and reaches the threshold instead of starting over.
func TestMissedNightHoldsTheStreakSoAFailedAlertIsRetried(t *testing.T) {
	rs := run(fresh(), blockedNight("2026-12-01", probe), blockedNight("2026-12-02", probe))
	r := Step(rs[1].State, blockedNight("2026-12-04", probe))
	if r.State.Counts[probe] != 3 || !strings.Contains(r.Alert, "blocked on 3 observed nights") {
		t.Errorf("count = %d alert = %q, want the threshold reached across the missed night", r.State.Counts[probe], r.Alert)
	}
}

// A recovery after a missed night is still reported: the reported streak is not lost.
func TestRecoveryAfterAMissedNightIsReported(t *testing.T) {
	rs := run(fresh(), blockedNight("2026-12-01", probe), blockedNight("2026-12-02", probe), blockedNight("2026-12-03", probe))
	r := Step(rs[2].State, Night{Date: "2026-12-06", Passed: []string{probe}})
	if !strings.Contains(r.Alert, "recovered") {
		t.Errorf("alert = %q, want a recovery", r.Alert)
	}
}

// A rerun of the same night counts nothing; an older night is ignored.
func TestRerunAndOlderNightChangeNothing(t *testing.T) {
	rs := run(fresh(), blockedNight("2026-12-01", probe), blockedNight("2026-12-02", probe))
	for _, date := range []string{"2026-12-02", "2026-11-30"} {
		r := Step(rs[1].State, blockedNight(date, probe))
		if r.Changed || r.Alert != "" || r.Comment != "" || r.State.Counts[probe] != 2 {
			t.Errorf("%s: changed=%v alert=%q count=%d, want nothing", date, r.Changed, r.Alert, r.State.Counts[probe])
		}
	}
}

// BLIND.3: a night with no skips and no old state writes nothing.
func TestQuietNightWritesNothing(t *testing.T) {
	r := Step(fresh(), Night{Date: "2026-12-01", Passed: []string{probe}})
	if r.Changed || r.Alert != "" || r.Comment != "" {
		t.Errorf("changed=%v alert=%q comment=%q, want nothing", r.Changed, r.Alert, r.Comment)
	}
}

// The count saturates at the parser's own limit, so the command can read its output.
func TestCountSaturatesAndStaysReadable(t *testing.T) {
	prev := State{Last: "2026-12-01", Counts: map[string]int{probe: blindMaxCount}}
	r := Step(prev, blockedNight("2026-12-02", probe))
	if r.State.Counts[probe] != blindMaxCount || r.Alert != "" {
		t.Errorf("count = %d alert = %q", r.State.Counts[probe], r.Alert)
	}
	back, warns := ParseState(Render(r.State), true)
	if len(warns) != 0 || back.Counts[probe] != blindMaxCount || back.Last != "2026-12-02" {
		t.Errorf("round trip: %+v warnings %v", back, warns)
	}
}
