package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MIK-11425: injected failures and races around publishing the config and backup.

func noStagedFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("staged file left behind: %s", e.Name())
		}
	}
}

func restoreSeams(t *testing.T) {
	t.Helper()
	w, r, a := stageWrite, renameFile, afterStage
	t.Cleanup(func() { stageWrite, renameFile, afterStage = w, r, a })
}

// F2 on the in-place write path: a write that fails after the destination was
// opened for writing must not cost the previous backup its bytes.
func TestPublishInject_FailedWriteKeepsThePreviousBackup(t *testing.T) {
	cfg, bak := publishFixture(t)
	restoreSeams(t)
	writeInstallFile(t, cfg, []byte(`{"mcpServers":{"other":{"command":"x"}}}`))
	writeInstallFile(t, bak, []byte("previous backup bytes"))
	stageWrite = func(_ io.Writer, _ []byte) error { return errors.New("injected write failure") }

	if err := runInstall("cursor", false, false); err == nil {
		t.Fatal("expected the failed write to fail the install")
	}
	if got, _ := os.ReadFile(bak); string(got) != "previous backup bytes" {
		t.Errorf("previous backup lost: %q", got)
	}
	if got, _ := os.ReadFile(cfg); !strings.Contains(string(got), `"other"`) || strings.Contains(string(got), `"trvl"`) {
		t.Errorf("config changed: %q", got)
	}
	noStagedFiles(t, filepath.Dir(cfg))
}

// Regression for the staged path: a rename that fails after staging leaves both
// files as they were and no staged file behind.
func TestPublishInject_FailedRenameLeavesEverythingAsItWas(t *testing.T) {
	cfg, bak := publishFixture(t)
	restoreSeams(t)
	old := []byte(`{"mcpServers":{"other":{"command":"x"}}}`)
	writeInstallFile(t, cfg, old)
	writeInstallFile(t, bak, []byte("previous backup bytes"))
	called := false
	renameFile = func(_, _ string) error { called = true; return errors.New("injected rename failure") }

	if err := runInstall("cursor", false, false); err == nil {
		t.Fatal("expected the failed rename to fail the install")
	}
	if !called {
		t.Error("the publish step never reached the rename seam")
	}
	if got, _ := os.ReadFile(bak); string(got) != "previous backup bytes" {
		t.Errorf("previous backup changed: %q", got)
	}
	if got, _ := os.ReadFile(cfg); string(got) != string(old) {
		t.Errorf("config changed: %q", got)
	}
	noStagedFiles(t, filepath.Dir(cfg))
}

// A file that appears at an absent destination after validation is never replaced.
func TestPublishInject_FileAppearingAtAnAbsentConfigIsNotReplaced(t *testing.T) {
	cfg, _ := publishFixture(t)
	restoreSeams(t)
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	called := false
	afterStage = func() {
		called = true
		if err := os.WriteFile(cfg, []byte("written by another process"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	err := runInstall("cursor", false, false)
	if !called {
		t.Fatal("the stage hook never ran")
	}
	if err == nil {
		t.Error("expected a refusal: a file appeared at the destination")
	}
	if got, _ := os.ReadFile(cfg); string(got) != "written by another process" {
		t.Errorf("the other process's file was replaced: %q", got)
	}
	noStagedFiles(t, filepath.Dir(cfg))
}

// A config that changes between the first read and publishing aborts the install.
func TestPublishInject_ConfigChangedWhileInstallingAbortsWithRetryMessage(t *testing.T) {
	cfg, bak := publishFixture(t)
	restoreSeams(t)
	writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
	called := false
	changed := []byte(`{"mcpServers":{"edited":{"command":"y"}}}`)
	afterStage = func() {
		called = true
		if err := os.WriteFile(cfg, changed, 0o600); err != nil {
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
	if got, _ := os.ReadFile(cfg); string(got) != string(changed) {
		t.Errorf("the edited config was overwritten: %q", got)
	}
	if _, statErr := os.Stat(bak); !os.IsNotExist(statErr) {
		t.Errorf("an aborted install published a backup (%v)", statErr)
	}
	noStagedFiles(t, filepath.Dir(cfg))
}
