package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// MIK-11428: dry run, symlinked config, the default config location, and the
// fallback used when no codex is on PATH.

func TestCodexDelegate_DryRunRunsOnlyListAndPrintsTheArgv(t *testing.T) {
	calls := installFakeCodex(t)
	_, cfg := codexLive(t, codexFixtureCfg)
	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, true) })
	if err != nil {
		t.Fatalf("dry run failed: %v", err)
	}
	got := codexCalls(t, calls)
	if len(got) != 1 || got[0][1] != "mcp list --json" {
		t.Errorf("a dry run runs only list --json, got %v", got)
	}
	if !strings.Contains(out, `"mcp" "add" "trvl" "--"`) {
		t.Errorf("the dry run must print the add argv with %%q:\n%s", out)
	}
	if mustRead(t, cfg) != codexFixtureCfg {
		t.Error("the dry run changed the live config")
	}
	if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
		t.Errorf("the dry run wrote a backup (%v)", statErr)
	}
}

func TestCodexDelegate_DryRunShowsCodexsLoadError(t *testing.T) {
	installFakeCodex(t)
	dup := "[mcp_servers.trvl]\ncommand = \"a\"\n[mcp_servers.trvl]\ncommand = \"b\"\n"
	_, cfg := codexLive(t, dup)
	var err error
	captureStdout(t, func() { err = runInstall("codex", false, true) })
	if err == nil || !strings.Contains(err.Error(), "duplicate key") {
		t.Errorf("a dry run reports what the real run will hit, got %v", err)
	}
	if mustRead(t, cfg) != dup {
		t.Error("the dry run changed the live config")
	}
}

func TestCodexDelegate_SymlinkedConfigKeepsItsLink(t *testing.T) {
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
	if info, err := os.Lstat(cfg); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link did not survive: %v (%v)", info, err)
	}
	if got := mustRead(t, target); countTrvlTables(got) != 1 || !strings.HasPrefix(got, strings.TrimRight(codexFixtureCfg, "\n")) {
		t.Errorf("the target was not updated: %q", got)
	}
	noStagedFiles(t, home)
	noStagedFiles(t, filepath.Dir(target))
}

// Without CODEX_HOME the config is ~/.codex/config.toml, and the backup follows it.
func TestCodexDelegate_DefaultLocationWithoutCodexHome(t *testing.T) {
	calls := installFakeCodex(t)
	setInstallTestHome(t)
	t.Setenv("CODEX_HOME", "")
	home, _ := os.UserHomeDir()
	cfg := filepath.Join(home, ".codex", "config.toml")
	writeInstallFile(t, cfg, []byte(codexFixtureCfg))
	if err := runInstall("codex", false, false); err != nil {
		t.Fatal(err)
	}
	if countTrvlTables(mustRead(t, cfg)) != 1 {
		t.Error("the default config was not updated")
	}
	if mustRead(t, cfg+".trvl.bak") != codexFixtureCfg {
		t.Error("the backup does not sit next to the default config")
	}
	for _, c := range codexCalls(t, calls) {
		if strings.HasPrefix(c[0], filepath.Join(home, ".codex")) {
			t.Errorf("a call used the live home: %v", c)
		}
	}
}

// --- fallback: no codex on PATH ---

func TestCodexFallback_MissingOrEmptyConfigIsWritten(t *testing.T) {
	for name, setup := range map[string]func(cfg string){
		"missing":    func(string) {},
		"zero bytes": func(cfg string) { writeInstallFile(t, cfg, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			noCodexOnPath(t)
			home, cfg := codexLive(t, "")
			setup(cfg)
			if err := runInstall("codex", false, false); err != nil {
				t.Fatal(err)
			}
			if got := mustRead(t, cfg); countTrvlTables(got) != 1 || !strings.Contains(got, `args = ["mcp"]`) {
				t.Errorf("config = %q", got)
			}
			noStagedFiles(t, home)
		})
	}
}

