package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// MIK-11428: --client codex delegates to the Codex CLI in an isolated copy of the
// config and publishes the result over the live config only on success.

const codexFixtureCfg = "model = \"gpt\"\n# my comment\n[projects.\"/x\"]\ntrust = \"trusted\" # trailing\n"

// codexLive makes a live Codex home (CODEX_HOME) holding cfg and returns its paths.
func codexLive(t *testing.T, cfg string) (home, cfgPath string) {
	t.Helper()
	setInstallTestHome(t)
	home = t.TempDir()
	t.Setenv("CODEX_HOME", home)
	cfgPath = filepath.Join(home, "config.toml")
	if cfg != "" {
		writeInstallFile(t, cfgPath, []byte(cfg))
	}
	return home, cfgPath
}

func countTrvlTables(s string) int { return strings.Count(s, "[mcp_servers.trvl]") }

func TestCodexDelegate_AddsInAnIsolatedHomeThenPublishes(t *testing.T) {
	calls := installFakeCodex(t)
	home, cfg := codexLive(t, codexFixtureCfg)

	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, false) })
	if err != nil {
		t.Fatalf("install failed: %v\n%s", err, out)
	}
	got := codexCalls(t, calls)
	if len(got) != 3 {
		t.Fatalf("want list, add, list; got %v", got)
	}
	bin, _ := trvlBinaryPath()
	want := []string{"mcp list --json", "mcp add trvl -- " + bin + " mcp", "mcp list --json"}
	for i, c := range got {
		if c[1] != want[i] {
			t.Errorf("call %d = %q, want %q", i, c[1], want[i])
		}
		if c[0] == home {
			t.Errorf("call %d ran against the live home %s", i, home)
		}
		if _, statErr := os.Stat(c[0]); !os.IsNotExist(statErr) {
			t.Errorf("the temporary home %s was not removed (%v)", c[0], statErr)
		}
	}
	if got[0][0] != got[1][0] || got[1][0] != got[2][0] {
		t.Errorf("the calls used different temporary homes: %v", got)
	}
	live := mustRead(t, cfg)
	if !strings.HasPrefix(live, strings.TrimRight(codexFixtureCfg, "\n")) || countTrvlTables(live) != 1 {
		t.Errorf("live config = %q", live)
	}
	if bak := mustRead(t, cfg+".trvl.bak"); bak != codexFixtureCfg {
		t.Errorf("backup = %q, want the old config", bak)
	}
	if info, err := os.Stat(cfg + ".trvl.bak"); err != nil || (os.PathSeparator == '/' && info.Mode().Perm() != 0o600) {
		t.Errorf("backup mode: %v (%v)", info, err)
	}
	noStagedFiles(t, home)
}

func TestCodexDelegate_InstalledWithoutForceChangesNothing(t *testing.T) {
	calls := installFakeCodex(t)
	_, cfg := codexLive(t, codexFixtureCfg+"\n[mcp_servers.trvl]\ncommand = \"old\"\nargs = [\"mcp\"]\n")
	before := mustRead(t, cfg)
	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, false) })
	if err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if !strings.Contains(out, "already installed") {
		t.Errorf("output: %s", out)
	}
	for _, c := range codexCalls(t, calls) {
		if strings.Contains(c[1], "add") {
			t.Errorf("add ran although trvl is installed: %v", c)
		}
	}
	if mustRead(t, cfg) != before {
		t.Error("the live config changed")
	}
	if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
		t.Errorf("a backup appeared (%v)", statErr)
	}
}

func TestCodexDelegate_ForceReplacesInPlace(t *testing.T) {
	calls := installFakeCodex(t)
	_, cfg := codexLive(t, codexFixtureCfg+"\n[mcp_servers.trvl]\ncommand = \"old\"\nargs = [\"mcp\"]\n")
	if err := runInstall("codex", true, false); err != nil {
		t.Fatal(err)
	}
	added := false
	for _, c := range codexCalls(t, calls) {
		if strings.Contains(c[1], "mcp add") {
			added = true
		}
	}
	if !added {
		t.Error("--force did not run add")
	}
	live := mustRead(t, cfg)
	if countTrvlTables(live) != 1 || strings.Contains(live, `"old"`) {
		t.Errorf("want one fresh trvl table, got %q", live)
	}
}

func TestCodexDelegate_LoadErrorWritesNothingAndShowsCodexsMessage(t *testing.T) {
	calls := installFakeCodex(t)
	dup := codexFixtureCfg + "\n[mcp_servers.trvl]\ncommand = \"a\"\n\n[mcp_servers.trvl]\ncommand = \"b\"\n"
	_, cfg := codexLive(t, dup)
	err := runInstall("codex", true, false)
	if err == nil || !strings.Contains(err.Error(), "failed to load bootstrap configuration") || !strings.Contains(err.Error(), "duplicate key") {
		t.Fatalf("want Codex's own message verbatim, got %v", err)
	}
	if strings.Contains(err.Error(), "remove the") {
		t.Errorf("the message must not add guesses: %v", err)
	}
	for _, c := range codexCalls(t, calls) {
		if strings.Contains(c[1], "add") {
			t.Errorf("add ran on a config Codex cannot load: %v", c)
		}
	}
	if mustRead(t, cfg) != dup {
		t.Error("the live config changed")
	}
	if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
		t.Errorf("a backup appeared (%v)", statErr)
	}
}

