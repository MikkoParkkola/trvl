package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type cliOut struct {
	Comment  string   `json:"comment"`
	Alert    string   `json:"alert"`
	Changed  bool     `json:"changed"`
	Warnings []string `json:"warnings"`
}

func runWith(t *testing.T, date, nights string, state *string) cliOut {
	t.Helper()
	dir := t.TempDir()
	nf := filepath.Join(dir, "probe-nights.txt")
	if err := os.WriteFile(nf, []byte(nights), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-date", date, "-nights", nf}
	if state != nil {
		sf := filepath.Join(dir, "state.md")
		if err := os.WriteFile(sf, []byte(*state), 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-state", sf)
	}
	var out bytes.Buffer
	if err := runCLI(args, &out); err != nil {
		t.Fatalf("runCLI: %v", err)
	}
	var got cliOut
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	return got
}

// The command prints the decision as JSON: the state comment, the alert, whether the
// state changed and the warnings. A week of nights through it ends in an alert on the
// third, with each night's comment fed back as the next night's state.
func TestCommandCarriesStateFromNightToNight(t *testing.T) {
	var state *string
	var alert string
	for _, d := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
		got := runWith(t, d, "blocked "+probe+"\npassed ground.TestX\n", state)
		if !got.Changed || got.Comment == "" {
			t.Fatalf("%s: changed=%v comment=%q", d, got.Changed, got.Comment)
		}
		state, alert = &got.Comment, got.Alert
	}
	if !strings.Contains(alert, "3 observed nights") || !strings.Contains(alert, probe) {
		t.Errorf("third night alert = %q", alert)
	}
}

// No state comment and nothing blocked: the decision writes nothing.
func TestCommandQuietFirstNight(t *testing.T) {
	got := runWith(t, "2026-12-01", "passed "+probe+"\n", nil)
	if got.Changed || got.Alert != "" || got.Comment != "" || len(got.Warnings) != 0 {
		t.Errorf("got %+v, want nothing", got)
	}
}

// A state file that exists but is garbage restarts with a warning, and the command
// still succeeds: the nightly job must not fail on it.
func TestCommandUnreadableStateWarns(t *testing.T) {
	garbage := "hand edited"
	got := runWith(t, "2026-12-02", "blocked "+probe+"\n", &garbage)
	if len(got.Warnings) == 0 || !strings.Contains(strings.Join(got.Warnings, "\n"), "restarts from tonight") {
		t.Errorf("warnings = %v", got.Warnings)
	}
	if !strings.Contains(got.Comment, "restarts from tonight") {
		t.Errorf("comment = %q", got.Comment)
	}
}

// A missing or unreadable input is a warning in the decision the command prints, so
// the wrapper cannot mistake a broken counter for a quiet night.
func TestFailureDecisionCarriesTheWarning(t *testing.T) {
	var got cliOut
	if err := json.Unmarshal([]byte(failureJSON(errors.New("open probe-nights.txt: no such file"))), &got); err != nil {
		t.Fatal(err)
	}
	if got.Changed || got.Alert != "" || len(got.Warnings) != 1 ||
		!strings.Contains(got.Warnings[0], "::warning::probe-blind:") || !strings.Contains(got.Warnings[0], "no such file") {
		t.Errorf("got %+v", got)
	}
}

// A line the command does not understand is a warning, not a failure.
func TestCommandOddNightsLineWarns(t *testing.T) {
	got := runWith(t, "2026-12-01", "blocked "+probe+"\nnonsense here\n", nil)
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0], "probe-blind") {
		t.Errorf("warnings = %v", got.Warnings)
	}
	if !got.Changed {
		t.Error("the understood line must still count")
	}
}