func TestCodexFallback_ExistingContentIsRefusedWithTheEntryToAdd(t *testing.T) {
	for _, force := range []bool{false, true} {
		noCodexOnPath(t)
		_, cfg := codexLive(t, codexFixtureCfg)
		err := runInstall("codex", force, false)
		if err == nil {
			t.Fatalf("force=%v: existing content must be refused", force)
		}
		for _, want := range []string{"[mcp_servers.trvl]", `args = ["mcp"]`, "Codex CLI"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("force=%v: the refusal lacks %q:\n%v", force, want, err)
			}
		}
		if mustRead(t, cfg) != codexFixtureCfg {
			t.Errorf("force=%v: the config changed", force)
		}
		if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
			t.Errorf("force=%v: a backup appeared (%v)", force, statErr)
		}
	}
}

func TestCodexFallback_UnsafeExecutablePathIsRefused(t *testing.T) {
	const generic = "cannot be written safely"
	for name, tc := range map[string]struct{ path, reason string }{
		"single quote":  {`/opt/tr'vl/trvl`, "single quote"},
		"newline":       {"/opt/tr\nvl/trvl", "control character"},
		"DEL":           {"/opt/tr\x7fvl/trvl", "control character"},
		"invalid UTF-8": {"/opt/tr\xffvl/trvl", "not valid UTF-8"},
	} {
		t.Run(name, func(t *testing.T) {
			path := tc.path
			noCodexOnPath(t)
			orig := installBinaryPath
			installBinaryPath = func() (string, error) { return path, nil }
			t.Cleanup(func() { installBinaryPath = orig })
			_, cfg := codexLive(t, "")
			err := runInstall("codex", false, false)
			if err == nil || !strings.Contains(err.Error(), generic) || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("want a refusal naming %q, got %v", tc.reason, err)
			}
			if name == "invalid UTF-8" && strings.Contains(err.Error(), "single quote") {
				t.Errorf("invalid UTF-8 is blamed on a quote or control character: %v", err)
			}
			if _, statErr := os.Stat(cfg); !os.IsNotExist(statErr) {
				t.Errorf("a config appeared (%v)", statErr)
			}
		})
	}
}

// Paths that need no escaping in a TOML literal string are written as such, whole:
// a Windows-shaped path, a double quote, a tab, and non-ASCII text.
func TestCodexFallback_LiteralStringPathsAreWritten(t *testing.T) {
	for name, path := range map[string]string{
		"Windows path": `C:\Program Files\trvl\trvl.exe`,
		"UNC path":     `\\server\share\trvl.exe`,
		"double quote": `/opt/tr"vl/trvl`,
		"tab":          "/opt/tr\tvl/trvl",
		"non-ASCII":    "/opt/tr\u00e4vl/trvl",
		"spaces":       "/opt/my tools/trvl",
	} {
		t.Run(name, func(t *testing.T) {
			noCodexOnPath(t)
			orig := installBinaryPath
			installBinaryPath = func() (string, error) { return path, nil }
			t.Cleanup(func() { installBinaryPath = orig })
			_, cfg := codexLive(t, "")
			if err := runInstall("codex", false, false); err != nil {
				t.Fatalf("a literal-safe path was refused: %v", err)
			}
			want := "[mcp_servers.trvl]\ncommand = '" + path + "'\nargs = [\"mcp\"]\n"
			if got := mustRead(t, cfg); got != want {
				t.Errorf("config = %q, want exactly %q", got, want)
			}
		})
	}
}

func TestCodexFallback_DryRunReportsTheAppendOrTheRefusal(t *testing.T) {
	noCodexOnPath(t)
	_, cfg := codexLive(t, "")
	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, true) })
	if err != nil || !strings.Contains(out, "[mcp_servers.trvl]") {
		t.Errorf("dry run on a missing config: %v\n%s", err, out)
	}
	if _, statErr := os.Stat(cfg); !os.IsNotExist(statErr) {
		t.Errorf("the dry run wrote a config (%v)", statErr)
	}
	writeInstallFile(t, cfg, []byte(codexFixtureCfg))
	captureStdout(t, func() { err = runInstall("codex", false, true) })
	if err == nil || !strings.Contains(err.Error(), "Codex CLI") {
		t.Errorf("a dry run reports the refusal the real run gives, got %v", err)
	}
}
