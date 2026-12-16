package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MIK-11425: injected failures and races around publishing the config and backup.
// The write failure (F2 on the in-place path) and nothing else here is reachable
// without a seam; the rename and the two race injections exist only through seams.

var errInjected = errors.New("injected failure")

func noStagedFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".trvl-tmp-") {
			t.Errorf("staged file left behind: %s", e.Name())
		}
	}
}

func restoreSeams(t *testing.T) {
	t.Helper()
	w, r, a, b := stageWrite, renameFile, afterStage, beforePublish
	t.Cleanup(func() { stageWrite, renameFile, afterStage, beforePublish = w, r, a, b })
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(got)
}

const (
	injectOldConfig = `{"mcpServers":{"other":{"command":"x"}}}`
	injectOldBackup = "previous backup bytes"
)

func injectFixture(t *testing.T) (cfg, bak string) {
	t.Helper()
	cfg, bak = publishFixture(t)
	restoreSeams(t)
	writeInstallFile(t, cfg, []byte(injectOldConfig))
	writeInstallFile(t, bak, []byte(injectOldBackup))
	return cfg, bak
}

// F2 on the in-place path: a write that fails once the destination was opened must
// not cost the previous backup its bytes.
func TestPublishInject_FailedWriteKeepsThePreviousBackup(t *testing.T) {
	cfg, bak := injectFixture(t)
	stageWrite = func(io.Writer, []byte) error { return errInjected }

	err := runInstall("cursor", false, false)
	if !errors.Is(err, errInjected) {
		t.Fatalf("want the injected write error, got %v", err)
	}
	if got := mustRead(t, bak); got != injectOldBackup {
		t.Errorf("previous backup changed: %q", got)
	}
	if got := mustRead(t, cfg); got != injectOldConfig {
		t.Errorf("config changed: %q", got)
	}
	noStagedFiles(t, filepath.Dir(cfg))
}

// A rename that fails after staging leaves both files as they were (or, when only
// the config rename fails, with the backup holding the unchanged config).
func TestPublishInject_FailedRename(t *testing.T) {
	failing := func(which string) func(t *testing.T) {
		return func(t *testing.T) {
			cfg, bak := injectFixture(t)
			target := filepath.Base(map[string]string{"backup": bak, "config": cfg}[which])
			called := false
			renameFile = func(from, to string) error {
				if filepath.Base(to) != target {
					return os.Rename(from, to)
				}
				called = true
				return errInjected
			}
			err := runInstall("cursor", false, false)
			if !called {
				t.Fatal("the publish step never reached the rename seam")
			}
			if !errors.Is(err, errInjected) {
				t.Fatalf("want the injected rename error, got %v", err)
			}
			if got := mustRead(t, cfg); got != injectOldConfig {
				t.Errorf("config changed: %q", got)
			}
			wantBackup := injectOldBackup
			if which == "config" {
				wantBackup = injectOldConfig // the backup was published first
			}
			if got := mustRead(t, bak); got != wantBackup {
				t.Errorf("backup = %q, want %q", got, wantBackup)
			}
			noStagedFiles(t, filepath.Dir(cfg))
		}
	}
	t.Run("backup rename fails", failing("backup"))
	t.Run("config rename fails", failing("config"))
	t.Run("success: backup holds the original config", func(t *testing.T) {
		cfg, bak := injectFixture(t)
		if err := runInstall("cursor", false, false); err != nil {
			t.Fatal(err)
		}
		if got := mustRead(t, bak); got != injectOldConfig {
			t.Errorf("backup = %q, want the original config", got)
		}
		if got := mustRead(t, cfg); !strings.Contains(got, `"trvl"`) {
			t.Errorf("config lacks the trvl entry: %q", got)
		}
	})
}

// A file that appears at an absent destination just before publishing is never
// replaced: the refusal is an already-exists error and the competitor's bytes stay.
func TestPublishInject_FileAppearingBeforePublishIsNotReplaced(t *testing.T) {
	appear := func(t *testing.T, victim func(cfg, bak string) string, setup func(cfg string)) {
		cfg, bak := publishFixture(t)
		restoreSeams(t)
		if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
			t.Fatal(err)
		}
		setup(cfg)
		target := victim(cfg, bak)
		called := false
		beforePublish = func(path string) {
			if path != target {
				return
			}
			called = true
			if err := os.WriteFile(path, []byte("written by another process"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		err := runInstall("cursor", false, false)
		if !called {
			t.Fatal("the pre-publish hook never ran for the destination")
		}
		if err == nil || !errors.Is(err, fs.ErrExist) || !strings.Contains(err.Error(), "refusing to create") {
			t.Errorf("want an already-exists refusal, got %v", err)
		}
		if got := mustRead(t, target); got != "written by another process" {
			t.Errorf("the other process's file was replaced: %q", got)
		}
		noStagedFiles(t, filepath.Dir(cfg))
	}
	t.Run("config", func(t *testing.T) {
		appear(t, func(cfg, _ string) string { return cfg }, func(string) {})
	})
	t.Run("backup", func(t *testing.T) {
		appear(t, func(_, bak string) string { return bak },
			func(cfg string) { writeInstallFile(t, cfg, []byte(injectOldConfig)) })
	})
}

// A config that changes between the first read and publishing aborts the install;
// an existing, distinct backup keeps its bytes and nothing is published.
func TestPublishInject_ConfigChangedWhileInstallingAbortsWithRetryMessage(t *testing.T) {
	cfg, bak := injectFixture(t)
	called := false
	changed := `{"mcpServers":{"edited":{"command":"y"}}}`
	afterStage = func() {
		called = true
		if err := os.WriteFile(cfg, []byte(changed), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	err := runInstall("cursor", false, false)
	if !called {
		t.Fatal("the stage hook never ran")
	}
	if err == nil || !strings.Contains(err.Error(), "changed while installing") {
		t.Errorf("want a 'changed while installing' abort, got %v", err)
	}
	if got := mustRead(t, cfg); got != changed {
		t.Errorf("the edited config was overwritten: %q", got)
	}
	if got := mustRead(t, bak); got != injectOldBackup {
		t.Errorf("an aborted install changed the backup: %q", got)
	}
	noStagedFiles(t, filepath.Dir(cfg))
}
