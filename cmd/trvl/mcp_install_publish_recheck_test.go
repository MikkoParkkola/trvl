package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// MIK-11425 code seat: the pre-publish comparison covers the resolved link target
// and the mode, a config recorded as absent is never read, and a staged file that
// cannot be removed is reported with its path.

func restoreAllSeams(t *testing.T) {
	t.Helper()
	restoreSeams(t)
	v, r := afterValidate, removeFile
	t.Cleanup(func() { afterValidate, removeFile = v, r })
}

// A config link retargeted between validation and publishing aborts the install:
// the bytes of the originally resolved file are unchanged, so only re-resolving the
// link notices.
func TestPublishRecheck_RetargetedLinkAborts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	cfg, bak := publishFixture(t)
	restoreAllSeams(t)
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.json"), filepath.Join(dir, "second.json")
	writeInstallFile(t, first, []byte(`{"mcpServers":{"one":{"command":"1"}}}`))
	writeInstallFile(t, second, []byte(`{"mcpServers":{"two":{"command":"2"}}}`))
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(first, cfg); err != nil {
		t.Fatal(err)
	}
	afterStage = func() {
		if err := os.Remove(cfg); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(second, cfg); err != nil {
			t.Fatal(err)
		}
	}
	err := runInstall("cursor", false, false)
	if err == nil || !strings.Contains(err.Error(), "changed while installing") {
		t.Fatalf("want the retry abort, got %v", err)
	}
	if got := mustRead(t, first); got != `{"mcpServers":{"one":{"command":"1"}}}` {
		t.Errorf("first target changed: %q", got)
	}
	if got := mustRead(t, second); got != `{"mcpServers":{"two":{"command":"2"}}}` {
		t.Errorf("second target changed: %q", got)
	}
	if _, statErr := os.Stat(bak); !os.IsNotExist(statErr) {
		t.Errorf("an aborted install published a backup (%v)", statErr)
	}
	noStagedFiles(t, filepath.Dir(cfg))
}

// A mode change between validation and publishing aborts the install.
func TestPublishRecheck_ModeChangeAborts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode bits are not meaningful on Windows")
	}
	cfg, bak := publishFixture(t)
	restoreAllSeams(t)
	writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
	if err := os.Chmod(cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	afterStage = func() {
		if err := os.Chmod(cfg, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	err := runInstall("cursor", false, false)
	if err == nil || !strings.Contains(err.Error(), "changed while installing") {
		t.Fatalf("want the retry abort, got %v", err)
	}
	if _, statErr := os.Stat(bak); !os.IsNotExist(statErr) {
		t.Errorf("an aborted install published a backup (%v)", statErr)
	}
	noStagedFiles(t, filepath.Dir(cfg))
}

// A config recorded as absent is not read, so a file that appears after validation
// is neither backed up nor built on: the install is refused, an existing backup is
// byte-identical, and the newcomer's bytes stay.
func TestPublishRecheck_ConfigAppearingAfterValidationLeavesTheBackupAlone(t *testing.T) {
	run := func(t *testing.T, client string, force bool) {
		cfg, _ := publishFixture(t)
		if client == "codex" {
			cfg = installConfigPath(t, "codex")
		}
		bak := cfg + ".trvl.bak"
		restoreAllSeams(t)
		if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
			t.Fatal(err)
		}
		writeInstallFile(t, bak, []byte("existing backup"))
		called := false
		afterValidate = func() {
			called = true
			if err := os.WriteFile(cfg, []byte("appeared after validation"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		err := runInstall(client, force, false)
		if !called {
			t.Fatal("the post-validation hook never ran")
		}
		if err == nil || !errors.Is(err, fs.ErrExist) {
			t.Errorf("want an already-exists refusal, got %v", err)
		}
		if got := mustRead(t, bak); got != "existing backup" {
			t.Errorf("the existing backup changed: %q", got)
		}
		if got := mustRead(t, cfg); got != "appeared after validation" {
			t.Errorf("the newcomer's bytes changed: %q", got)
		}
		noStagedFiles(t, filepath.Dir(cfg))
	}
	t.Run("json", func(t *testing.T) { run(t, "cursor", false) })
	t.Run("codex", func(t *testing.T) { run(t, "codex", false) })
}

// A staged file that cannot be removed after a successful publish is a warning
// naming its path, not a failed install; the destination holds the new content.
func TestPublishRecheck_UnremovableStagedFileIsReported(t *testing.T) {
	cfg, _ := publishFixture(t)
	restoreAllSeams(t)
	removeFile = func(name string) error {
		if strings.Contains(filepath.Base(name), ".trvl-tmp-") {
			return errors.New("injected unlink failure")
		}
		return os.Remove(name)
	}
	var err error
	out := captureStdout(t, func() { err = runInstall("cursor", false, false) })
	if err != nil {
		t.Fatalf("a leftover staged file failed the install: %v", err)
	}
	if !strings.Contains(out, "warning") || !strings.Contains(out, ".trvl-tmp-") || !strings.Contains(out, "injected unlink failure") {
		t.Errorf("the warning must name the staged file and the cause:\n%s", out)
	}
	if got := mustRead(t, cfg); !strings.Contains(got, `"trvl"`) {
		t.Errorf("config lacks the trvl entry: %q", got)
	}
}

// Staged files carry a short fixed prefix, never the destination's own name.
func TestPublishRecheck_StagedNameDoesNotRevealTheDestination(t *testing.T) {
	cfg, _ := publishFixture(t)
	restoreAllSeams(t)
	writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
	var names []string
	afterStage = func() {
		entries, err := os.ReadDir(filepath.Dir(cfg))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			names = append(names, e.Name())
		}
	}
	if err := runInstall("cursor", false, false); err != nil {
		t.Fatal(err)
	}
	staged := 0
	for _, n := range names {
		if strings.HasPrefix(n, ".trvl-tmp-") {
			staged++
		}
		if strings.Contains(n, "tmp") && strings.Contains(n, "mcp.json") {
			t.Errorf("staged name %q embeds the destination name", n)
		}
	}
	if staged != 2 {
		t.Errorf("want two staged files with the .trvl-tmp- prefix, saw %v", names)
	}
}
