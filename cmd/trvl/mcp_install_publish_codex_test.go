package main

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"
)

// MIK-11425, Codex (TOML) path: how the bytes are published, not what they say. A
// fake codex is on PATH, so the delegated route is the one under test.

func codexFixture(t *testing.T) (cfg, bak string) {
	t.Helper()
	installFakeCodex(t)
	setInstallTestHome(t)
	t.Setenv("CODEX_HOME", "")
	cfg = installConfigPath(t, "codex")
	return cfg, cfg + ".trvl.bak"
}

func TestPublishCodex_BackupThatIsTheConfigIsRefused(t *testing.T) {
	cfg, bak := codexFixture(t)
	old := []byte("model = \"x\"\n")
	writeInstallFile(t, cfg, old)
	if err := os.Link(cfg, bak); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, false) })
	if err == nil {
		t.Fatalf("expected a refusal, got success:\n%s", out)
	}
	if got, _ := os.ReadFile(cfg); string(got) != string(old) {
		t.Errorf("config changed: %q", got)
	}
}

func TestPublishCodex_BackupIsAlways0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX mode bits are not meaningful on Windows")
	}
	cfg, bak := codexFixture(t)
	writeInstallFile(t, cfg, []byte("model = \"x\"\n"))
	writeInstallFile(t, bak, []byte("older backup"))
	if err := os.Chmod(bak, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runInstall("codex", false, false); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(bak); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v (%v), want 0600", info.Mode().Perm(), err)
	}
}

// A config that exists but cannot be read must stop the install: appending to a
// file whose content is unknown (and skipping its backup) loses the safety net.
func TestPublishCodex_UnreadableConfigAbortsTheInstall(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	cfg, bak := codexFixture(t)
	fixture := "model = \"x\"\n"
	writeInstallFile(t, cfg, []byte(fixture))
	if err := os.Chmod(cfg, 0o200); err != nil { // writable, not readable
		t.Fatal(err)
	}
	err := runInstall("codex", false, false)
	if err == nil {
		t.Error("expected the unreadable config to abort the install")
	} else if !strings.Contains(err.Error(), "cannot read") || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("the error must name the denied read, got %v", err)
	}
	if _, statErr := os.Stat(bak); !os.IsNotExist(statErr) {
		t.Errorf("a backup appeared although nothing could be read (%v)", statErr)
	}
	if err := os.Chmod(cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(cfg); string(got) != fixture {
		t.Errorf("the config changed: %q", got)
	}
}
