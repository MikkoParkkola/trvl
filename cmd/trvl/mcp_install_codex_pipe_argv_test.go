package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 7. A child that keeps an inherited output pipe open past the deadline cannot hold
// the installer: it returns within deadline + WaitDelay + tolerance.
func TestCodexTight_PipeHoldingChildPastTheDeadlineIsBounded(t *testing.T) {
	calls := installFakeCodex(t)
	hold := installPipeHolder(t)
	t.Setenv("FAKE_CODEX_MODE", "add-hang-orphan")
	orig := codexDeadline
	codexDeadline = 2 * time.Second // room for a slow, race-instrumented start
	t.Cleanup(func() { codexDeadline = orig })
	_, cfg := codexLive(t, codexFixtureCfg)
	start := time.Now()
	err := runInstall("codex", false, false)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("the install must fail")
	}
	// Both the add and the pipe holder really started before the deadline hit.
	sawAdd := false
	for _, c := range codexCalls(t, calls) {
		if strings.HasPrefix(c[1], "mcp add") {
			sawAdd = true
		}
	}
	if _, statErr := os.Stat(filepath.Join(hold, "child-started")); !sawAdd || statErr != nil {
		t.Fatalf("add started: %v, holder started: %v", sawAdd, statErr == nil)
	}
	if limit := codexDeadline + codexWaitDelay + 3*time.Second; elapsed > limit {
		t.Errorf("elapsed %v exceeds deadline + WaitDelay + tolerance (%v)", elapsed, limit)
	}
	if mustRead(t, cfg) != codexFixtureCfg {
		t.Error("the live config changed")
	}
}

// 8. Success: the logged argv equals the expected slice exactly, for an executable
// path with spaces and a tab; the live config equals the fake's staged output byte
// for byte.
func TestCodexTight_SuccessArgvAndBytes(t *testing.T) {
	calls := installFakeCodex(t)
	const awkward = "/opt/my tools/tr\tvl"
	orig := installBinaryPath
	installBinaryPath = func() (string, error) { return awkward, nil }
	t.Cleanup(func() { installBinaryPath = orig })
	_, cfg := codexLive(t, codexFixtureCfg)
	if err := runInstall("codex", false, false); err != nil {
		t.Fatal(err)
	}
	got := codexCallsFull(t, calls)
	if len(got) != 3 {
		t.Fatalf("want list, add, list; got %v", got)
	}
	wantAdd := []string{"mcp", "add", "trvl", "--", awkward, "mcp"}
	if fmt.Sprint(got[1].Argv) != fmt.Sprint(wantAdd) || len(got[1].Argv) != len(wantAdd) {
		t.Errorf("add argv = %q, want %q", got[1].Argv, wantAdd)
	}
	// The fake writes the old content, a blank line, then the new table.
	want := strings.TrimRight(codexFixtureCfg, "\n") + "\n\n[mcp_servers.trvl]\ncommand = " + fmt.Sprintf("%q", awkward) + "\nargs = [\"mcp\"]\n"
	if text := mustRead(t, cfg); text != want {
		t.Errorf("live config differs from the fake's output:\n--- got ---\n%s\n--- want ---\n%s", text, want)
	}
}
