package main

import (
	"os"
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

// 6. One shared deadline: the list call spends part of the budget, add is seen to
// start, and the install returns within the shared budget (plus tolerance), well
// before two separate budgets would allow.
func TestCodexTight_ListAndAddShareOneDeadline(t *testing.T) {
	calls := installFakeCodex(t)
	t.Setenv("FAKE_CODEX_MODE", "add-hang")
	t.Setenv("FAKE_CODEX_LIST_DELAY_MS", "1500")
	orig := codexDeadline
	codexDeadline = 3 * time.Second
	t.Cleanup(func() { codexDeadline = orig })
	_, cfg := codexLive(t, codexFixtureCfg)
	start := time.Now()
	err := runInstall("codex", false, false)
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("want a timeout, got %v", err)
	}
	sawAdd := false
	for _, c := range codexCalls(t, calls) {
		if strings.HasPrefix(c[1], "mcp add") {
			sawAdd = true
		}
	}
	if !sawAdd {
		t.Error("add never started: the listing used the whole budget")
	}
	// Separate budgets would take about 1.5s + 3s; a shared one stops near 3s.
	if elapsed < 1500*time.Millisecond || elapsed > 4*time.Second {
		t.Errorf("elapsed %v is not within the one shared budget", elapsed)
	}
	if mustRead(t, cfg) != codexFixtureCfg {
		t.Error("the live config changed")
	}
}
