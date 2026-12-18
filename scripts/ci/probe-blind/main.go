// Command probe-blind decides what the nightly live-probe run says about probes
// that keep skipping because a provider did not answer. The decision is one pure
// function over tonight's blocked and passed probes, the previous state and tonight's
// UTC date (Step); this file also parses and renders the state comment. It never
// calls GitHub: scripts/ci/probe-blind/step.js does that and posts what it returns.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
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
	Last      string            // UTC date (2006-01-02) of the last night counted
	Counts    map[string]int    // probe -> consecutive nights skipped as blocked
	Reasons   map[string]string // probe -> reason of its latest blocked night (may be absent)
	Restarted bool              // the previous state was unreadable and counting restarted
}

// Night is one nightly run: its UTC date, the probes that skipped as throttled,
// transient or incomplete, why each did (when the run said), and the probes that ran
// and passed.
type Night struct {
	Date    string
	Blocked []string
	Reasons map[string]string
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
	Last    string            `json:"last"`
	Counts  map[string]int    `json:"counts"`
	Reasons map[string]string `json:"reasons,omitempty"`
}

// reasonMax bounds a stored reason; the nightly writes short category words, and
// anything else (a hand edit, a future wording) is cut and made safe for the table.
const reasonMax = 40

// cleanReason makes a reason one short plain line that cannot break a Markdown table
// row or add markup: only letters, digits and a few plain marks survive (everything
// else, control characters, pipes, backticks, asterisks, hashes, becomes a space, with
// pipes shown as slashes and brackets and angle brackets as round brackets), and it
// starts with a letter so it cannot open a list or a heading.
func cleanReason(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '|':
			b.WriteByte('/')
		case r == '[' || r == '<':
			b.WriteByte('(')
		case r == ']' || r == '>':
			b.WriteByte(')')
		case unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" -.,:()/'", r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	out := strings.TrimLeftFunc(b.String(), func(r rune) bool { return !unicode.IsLetter(r) })
	out = strings.TrimSpace(out)
	if r := []rune(out); len(r) > reasonMax {
		out = strings.TrimSpace(string(r[:reasonMax]))
	}
	return out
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
	all := markerRE.FindAllStringSubmatch(body, -1)
	if len(all) == 0 {
		return unreadable("no marker")
	}
	if len(all) > 1 {
		return unreadable("more than one marker")
	}
	m := all[0]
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
	if j.Counts == nil {
		return unreadable("counts missing")
	}
	for name, n := range j.Counts {
		if name == "" || n < 1 || n > blindMaxCount {
			return unreadable("count out of range")
		}
	}
	reasons := map[string]string{}
	for name, why := range j.Reasons {
		if _, counted := j.Counts[name]; counted {
			if clean := cleanReason(why); clean != "" {
				reasons[name] = clean
			}
		}
	}
	return State{Last: j.Last, Counts: j.Counts, Reasons: reasons}, nil
}

const dateLayout = "2006-01-02"

