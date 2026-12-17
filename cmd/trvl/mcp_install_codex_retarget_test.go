package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The snapshot is read from the file validation resolved. A link retargeted right
// after validation changes neither target and aborts the install.
func TestCodexDelegate_LinkRetargetedAfterValidationChangesNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	installFakeCodex(t)
	restoreAllSeams(t)
	_, cfg := codexLive(t, "")
	dir := t.TempDir()
	// The second target is a config the fake refuses to load: if the snapshot were read
	// through the requested link after the retarget, the first Codex call would fail
	// with that load error instead of reaching the "changed while installing" abort.
	const unloadable = "[mcp_servers.trvl]\ncommand = \"a\"\n[mcp_servers.trvl]\ncommand = \"b\"\n"
	first, second := filepath.Join(dir, "first.toml"), filepath.Join(dir, "second.toml")
	writeInstallFile(t, first, []byte(codexFixtureCfg))
	writeInstallFile(t, second, []byte(unloadable))
	if err := os.Symlink(first, cfg); err != nil {
		t.Fatal(err)
	}
	afterValidate = func() {
		if err := os.Remove(cfg); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(second, cfg); err != nil {
			t.Fatal(err)
		}
	}
	err := runInstall("codex", false, false)
	if err == nil || !strings.Contains(err.Error(), "changed while installing") {
		t.Fatalf("want the retry abort, got %v", err)
	}
	if mustRead(t, first) != codexFixtureCfg || mustRead(t, second) != unloadable {
		t.Error("a target changed")
	}
}
