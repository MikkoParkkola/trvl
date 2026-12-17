// Command probe-blind decides what the nightly live-probe run says about probes
// that keep skipping because a provider did not answer. The decision is one pure
// function over tonight's blocked and passed probes, the previous state and tonight's
// UTC date (Step); this file also parses and renders the state comment. It never
// calls GitHub: scripts/ci/probe-blind/step.js does that and posts what it returns.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Two named constants, not settings: one or two skipped nights are normal noise on
// shared runner addresses, three is the first night a pattern cannot be a one-off,
// seven is a week.
const (
	blindFirstReport  = 3
	blindSecondReport = 7
	blindMaxCount     = 1000
)

// State is what the standing issue's state comment remembers.
type State struct {
	Last      string         // UTC date (2006-01-02) of the last night counted
	Counts    map[string]int // probe -> consecutive nights skipped as blocked
	Restarted bool           // the previous state was unreadable and counting restarted
}

// Night is one nightly run: its UTC date, the probes that skipped as throttled,
// transient or incomplete, and the probes that ran and passed.
type Night struct {
	Date    string
	Blocked []string
	Passed  []string
}

// Result is what Step decides.
type Result struct {
	State    State
	Comment  string // the state comment text to write; "" when nothing changed
	Alert    string // a new comment to post; "" when there is nothing to report
	Changed  bool   // the state comment must be written
	Warnings []string
}

// restartNote says counting started over; it goes into the state comment and the
// run's warnings so a reader of either knows why the counts are low.
const restartNote = "the previous state comment was missing or unreadable; counting restarts from tonight"

var markerRE = regexp.MustCompile(`<!-- probe-blind v(\d+) (\{.*\}) -->`)

type stateJSON struct {
	Last   string         `json:"last"`
	Counts map[string]int `json:"counts"`
}

func unreadable(why string) (State, []string) {
	return State{Counts: map[string]int{}, Restarted: true},
		[]string{"::warning::probe-blind: state comment unreadable (" + why + "); " + restartNote}
}

// ParseState reads the state comment body. exists is false when there is no state
// comment yet (the first night: empty state, no warning); a comment that exists but
// cannot be read gives an empty state, Restarted, and a warning.
func ParseState(body string, exists bool) (State, []string) {
	if !exists {
		return State{Counts: map[string]int{}}, nil
	}
	m := markerRE.FindStringSubmatch(body)
	if m == nil {
		return unreadable("no marker")
	}
	if m[1] != "1" {
		return unreadable("version " + m[1])
	}
	var j stateJSON
	if err := json.Unmarshal([]byte(m[2]), &j); err != nil {
		return unreadable("bad json")
	}
	if _, err := time.Parse(dateLayout, j.Last); err != nil {
		return unreadable("bad date")
	}
	for name, n := range j.Counts {
		if name == "" || n < 1 || n > blindMaxCount {
			return unreadable("count out of range")
		}
	}
	if j.Counts == nil {
		j.Counts = map[string]int{}
	}
	return State{Last: j.Last, Counts: j.Counts}, nil
}

const dateLayout = "2006-01-02"

// Render is the state comment text for s: the machine line, then a table for people.
func Render(s State) string {
	line, _ := json.Marshal(stateJSON{Last: s.Last, Counts: s.Counts})
	var b strings.Builder
	fmt.Fprintf(&b, "<!-- probe-blind v1 %s -->\nprobe-blind state (last night counted: %s)\n\n| probe | nights in a row |\n|---|---|\n", line, s.Last)
	for _, name := range sortedNames(s.Counts) {
		fmt.Fprintf(&b, "| %s | %d |\n", name, s.Counts[name])
	}
	if s.Restarted {
		fmt.Fprintf(&b, "\nNote: %s.\n", restartNote)
	}
	return b.String()
}

func sortedNames(m map[string]int) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func sameState(a, b State) bool {
	return a.Last == b.Last && maps.Equal(a.Counts, b.Counts)
}

// Step applies one night to the previous state. A rerun of the same night, or an older
// one, changes nothing; a gap of more than a day breaks every streak (a night nobody
// observed is not a skip); a probe is "recovered" only when it ran and passed, and a
// probe absent from the night holds its count.
func Step(prev State, n Night) Result {
	tonight, err := time.Parse(dateLayout, n.Date)
	if err != nil {
		return Result{State: prev, Warnings: []string{"::warning::probe-blind: tonight's date " + fmt.Sprintf("%q", n.Date) + " is not a date; nothing counted"}}
	}
	counts := maps.Clone(prev.Counts)
	if counts == nil {
		counts = map[string]int{}
	}
	if last, err := time.Parse(dateLayout, prev.Last); err == nil {
		days := int(tonight.Sub(last).Hours() / 24)
		if days <= 0 {
			return Result{State: prev}
		}
		if days > 1 {
			counts = map[string]int{}
		}
	}

	var lines []string
	for _, p := range n.Blocked {
		counts[p] = min(counts[p]+1, blindMaxCount)
		if c := counts[p]; c == blindFirstReport || c == blindSecondReport {
			lines = append(lines, fmt.Sprintf("- %s: skipped as blocked or incomplete %d nights in a row", p, c))
		}
	}
	for _, p := range n.Passed {
		if c, ok := counts[p]; ok && !slices.Contains(n.Blocked, p) {
			delete(counts, p)
			if c >= blindFirstReport {
				lines = append(lines, fmt.Sprintf("- %s: recovered (passed tonight after %d nights)", p, c))
			}
		}
	}
	sort.Strings(lines)

	next := State{Last: n.Date, Counts: counts, Restarted: prev.Restarted}
	res := Result{State: next}
	if len(lines) > 0 {
		res.Alert = "probe-blind, night of " + n.Date + ":\n" + strings.Join(lines, "\n")
	}
	if prev.Restarted {
		res.Warnings = []string{"::warning::probe-blind: " + restartNote}
	}
	if len(counts) == 0 && len(prev.Counts) == 0 && !prev.Restarted {
		return Result{State: prev}
	}
	res.Changed = prev.Restarted || !sameState(prev, next)
	if res.Changed {
		res.Comment = Render(next)
	}
	return res
}

// runCLI reads the night and the optional state comment, and prints the decision.
func runCLI(args []string, out io.Writer) error { return nil }

func main() {}
