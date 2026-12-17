package main

import (
	"strings"
	"testing"
)

// No state comment yet is the normal first night: empty state, nothing to warn about.
func TestNoStateCommentIsNotAWarning(t *testing.T) {
	s, warns := ParseState("", false)
	if len(warns) != 0 || s.Restarted || len(s.Counts) != 0 {
		t.Errorf("state = %+v warnings %v", s, warns)
	}
}

// A state comment that was edited by hand into nonsense, or has another version, or
// holds a value out of range, starts clean and says so: a warning for the run summary
// and a restart note in the next state comment. The nightly job never fails on it.
func TestUnreadableStateRestartsWithAWarning(t *testing.T) {
	bad := map[string]string{
		"broken json":    "<!-- probe-blind v1 {oops -->",
		"wrong version":  `<!-- probe-blind v2 {"last":"2026-12-01","counts":{"a.B":3}} -->`,
		"no marker":      "someone typed this by hand",
		"zero count":     `<!-- probe-blind v1 {"last":"2026-12-01","counts":{"a.B":0}} -->`,
		"too large":      `<!-- probe-blind v1 {"last":"2026-12-01","counts":{"a.B":1001}} -->`,
		"bad date":       `<!-- probe-blind v1 {"last":"yesterday","counts":{"a.B":3}} -->`,
		"two markers":    "<!-- probe-blind v1 {\"last\":\"2026-12-01\",\"counts\":{\"a.B\":3}} -->\n<!-- probe-blind v1 {\"last\":\"2026-12-01\",\"counts\":{\"a.B\":1}} -->",
		"missing counts": `<!-- probe-blind v1 {"last":"2026-12-01"} -->`,
		"null counts":    `<!-- probe-blind v1 {"last":"2026-12-01","counts":null} -->`,
	}
	for name, body := range bad {
		t.Run(name, func(t *testing.T) {
			s, warns := ParseState(body, true)
			if !s.Restarted || len(s.Counts) != 0 {
				t.Fatalf("state = %+v, want empty and Restarted", s)
			}
			if len(warns) == 0 || !strings.Contains(strings.Join(warns, "\n"), "probe-blind") {
				t.Fatalf("warnings = %v, want one naming probe-blind", warns)
			}
			r := Step(s, blockedNight("2026-12-02", probe))
			if !strings.Contains(r.Comment, "restarts from tonight") {
				t.Errorf("state comment %q lacks the restart note", r.Comment)
			}
			if !strings.Contains(strings.Join(r.Warnings, "\n"), "restarts from tonight") {
				t.Errorf("warnings %v lack the restart message", r.Warnings)
			}
			if r.State.Counts[probe] != 1 {
				t.Errorf("count = %d, want 1 (restart)", r.State.Counts[probe])
			}
		})
	}
}

// A valid state comment is read back exactly as written, with its human table.
func TestStateRoundTripKeepsCounts(t *testing.T) {
	in := State{Last: "2026-12-05", Counts: map[string]int{"flights.TestA": 4, "ground.TestB": 1}}
	out := Render(in)
	if !strings.Contains(out, "flights.TestA") || !strings.Contains(out, "4") {
		t.Errorf("the comment lacks a human table: %q", out)
	}
	back, warns := ParseState(out, true)
	if len(warns) != 0 || back.Last != in.Last || back.Counts["flights.TestA"] != 4 || back.Counts["ground.TestB"] != 1 || back.Restarted {
		t.Errorf("round trip: %+v warnings %v", back, warns)
	}
}
