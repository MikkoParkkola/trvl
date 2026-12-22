package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 5. A failed add and a hanging add both leave a distinguishable partial result in
// the temporary home; the live bytes stay unchanged, no backup, and the failure text
// carries the failed argv and the fake's stdout and stderr unchanged (item 11).
func TestCodexTight_FailedAndHangingAddLeaveTheLiveConfigAlone(t *testing.T) {
	for name, mode := range map[string]string{"add fails": "add-fail", "add hangs": "add-hang"} {
		t.Run(name, func(t *testing.T) {
			calls := installFakeCodex(t)
			t.Setenv("FAKE_CODEX_MODE", mode)
			if mode == "add-hang" {
				orig := codexDeadline
				codexDeadline = 2 * time.Second // slow, race-instrumented starts need room
				t.Cleanup(func() { codexDeadline = orig })
			}
			_, cfg := codexLive(t, codexFixtureCfg)
			err := runInstall("codex", false, false)
			if err == nil {
				t.Fatal("the install must fail")
			}
			sawAdd := false
			for _, c := range codexCalls(t, calls) {
				if strings.HasPrefix(c[1], "mcp add") {
					sawAdd = true
				}
			}
			if !sawAdd {
				t.Fatal("add never started")
			}
			if mode == "add-fail" {
				for _, want := range []string{`["mcp" "add" "trvl" "--"`, "stdout:\n  add stdout line  \n\n\nstderr:\nError: add exploded\n\n"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("the failure text lacks %q:\n%v", want, err)
					}
				}
			} else if !strings.Contains(err.Error(), "timed out") {
				t.Errorf("want a timeout, got %v", err)
			}
			if got := mustRead(t, cfg); got != codexFixtureCfg {
				t.Errorf("the live config shows the partial result: %q", got)
			}
			if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
				t.Errorf("a backup was published (%v)", statErr)
			}
		})
	}
}

// waitForFile waits for path to exist and returns when it was seen. The bound
// only keeps a broken run from hanging; it is not a timing assertion.
func waitForFile(t *testing.T, path string) time.Time {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return time.Now()
		}
	}
	t.Fatalf("%s never appeared", path)
	return time.Time{}
}

// 6. One shared deadline. The listing is held by the test, not by a sleep in the
// fake: the test sees the listing in progress, keeps it going for a stretch it
// chooses, then releases it, and add starts. The deadline is observed from the
// moment add is seen to start: with one shared budget the install fails when what
// is left of it runs out, so that is well under a full budget; with two separate
// budgets add would get all of it. A slower machine only makes the remainder
// smaller, so the check cannot fail by being slow; add that cannot start in time
// is reported as such.
func TestCodexTight_ListAndAddShareOneDeadline(t *testing.T) {
	const budget = 6 * time.Second
	const listing = 2 * time.Second // how long the test keeps the listing going
	calls := installFakeCodex(t)
	gate := t.TempDir()
	t.Setenv("FAKE_CODEX_MODE", "add-hang")
	t.Setenv("FAKE_CODEX_LIST_GATE", gate)
	orig := codexDeadline
	codexDeadline = budget
	t.Cleanup(func() { codexDeadline = orig })
	_, cfg := codexLive(t, codexFixtureCfg)

	result := make(chan error, 1)
	go func() { result <- runInstall("codex", false, false) }()

	listed := waitForFile(t, filepath.Join(gate, "listing"))
	time.Sleep(time.Until(listed.Add(listing)))
	if err := os.WriteFile(filepath.Join(gate, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	var addStarted time.Time
	for end := time.Now().Add(30 * time.Second); addStarted.IsZero() && time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		for _, c := range codexCalls(t, calls) {
			if strings.HasPrefix(c[1], "mcp add") {
				addStarted = time.Now()
			}
		}
	}
	err := <-result
	failed := time.Now()
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("want a timeout, got %v", err)
	}
	if addStarted.IsZero() {
		t.Fatal("add never started: the listing used the whole budget")
	}
	// Shared: add has at most budget-listing left. Separate: all of budget.
	if left := failed.Sub(addStarted); left > budget-listing/2 {
		t.Errorf("add ran %v after it started; one shared budget of %v with a %v listing leaves at most %v", left, budget, listing, budget-listing)
	}
	if mustRead(t, cfg) != codexFixtureCfg {
		t.Error("the live config changed")
	}
}
