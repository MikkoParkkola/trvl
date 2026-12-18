package main

import (
	"fmt"
	"strings"
	"testing"
)

// MIK-11474: the state comment and the alert say WHY a probe is blocked, so one
// Google refusal that blinds five probes reads as one cause. The reason travels in the
// nights file after a tab; a file without it (the old shape) still works.

func rowOf(comment, name string) string {
	for _, l := range strings.Split(comment, "\n") {
		if strings.HasPrefix(l, "| "+name+" |") {
			return l
		}
	}
	return ""
}

func TestStateCommentShowsTheLatestReason(t *testing.T) {
	first := runWith(t, "2026-12-01", "blocked a.X\tgoogle-refusal\nblocked a.Y\ttransient\n", nil)
	if !strings.Contains(first.Comment, "latest reason") {
		t.Errorf("the table has no reason column: %q", first.Comment)
	}
	if got := rowOf(first.Comment, "a.X"); got != "| a.X | 1 | google-refusal |" {
		t.Errorf("row a.X = %q", got)
	}
	if got := rowOf(first.Comment, "a.Y"); got != "| a.Y | 1 | transient |" {
		t.Errorf("row a.Y = %q", got)
	}
	// The reason changes during a streak: the latest wins; a probe absent from the
	// night holds its count and its reason.
	second := runWith(t, "2026-12-02", "blocked a.X\trate-limited\n", &first.Comment)
	if got := rowOf(second.Comment, "a.X"); got != "| a.X | 2 | rate-limited |" {
		t.Errorf("row a.X after a new reason = %q", got)
	}
	if got := rowOf(second.Comment, "a.Y"); got != "| a.Y | 1 | transient |" {
		t.Errorf("row a.Y after an absent night = %q", got)
	}
}

func TestAlertGroupsProbesByTheirLatestReason(t *testing.T) {
	var nights strings.Builder
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&nights, "blocked flights.P%d\tgoogle-refusal\n", i)
	}
	nights.WriteString("blocked flights.P6\trate-limited\n")
	var state *string
	var alert string
	for _, d := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
		got := runWith(t, d, nights.String(), state)
		state, alert = &got.Comment, got.Alert
	}
	g := strings.Index(alert, "google-refusal (5):")
	r := strings.Index(alert, "rate-limited (1):")
	if g < 0 || r < 0 || g > r {
		t.Fatalf("alert lacks the two groups in order:\n%s", alert)
	}
	for i := 1; i <= 5; i++ {
		line := fmt.Sprintf("- flights.P%d: blocked on 3 observed nights", i)
		if at := strings.Index(alert, line); at < g || at > r {
			t.Errorf("%q is not under the google-refusal group:\n%s", line, alert)
		}
	}
	if at := strings.Index(alert, "- flights.P6: blocked on 3 observed nights"); at < r {
		t.Errorf("P6 is not under the rate-limited group:\n%s", alert)
	}
}

// A state comment written before this change (no reasons) is read as it was and the
// counts continue; the first reason arrives with the next night.
func TestAnOldStateCommentKeepsCountingAndGainsAReason(t *testing.T) {
	old := `<!-- probe-blind v1 {"last":"2026-12-01","counts":{"a.B":2}} -->` + "\nprobe-blind state\n"
	got := runWith(t, "2026-12-02", "blocked a.B\tgoogle-refusal\n", &old)
	if len(got.Warnings) != 0 {
		t.Errorf("warnings = %v", got.Warnings)
	}
	if !strings.Contains(got.Alert, "3 observed nights") || !strings.Contains(got.Alert, "google-refusal") {
		t.Errorf("alert = %q", got.Alert)
	}
	if row := rowOf(got.Comment, "a.B"); row != "| a.B | 3 | google-refusal |" {
		t.Errorf("row = %q", row)
	}
}

// A night file in the old shape, with no reasons anywhere, keeps the old alert: no
// group headings for a reason nobody gave.
func TestNightsWithoutReasonsKeepTheOldAlertShape(t *testing.T) {
	var state *string
	var alert string
	for _, d := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
		got := runWith(t, d, "blocked a.B\n", state)
		state, alert = &got.Comment, got.Alert
	}
	if strings.Contains(alert, "unknown (") || !strings.Contains(alert, "- a.B: blocked on 3 observed nights") {
		t.Errorf("alert = %q", alert)
	}
}

// A reason that is not one of the usual words is kept short and cannot break the
// table row: no extra column separators, no backticks, no line breaks.
func TestAnUnusualReasonCannotBreakTheTable(t *testing.T) {
	got := runWith(t, "2026-12-01", "blocked a.B\tx|y`z "+strings.Repeat("w", 80)+"\n", nil)
	row := rowOf(got.Comment, "a.B")
	if row == "" || strings.Count(row, "|") != 4 || strings.Contains(row, "`") {
		t.Fatalf("row = %q", row)
	}
	cells := strings.Split(strings.Trim(row, "| "), " | ")
	if len(cells) != 3 || len([]rune(cells[2])) > 40 {
		t.Errorf("reason cell = %q, want at most 40 characters", cells[len(cells)-1])
	}
}

