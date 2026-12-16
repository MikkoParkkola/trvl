package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 9. Malformed listings: exactly one list call, no add, nothing written to the live
// home.
func TestCodexTight_MalformedListingsStopAfterOneCall(t *testing.T) {
	for name, raw := range map[string]string{
		"invalid JSON":      "not json at all\n",
		"object not array":  `{"name":"trvl"}` + "\n",
		"null":              "null\n",
		"missing name":      `[{"enabled":true}]` + "\n",
		"empty name":        `[{"name":""}]` + "\n",
		"non-string name":   `[{"name":5}]` + "\n",
		"name beside valid": `[{"name":"ok"},{"enabled":true}]` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			calls := installFakeCodex(t)
			t.Setenv("FAKE_CODEX_LIST_RAW", raw)
			home, cfg := codexLive(t, codexFixtureCfg)
			if err := runInstall("codex", false, false); err == nil {
				t.Fatal("an unusable listing must stop the install")
			}
			got := codexCalls(t, calls)
			if len(got) != 1 || got[0][1] != "mcp list --json" {
				t.Errorf("want exactly one list call, got %v", got)
			}
			if mustRead(t, cfg) != codexFixtureCfg {
				t.Error("the live config changed")
			}
			assertOnlyFiles(t, home, "config.toml")
		})
	}
}

// assertOnlyFiles fails when dir holds anything besides the named entries.
func assertOnlyFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{}
	for _, n := range names {
		allowed[n] = true
	}
	for _, e := range entries {
		if !allowed[e.Name()] {
			t.Errorf("unexpected entry %q in %s", e.Name(), dir)
		}
	}
}

// 10. Every Codex call, dry runs included, runs in the temporary home (the working
// directory is that home, not the live one), and no scratch files reach the live home.
func TestCodexTight_CallsRunInTheTemporaryHome(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		calls := installFakeCodex(t)
		home, _ := codexLive(t, codexFixtureCfg)
		if err := runInstall("codex", false, dryRun); err != nil {
			t.Fatalf("dryRun=%v: %v", dryRun, err)
		}
		got := codexCallsFull(t, calls)
		if len(got) == 0 {
			t.Fatalf("dryRun=%v: no calls were logged", dryRun)
		}
		for _, c := range got {
			if samePath(c.Home, home) || samePath(c.Cwd, home) {
				t.Errorf("dryRun=%v: a call used the live home: %+v", dryRun, c)
			}
			if !samePath(c.Cwd, c.Home) {
				t.Errorf("dryRun=%v: working directory %q is not the temporary home %q", dryRun, c.Cwd, c.Home)
			}
			if !strings.Contains(filepath.Base(c.Home), "trvl-codex-") {
				t.Errorf("dryRun=%v: unexpected temporary home %q", dryRun, c.Home)
			}
		}
		if dryRun {
			assertOnlyFiles(t, home, "config.toml")
		} else {
			assertOnlyFiles(t, home, "config.toml", "config.toml.trvl.bak")
		}
	}
}

// samePath compares two paths, resolving links when they still exist (macOS temp
// directories are links, and the temporary Codex home is gone once the run ends).
func samePath(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA == nil && errB == nil {
		return ra == rb
	}
	return strings.TrimPrefix(filepath.Clean(a), "/private") == strings.TrimPrefix(filepath.Clean(b), "/private")
}
