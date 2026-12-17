// Command probe-blind decides what the nightly live-probe run says about probes
// that keep skipping because a provider did not answer. The decision is one pure
// function over tonight's blocked and passed probes, the previous state and tonight's
// UTC date (Step); this file also parses and renders the state comment. It never
// calls GitHub: scripts/ci/probe-blind/step.js does that and posts what it returns.
package main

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

// ParseState reads the state comment body. exists is false when there is no state
// comment yet (the first night: empty state, no warning); a comment that exists but
// cannot be read gives an empty state, Restarted, and a warning.
func ParseState(body string, exists bool) (State, []string) {
	return State{Counts: map[string]int{}}, nil
}

// Render is the state comment text for s.
func Render(s State) string { return "" }

// Step applies one night to the previous state.
func Step(prev State, n Night) Result { return Result{State: prev} }

func main() {}