// A state comment written by the new version still reads in a reader that knows
// nothing of reasons: the extra field is ignored and the counts are intact.
func TestAnExtraReasonsFieldDoesNotHideTheCounts(t *testing.T) {
	body := `<!-- probe-blind v1 {"last":"2026-12-01","counts":{"a.B":4},"reasons":{"a.B":"transient"}} -->`
	s, warns := ParseState(body, true)
	if len(warns) != 0 || s.Counts["a.B"] != 4 || s.Restarted {
		t.Errorf("state = %+v warnings %v", s, warns)
	}
}

// Each group heading and its list are separate Markdown blocks: a blank line after the
// heading and one before the next heading (GitHub would fold a heading that follows a
// list item into that item).
func TestAlertGroupsAreSeparatedByBlankLines(t *testing.T) {
	var state *string
	var alert string
	for _, d := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
		got := runWith(t, d, "blocked a.X\tgoogle-refusal\nblocked a.Y\trate-limited\n", state)
		state, alert = &got.Comment, got.Alert
	}
	want := "probe-blind, night of 2026-12-03:\n\n" +
		"google-refusal (1):\n\n- a.X: blocked on 3 observed nights\n\n" +
		"rate-limited (1):\n\n- a.Y: blocked on 3 observed nights"
	if alert != want {
		t.Errorf("alert =\n%q\nwant\n%q", alert, want)
	}
}

// A probe that is blocked tonight with no reason given does not keep an old one: the
// alert and the row must not blame yesterday's cause.
func TestABlockedNightWithoutAReasonClearsTheOldOne(t *testing.T) {
	first := runWith(t, "2026-12-01", "blocked a.X\tgoogle-refusal\n", nil)
	second := runWith(t, "2026-12-02", "blocked a.X\n", &first.Comment)
	if row := rowOf(second.Comment, "a.X"); row != "| a.X | 2 | unknown |" {
		t.Errorf("row = %q, want the reason cleared", row)
	}
	third := runWith(t, "2026-12-03", "blocked a.X\n", &second.Comment)
	if strings.Contains(third.Alert, "google-refusal") {
		t.Errorf("alert names an old reason: %q", third.Alert)
	}
}

// A reason that reads like the recovery group (the old heading word "recovered", or the
// new one, "passed again") is still a blocked probe's reason: it never lands in the
// recovery group, and a probe that really recovered never lands in its group.
func TestAReasonCalledLikeTheRecoveryGroupStaysBlocked(t *testing.T) {
	for _, reason := range []string{"passed again", "recovered"} {
		t.Run(reason, func(t *testing.T) {
			nights := []string{
				"blocked a.Z\tgoogle-refusal\n",
				"blocked a.X\t" + reason + "\nblocked a.Z\tgoogle-refusal\n",
				"blocked a.X\t" + reason + "\nblocked a.Z\tgoogle-refusal\n",
				"passed a.Z\nblocked a.X\t" + reason + "\n",
			}
			var state *string
			var alert string
			for i, text := range nights {
				got := runWith(t, "2026-12-0"+string(rune('1'+i)), text, state)
				state, alert = &got.Comment, got.Alert
			}
			hx := strings.Index(alert, reason+" (1):")
			hz := strings.LastIndex(alert, "passed again (1):")
			x := strings.Index(alert, "- a.X: blocked on 3 observed nights")
			z := strings.Index(alert, "- a.Z: recovered")
			if hx < 0 || hz < 0 || hx == hz || x < hx || x > hz || z < hz {
				t.Fatalf("the blocked probe and the recovered one are not in separate groups:\n%s", alert)
			}
		})
	}
}

// A literal reason "no reason given" and a probe with no reason at all are different
// groups: the label for a missing reason is chosen when printing, not part of the key.
func TestALiteralNoReasonGivenDoesNotMergeWithNoReason(t *testing.T) {
	var state *string
	var alert string
	for _, d := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
		got := runWith(t, d, "blocked a.X\tno reason given\nblocked a.Y\nblocked a.Z\tgoogle-refusal\n", state)
		state, alert = &got.Comment, got.Alert
	}
	if n := strings.Count(alert, "no reason given (1):"); n != 2 {
		t.Errorf("want two separate groups headed no reason given (1), found %d:\n%s", n, alert)
	}
}

// A stored reason cannot add markup: links, HTML, emphasis, headings, list marks and
// table breaks are all neutralised, and it starts with a letter.
func TestAReasonCannotAddMarkup(t *testing.T) {
	for _, bad := range []string{"[x](http://e.test)<b>y</b>", "**bold** words", "# heading", "- item", "1. item", "~~gone~~ _it_ ![i](p)"} {
		got := runWith(t, "2026-12-01", "blocked a.B\t"+bad+"\n", nil)
		row := rowOf(got.Comment, "a.B")
		cells := strings.Split(strings.Trim(row, "| "), " | ")
		if row == "" || len(cells) != 3 {
			t.Fatalf("bad reason %q: row = %q", bad, row)
		}
		reason := cells[2]
		if strings.ContainsAny(reason, "[]<>*#~_!`|\\") {
			t.Errorf("bad reason %q kept markup: %q", bad, reason)
		}
		if reason != "" && reason != "unknown" && !(reason[0] >= 'a' && reason[0] <= 'z' || reason[0] >= 'A' && reason[0] <= 'Z') {
			t.Errorf("bad reason %q does not start with a letter: %q", bad, reason)
		}
	}
}
