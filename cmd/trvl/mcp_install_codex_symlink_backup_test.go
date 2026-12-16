package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// 12. A symlinked Codex config: the backup sits beside the path the user asked for
// (next to the link, as for every client) and holds the original bytes; the target
// holds the new config and gets no backup beside it.
func TestCodexTight_SymlinkedConfigBackupSitsBesideTheLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	installFakeCodex(t)
	home, cfg := codexLive(t, "")
	target := filepath.Join(t.TempDir(), "dotfiles", "codex.toml")
	writeInstallFile(t, target, []byte(codexFixtureCfg))
	if err := os.Symlink(target, cfg); err != nil {
		t.Fatal(err)
	}
	if err := runInstall("codex", false, false); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, cfg+".trvl.bak"); got != codexFixtureCfg {
		t.Errorf("backup beside the link = %q, want the original bytes", got)
	}
	assertOnlyFiles(t, home, "config.toml", "config.toml.trvl.bak")
	entries, _ := os.ReadDir(filepath.Dir(target))
	for _, e := range entries {
		if e.Name() != "codex.toml" {
			t.Errorf("unexpected file beside the target: %s", e.Name())
		}
	}
}