func TestCodexDelegate_FailedAddLeavesTheLiveConfigAlone(t *testing.T) {
	installFakeCodex(t)
	t.Setenv("FAKE_CODEX_MODE", "add-fail")
	_, cfg := codexLive(t, codexFixtureCfg)
	err := runInstall("codex", false, false)
	if err == nil || !strings.Contains(err.Error(), "add exploded") {
		t.Fatalf("want Codex's message, got %v", err)
	}
	if mustRead(t, cfg) != codexFixtureCfg {
		t.Error("the live config changed")
	}
	if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
		t.Errorf("a backup appeared (%v)", statErr)
	}
}

func TestCodexDelegate_HangingAddIsStoppedByTheSharedDeadline(t *testing.T) {
	installFakeCodex(t)
	t.Setenv("FAKE_CODEX_MODE", "add-hang")
	orig := codexDeadline
	codexDeadline = 700 * time.Millisecond
	t.Cleanup(func() { codexDeadline = orig })
	_, cfg := codexLive(t, codexFixtureCfg)
	start := time.Now()
	err := runInstall("codex", false, false)
	if err == nil {
		t.Fatal("a hanging add must fail the install")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("the install outlived the deadline by far: %v", elapsed)
	}
	if mustRead(t, cfg) != codexFixtureCfg {
		t.Error("the live config changed")
	}
}

// A Codex that exits while a child still holds the inherited pipes cannot keep the
// installer waiting: WaitDelay bounds it, and the live config stays untouched.
func TestCodexDelegate_InheritedPipeCannotHoldTheInstaller(t *testing.T) {
	calls := installFakeCodex(t)
	hold := installPipeHolder(t)
	t.Setenv("FAKE_CODEX_MODE", "add-orphan")
	_, cfg := codexLive(t, codexFixtureCfg)
	start := time.Now()
	err := runInstall("codex", false, false)
	if err == nil {
		t.Fatal("an add whose pipes never close must not count as a success")
	}
	sawAdd := false
	for _, c := range codexCalls(t, calls) {
		if strings.HasPrefix(c[1], "mcp add") {
			sawAdd = true
		}
	}
	if _, statErr := os.Stat(filepath.Join(hold, "child-started")); !sawAdd || statErr != nil {
		t.Fatalf("add started: %v, holder started: %v", sawAdd, statErr == nil)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("the installer was held for %v by an inherited pipe", elapsed)
	}
	if mustRead(t, cfg) != codexFixtureCfg {
		t.Error("the live config changed")
	}
}

func TestCodexDelegate_NamelessListEntryStopsBeforeAdd(t *testing.T) {
	calls := installFakeCodex(t)
	t.Setenv("FAKE_CODEX_MODE", "list-nameless")
	_, cfg := codexLive(t, codexFixtureCfg)
	if err := runInstall("codex", false, false); err == nil {
		t.Fatal("an unusable listing must stop the install")
	}
	for _, c := range codexCalls(t, calls) {
		if strings.Contains(c[1], "add") {
			t.Errorf("add ran after an unusable listing: %v", c)
		}
	}
	if mustRead(t, cfg) != codexFixtureCfg {
		t.Error("the live config changed")
	}
}

func TestCodexDelegate_AddThatDidNotAddStopsBeforePublishing(t *testing.T) {
	installFakeCodex(t)
	t.Setenv("FAKE_CODEX_MODE", "add-noop")
	_, cfg := codexLive(t, codexFixtureCfg)
	if err := runInstall("codex", false, false); err == nil {
		t.Fatal("the post-add listing must require the trvl element")
	}
	if mustRead(t, cfg) != codexFixtureCfg {
		t.Error("the live config changed")
	}
	if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
		t.Errorf("a backup appeared (%v)", statErr)
	}
}

func TestCodexDelegate_LiveConfigChangedDuringTheCodexPhaseAborts(t *testing.T) {
	installFakeCodex(t)
	restoreSeams(t)
	_, cfg := codexLive(t, codexFixtureCfg)
	afterStage = func() {
		if err := os.WriteFile(cfg, []byte("edited meanwhile\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	err := runInstall("codex", false, false)
	if err == nil || !strings.Contains(err.Error(), "changed while installing") {
		t.Fatalf("want the retry abort, got %v", err)
	}
	if mustRead(t, cfg) != "edited meanwhile\n" {
		t.Error("the live edit was overwritten")
	}
}
