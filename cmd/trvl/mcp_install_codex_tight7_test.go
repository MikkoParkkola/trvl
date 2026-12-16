package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// 12. A symlinked Codex config: the backup sits beside the resolved target (where the
// config is staged and replaced) and holds the original bytes; nothing is left beside
// the link.
func TestCodexTight_SymlinkedConfigBackupSitsBesideTheTarget(t *testing.T) {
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
	if got := mustRead(t, target+".trvl.bak"); got != codexFixtureCfg {
		t.Errorf("backup beside the target = %q, want the original bytes", got)
	}
	if _, err := os.Lstat(cfg + ".trvl.bak"); !os.IsNotExist(err) {
		t.Errorf("a backup was left beside the link (%v)", err)
	}
	assertOnlyFiles(t, home, "config.toml")
	entries, _ := os.ReadDir(filepath.Dir(target))
	for _, e := range entries {
		if e.Name() != "codex.toml" && e.Name() != "codex.toml.trvl.bak" {
			t.Errorf("unexpected file beside the target: %s", e.Name())
		}
	}
}
