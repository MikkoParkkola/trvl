package main

import (
	"os"
	"strings"
	"testing"
)

const codexCfgWithTrvl = codexFixtureCfg + "[mcp_servers.trvl]\ncommand = \"/old/trvl\"\nargs = [\"mcp\"]\n"

// DRY.1: the dry run says what the real run would do (add or replace), and refuses
// for the same reason the real run would refuse.
func TestCodexDryRun_NamesTheAction(t *testing.T) {
	cases := []struct {
		name  string
		cfg   string
		force bool
		want  string
	}{
		{"new entry", codexFixtureCfg, false, "Would add the trvl entry"},
		{"forced replacement", codexCfgWithTrvl, true, "Would replace the existing trvl entry"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			installFakeCodex(t)
			_, cfg := codexLive(t, c.cfg)
			var err error
			out := captureStdout(t, func() { err = runInstall("codex", c.force, true) })
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("the dry run lacks %q:\n%s", c.want, out)
			}
			if mustRead(t, cfg) != c.cfg {
				t.Error("the dry run changed the config")
			}
		})
	}
}

func TestCodexInstall_SuccessMessageNamesTheBackup(t *testing.T) {
	installFakeCodex(t)
	_, cfg := codexLive(t, codexFixtureCfg)
	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, false) })
	if err != nil {
		t.Fatal(err)
	}
	if want := "backup: " + cfg + ".trvl.bak"; !strings.Contains(out, want) {
		t.Errorf("the success message lacks %q:\n%s", want, out)
	}
	if mustRead(t, cfg+".trvl.bak") != codexFixtureCfg {
		t.Error("the backup does not hold the original config")
	}
}

func TestCodexDryRun_RefusesWhereTheRealRunWould(t *testing.T) {
	installFakeCodex(t)
	_, cfg := codexLive(t, codexFixtureCfg)
	if err := os.Mkdir(cfg+".trvl.bak", 0o755); err != nil {
		t.Fatal(err)
	}
	var dryErr error
	captureStdout(t, func() { dryErr = runInstall("codex", false, true) })
	realErr := runInstall("codex", false, false)
	if realErr == nil {
		t.Fatal("the real run should refuse a directory at the backup path")
	}
	if dryErr == nil || !strings.Contains(dryErr.Error(), ".trvl.bak") {
		t.Fatalf("the dry run must refuse for the backup path too, got %v (real run: %v)", dryErr, realErr)
	}
}
