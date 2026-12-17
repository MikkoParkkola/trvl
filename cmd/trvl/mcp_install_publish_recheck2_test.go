package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// MIK-11425 round 2: the backup is re-checked too, a backup cleanup warning is not
// lost when the config publish fails, and an unreadable link is not "exists".

// A backup link retargeted between validation and publishing aborts the install and
// nothing is published.
func TestPublishRecheck2_RetargetedBackupLinkAborts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	cfg, bak := publishFixture(t)
	restoreAllSeams(t)
	writeInstallFile(t, cfg, []byte(injectOldConfig))
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.bak"), filepath.Join(dir, "second.bak")
	writeInstallFile(t, first, []byte("first backup"))
	writeInstallFile(t, second, []byte("second backup"))
	if err := os.Symlink(first, bak); err != nil {
		t.Fatal(err)
	}
	afterStage = func() {
		if err := os.Remove(bak); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(second, bak); err != nil {
			t.Fatal(err)
		}
	}
	err := runInstall("cursor", false, false)
	if err == nil || !strings.Contains(err.Error(), "changed while installing") {
		t.Fatalf("want the retry abort, got %v", err)
	}
	for path, want := range map[string]string{first: "first backup", second: "second backup", cfg: injectOldConfig} {
		if got := mustRead(t, path); got != want {
			t.Errorf("%s changed: %q", path, got)
		}
	}
	noStagedFiles(t, filepath.Dir(cfg))
}

// When the config publish fails after the backup was published, an unremovable
// staged backup file is still reported, with its path, in the returned error.
func TestPublishRecheck2_ConfigFailureKeepsTheBackupCleanupWarning(t *testing.T) {
	cfg, bak := publishFixture(t)
	restoreAllSeams(t)
	writeInstallFile(t, cfg, []byte(injectOldConfig)) // the backup is absent: published by link
	renameFile = func(from, to string) error {
		if filepath.Base(to) == filepath.Base(cfg) {
			return errInjected
		}
		return os.Rename(from, to)
	}
	var stagedBackup string
	removeFile = func(name string) error {
		// The staged backup holds the old config bytes; the staged config does not.
		if data, err := os.ReadFile(name); err == nil && string(data) == injectOldConfig {
			stagedBackup = name
			return errors.New("injected unlink failure")
		}
		return os.Remove(name)
	}
	err := runInstall("cursor", false, false)
	if !errors.Is(err, errInjected) {
		t.Fatalf("want the injected config error, got %v", err)
	}
	if stagedBackup == "" || !strings.Contains(err.Error(), stagedBackup) || !strings.Contains(err.Error(), "injected unlink failure") {
		t.Errorf("the staged backup cleanup warning is missing from the error (staged %q): %v", stagedBackup, err)
	}
	if got := mustRead(t, bak); got != injectOldConfig {
		t.Errorf("the backup should hold the pre-install config: %q", got)
	}
	_ = os.Remove(stagedBackup)
}

// A link that cannot be resolved because of a permission error is reported as that
// error, not as a name that "exists".
func TestPublishRecheck2_UnresolvableLinkReportsTheCause(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	cfg, _ := publishFixture(t)
	locked := filepath.Join(t.TempDir(), "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	writeInstallFile(t, filepath.Join(locked, "mcp.json"), []byte(`{"mcpServers":{}}`))
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(locked, "mcp.json"), cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	err := runInstall("cursor", false, false)
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("want the permission error as the cause, got %v", err)
	}
	if strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "file exists") {
		t.Errorf("a permission error was reported as an existing name: %v", err)
	}
}

// The final mode is set on the open handle before it is closed: a failing handle
// chmod would fail the stage, so the mode is never applied by path afterwards. The
// observable result is the final mode of both published files.
func TestPublishRecheck2_FinalModesAreSetBeforePublish(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode bits are not meaningful on Windows")
	}
	cfg, bak := publishFixture(t)
	restoreAllSeams(t)
	writeInstallFile(t, cfg, []byte(injectOldConfig))
	if err := os.Chmod(cfg, 0o640); err != nil {
		t.Fatal(err)
	}
	var seen []os.FileMode
	beforePublish = func(string) {
		entries, _ := os.ReadDir(filepath.Dir(cfg))
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".trvl-tmp-") {
				if info, err := e.Info(); err == nil {
					seen = append(seen, info.Mode().Perm())
				}
			}
		}
	}
	if err := runInstall("cursor", false, false); err != nil {
		t.Fatal(err)
	}
	has640, has600 := false, false
	for _, m := range seen {
		if m == 0o640 {
			has640 = true
		}
		if m == 0o600 {
			has600 = true
		}
	}
	if !has640 || !has600 {
		t.Errorf("staged files must carry their final modes before publishing, saw %v", seen)
	}
	if info, err := os.Stat(bak); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v (%v)", info.Mode().Perm(), err)
	}
}
