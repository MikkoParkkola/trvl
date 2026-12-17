package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// MIK-11425: the config and its backup are published without truncating in place.
// These tests drive runInstall for a plain JSON client (no skill half).

func publishFixture(t *testing.T) (cfg, bak string) {
	t.Helper()
	setInstallTestHome(t)
	cfg = installConfigPath(t, "cursor")
	return cfg, cfg + ".trvl.bak"
}

// F1: a backup that is the same file as the config would let the config write
// destroy the only copy of the old bytes. The install refuses and changes nothing.
func TestPublish_BackupThatIsTheConfigIsRefused(t *testing.T) {
	cfg, bak := publishFixture(t)
	old := []byte(`{"mcpServers":{"other":{"command":"x"}}}`)
	writeInstallFile(t, cfg, old)
	if err := os.Link(cfg, bak); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	var err error
	out := captureStdout(t, func() { err = runInstall("cursor", false, false) })
	if err == nil {
		t.Fatalf("expected a refusal, got success:\n%s", out)
	}
	if got, _ := os.ReadFile(cfg); string(got) != string(old) {
		t.Errorf("config changed: %q", got)
	}
	if got, _ := os.ReadFile(bak); string(got) != string(old) {
		t.Errorf("backup changed: %q", got)
	}
}

// F3: a backup is a copy of something that may hold credentials: always 0600, even
// when an older backup was more open. An existing config keeps its mode; a new one
// is 0600.
func TestPublish_Modes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode bits are not meaningful on Windows")
	}
	t.Run("old loose backup becomes 0600", func(t *testing.T) {
		cfg, bak := publishFixture(t)
		writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
		writeInstallFile(t, bak, []byte("older backup"))
		if err := os.Chmod(bak, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := runInstall("cursor", false, false); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(bak); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("backup mode = %v (%v), want 0600", info.Mode().Perm(), err)
		}
	})
	t.Run("existing config keeps its mode", func(t *testing.T) {
		cfg, _ := publishFixture(t)
		writeInstallFile(t, cfg, []byte(`{"mcpServers":{"trvl":{"command":"old"}}}`))
		if err := os.Chmod(cfg, 0o640); err != nil {
			t.Fatal(err)
		}
		if err := runInstall("cursor", true, false); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(cfg); err != nil || info.Mode().Perm() != 0o640 {
			t.Errorf("config mode = %v (%v), want 0640", info.Mode().Perm(), err)
		}
	})
	t.Run("new config is 0600", func(t *testing.T) {
		cfg, _ := publishFixture(t)
		if err := runInstall("cursor", false, false); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(cfg); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("config mode = %v (%v), want 0600", info.Mode().Perm(), err)
		}
	})
}

// recordStaged wraps the stage write seam: it records each staged file's path and
// asserts, at the first write, that the file is owner-only (0600).
func recordStaged(t *testing.T) *[]string {
	t.Helper()
	var names []string
	inner := stageWrite
	stageWrite = func(w io.Writer, data []byte) error {
		f, ok := w.(*os.File)
		if !ok {
			t.Errorf("staged writer is %T, want *os.File", w)
			return inner(w, data)
		}
		names = append(names, f.Name())
		if runtime.GOOS != "windows" {
			if info, err := f.Stat(); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("staged file %s mode = %v (%v), want 0600 at first write", f.Name(), info.Mode().Perm(), err)
			}
		}
		return inner(w, data)
	}
	return &names
}

// Both staged files (config and backup) are owner-only from the first write.
func TestPublish_StagedFilesAreOwnerOnly(t *testing.T) {
	cfg, _ := publishFixture(t)
	restoreSeams(t)
	writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
	if err := os.Chmod(cfg, 0o644); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	staged := recordStaged(t)
	if err := runInstall("cursor", false, false); err != nil {
		t.Fatal(err)
	}
	if len(*staged) != 2 {
		t.Errorf("want two staged files (backup and config), got %v", *staged)
	}
}

// A config reached through a symlink keeps the link; the real target, outside the
// link's folder, holds the new content.
func TestPublish_SymlinkedConfigKeepsItsLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	cfg, _ := publishFixture(t)
	target := filepath.Join(t.TempDir(), "dotfiles", "mcp.json")
	writeInstallFile(t, target, []byte(`{"mcpServers":{}}`))
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, cfg); err != nil {
		t.Fatal(err)
	}
	restoreSeams(t)
	staged := recordStaged(t)
	if err := runInstall("cursor", false, false); err != nil {
		t.Fatal(err)
	}
	// The real target is replaced from a file staged beside it, not beside the link.
	foundBeside := false
	realDir, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range *staged {
		if filepath.Dir(s) == realDir {
			foundBeside = true
		}
	}
	if !foundBeside {
		t.Errorf("no file was staged beside the resolved target %s: %v", target, *staged)
	}
	if info, err := os.Lstat(cfg); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link did not survive: %v (%v)", info, err)
	}
	if got, _ := os.ReadFile(target); !strings.Contains(string(got), `"trvl"`) {
		t.Errorf("the target did not receive the config: %q", got)
	}
}

// Staging leaves nothing behind after a successful install.
func TestPublish_NoStagedFileRemains(t *testing.T) {
	cfg, _ := publishFixture(t)
	writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
	if err := runInstall("cursor", false, false); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(cfg))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".trvl-tmp-") {
			t.Errorf("staged file left behind: %s", e.Name())
		}
	}
}