// Render is the state comment text for s: the machine line, then a table for people.
func Render(s State) string {
	line, _ := json.Marshal(stateJSON{Last: s.Last, Counts: s.Counts, Reasons: s.Reasons})
	var b strings.Builder
	fmt.Fprintf(&b, "<!-- probe-blind v1 %s -->\nprobe-blind state (last night counted: %s)\n\n| probe | observed blocked nights | latest reason |\n|---|---|---|\n", line, s.Last)
	for _, name := range sortedNames(s.Counts) {
		why := s.Reasons[name]
		if why == "" {
			why = "unknown"
		}
		fmt.Fprintf(&b, "| %s | %d | %s |\n", name, s.Counts[name], cleanReason(why))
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
	return a.Last == b.Last && maps.Equal(a.Counts, b.Counts) && maps.Equal(a.Reasons, b.Reasons)
}

// Step applies one night to the previous state. A rerun of the same night, or an older
// one, changes nothing. Counts rise only on nights a probe was observed blocked: an
// unobserved night (a missed run, a failed alert write that left the state behind)
// holds them, so a missed alert is retried instead of lost. A probe is "recovered"
// only when it ran and passed, and a probe absent from the night holds its count.
func Step(prev State, n Night) Result {
	tonight, err := time.Parse(dateLayout, n.Date)
	if err != nil {
		return Result{State: prev, Warnings: []string{"::warning::probe-blind: tonight's date " + fmt.Sprintf("%q", n.Date) + " is not a date; nothing counted"}}
	}
	counts := maps.Clone(prev.Counts)
	if counts == nil {
		counts = map[string]int{}
	}
	if last, err := time.Parse(dateLayout, prev.Last); err == nil && !tonight.After(last) {
		return Result{State: prev}
	}

	reasons := maps.Clone(prev.Reasons)
	if reasons == nil {
		reasons = map[string]string{}
	}

	var items []alertItem
	for _, p := range n.Blocked {
		counts[p] = min(counts[p]+1, blindMaxCount)
		if why := n.Reasons[p]; why != "" {
			reasons[p] = why // the latest reason wins
		} else {
			delete(reasons, p) // blocked tonight with no reason given: an old one must not stand in
		}
		if c := counts[p]; c == blindFirstReport || c == blindSecondReport {
			items = append(items, alertItem{reason: reasons[p], line: fmt.Sprintf("- %s: blocked on %d observed nights", p, c)})
		}
	}
	for _, p := range n.Passed {
		if c, ok := counts[p]; ok && !slices.Contains(n.Blocked, p) {
			delete(counts, p)
			delete(reasons, p)
			if c >= blindFirstReport {
				items = append(items, alertItem{recovered: true, line: fmt.Sprintf("- %s: recovered (passed tonight after %d observed nights)", p, c)})
			}
		}
	}

	next := State{Last: n.Date, Counts: counts, Reasons: reasons, Restarted: prev.Restarted}
	res := Result{State: next}
	if alert := renderAlert(items); alert != "" {
		res.Alert = "probe-blind, night of " + n.Date + ":\n" + alert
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

// runCLI reads the night and the optional state comment, and prints the decision as
// JSON. Input it cannot use is a warning in the output, never an error: the nightly
// job must not fail on the counter. Only a missing -date or -nights file is an error.
func runCLI(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("probe-blind", flag.ContinueOnError)
	date := fs.String("date", "", "UTC date of tonight's run (2006-01-02)")
	nightsFile := fs.String("nights", "", "probe-nights.txt written by classify-probes")
	stateFile := fs.String("state", "", "body of the state comment; leave out when there is none")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *date == "" || *nightsFile == "" {
		return errors.New("probe-blind: -date and -nights are required")
	}
	raw, err := os.ReadFile(filepath.Clean(*nightsFile)) // #nosec G304 G703 -- the workflow names the file classify-probes just wrote.
	if err != nil {
		return err
	}
	night, warns := parseNights(*date, string(raw))
	prev, parseWarns := State{Counts: map[string]int{}}, []string(nil)
	if *stateFile != "" {
		body, err := os.ReadFile(filepath.Clean(*stateFile)) // #nosec G304 G703 -- the workflow wrote this file from the state comment.
		if err != nil {
			return err
		}
		prev, parseWarns = ParseState(string(body), true)
	}
	res := Step(prev, night)
	res.Warnings = append(append(warns, parseWarns...), res.Warnings...)
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	return json.NewEncoder(out).Encode(map[string]any{
		"comment": res.Comment, "alert": res.Alert, "changed": res.Changed, "warnings": res.Warnings,
	})
}

// recoveredHeading is the alert heading for probes that passed again.
const recoveredHeading = "passed again"

// alertItem is one alert line with its group: a blocked probe belongs to its latest
// reason ("" when none was given), a recovered one to the recovery group. Recovery is
// its own flag, so a reason that reads like the recovery heading can never join it.
type alertItem struct {
	reason    string
	recovered bool
	line      string
}

// renderAlert lists the night's alert lines. When any blocked probe came with a reason
// the lines are grouped under "<reason> (<n>):" headings, alphabetically with the
// recovery group last, so probes that share a cause read as one; each heading and each
// list has a blank line around it so GitHub shows them as separate blocks. With no
// reason anywhere (the old nights file) the list is the plain sorted lines it always was.
func renderAlert(items []alertItem) string {
	if len(items) == 0 {
		return ""
	}
	grouped := false
	for _, it := range items {
		if !it.recovered && it.reason != "" {
			grouped = true
		}
	}
	if !grouped {
		lines := make([]string, 0, len(items))
		for _, it := range items {
			lines = append(lines, it.line)
		}
		sort.Strings(lines)
		return strings.Join(lines, "\n")
	}
	type groupKey struct {
		recovered bool
		reason    string
	}
	by := map[groupKey][]string{}
	for _, it := range items {
		k := groupKey{it.recovered, it.reason}
		by[k] = append(by[k], it.line)
	}
	groups := make([]groupKey, 0, len(by))
	for k := range by {
		groups = append(groups, k)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].recovered != groups[j].recovered {
			return groups[j].recovered
		}
		return groups[i].reason < groups[j].reason
	})
	out := []string{""} // a blank line after the alert's first line starts the first group's own block
	for _, k := range groups {
		heading := k.reason
		switch {
		case k.recovered:
			heading = recoveredHeading
		case heading == "":
			heading = "no reason given"
		}
		sort.Strings(by[k])
		out = append(out, fmt.Sprintf("%s (%d):", heading, len(by[k])), "")
		out = append(out, by[k]...)
		out = append(out, "")
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

// parseNights reads "blocked <probe>[<TAB><reason>]" and "passed <probe>" lines; any
// other line is a warning and is skipped. A file without reasons is the old shape.
func parseNights(date, text string) (Night, []string) {
	n := Night{Date: date}
	var warns []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		kind, rest, ok := strings.Cut(line, " ")
		switch {
		case ok && kind == "blocked":
			probe, why, _ := strings.Cut(rest, "\t")
			probe = strings.TrimSpace(probe)
			n.Blocked = append(n.Blocked, probe)
			if why = cleanReason(why); why != "" {
				if n.Reasons == nil {
					n.Reasons = map[string]string{}
				}
				n.Reasons[probe] = why
			}
		case ok && kind == "passed":
			n.Passed = append(n.Passed, rest)
		default:
			warns = append(warns, fmt.Sprintf("::warning::probe-blind: ignored an unreadable line in probe-nights.txt: %q", line))
		}
	}
	return n, warns
}

// failureJSON is the decision printed when the command itself cannot run: nothing to
// write, and the reason as a warning.
func failureJSON(err error) string {
	b, _ := json.Marshal(map[string]any{
		"comment": "", "alert": "", "changed": false,
		"warnings": []string{"::warning::probe-blind: the counter could not run: " + err.Error()},
	})
	return string(b)
}

func main() {
	if err := runCLI(os.Args[1:], os.Stdout); err != nil {
		// An unusable invocation is a broken step, not a probe finding: the decision
		// carries it as a warning (the wrapper prints it) and the exit stays 0, so the
		// nightly job does not fail on it and the breakage is not silent.
		fmt.Println(failureJSON(err))
	}
}
