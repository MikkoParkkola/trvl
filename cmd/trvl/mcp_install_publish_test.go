package main

import (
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
	if err := runInstall("cursor", false, false); err != nil {
		t.Fatal(err)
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
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("staged file left behind: %s", e.Name())
		}
	}
}
