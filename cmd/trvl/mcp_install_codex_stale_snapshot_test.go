package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// MIK-11428 test-seat tightenings, one test group each.

// 1. A live edit that lands while a Codex call is running must not be overwritten:
// the fake pauses inside add, the test edits the live file, and publishing rejects
// the stale snapshot.
func TestCodexTight_LiveEditDuringACodexCallIsNotOverwritten(t *testing.T) {
	installFakeCodex(t)
	_, cfg := codexLive(t, codexFixtureCfg)
	pauseDir := t.TempDir()
	t.Setenv("FAKE_CODEX_PAUSE_DIR", pauseDir)

	done := make(chan error, 1)
	go func() { done <- runInstall("codex", false, false) }()

	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(pauseDir, "paused")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the fake codex never reached the pause inside add")
		}
		time.Sleep(10 * time.Millisecond)
	}
	edited := codexFixtureCfg + "# edited while codex ran\n"
	if err := os.WriteFile(cfg, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pauseDir, "resume"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	err := <-done
	if err == nil || !strings.Contains(err.Error(), "changed while installing") {
		t.Fatalf("want the retry abort for a stale snapshot, got %v", err)
	}
	if got := mustRead(t, cfg); got != edited {
		t.Errorf("the live edit was lost: %q", got)
	}
	if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
		t.Errorf("a backup was published (%v)", statErr)
	}
}

// 2. After add changed the staged bytes, a final listing that fails, is not JSON, or
// omits trvl must publish nothing.
func TestCodexTight_FinalListingProblemsPublishNothing(t *testing.T) {
	for name, mode := range map[string]string{"fails": "fail", "not JSON": "badjson", "omits trvl": "omit"} {
		t.Run(name, func(t *testing.T) {
			installFakeCodex(t)
			t.Setenv("FAKE_CODEX_FINAL_LIST", mode)
			_, cfg := codexLive(t, codexFixtureCfg)
			if err := runInstall("codex", false, false); err == nil {
				t.Fatal("a bad final listing must stop the install")
			}
			if got := mustRead(t, cfg); got != codexFixtureCfg {
				t.Errorf("the live config changed: %q", got)
			}
			if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
				t.Errorf("a backup was published (%v)", statErr)
			}
		})
	}
}
