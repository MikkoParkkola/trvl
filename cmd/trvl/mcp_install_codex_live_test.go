package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Opt-in (TRVL_TEST_LIVE_INTEGRATIONS=1): the real Codex CLI, in a throwaway
// CODEX_HOME. Valid TOML is judged by Codex itself, not by trvl's code.
func TestCodexLive_RealCLI(t *testing.T) {
	if os.Getenv("TRVL_TEST_LIVE_INTEGRATIONS") != "1" {
		t.Skip("set TRVL_TEST_LIVE_INTEGRATIONS=1 to run against the real codex CLI")
	}
	path, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex is not on PATH")
	}
	if ver, err := exec.Command(path, "--version").Output(); err == nil {
		t.Logf("codex version: %s", strings.TrimSpace(string(ver)))
	}
	_, cfg := codexLive(t, codexFixtureCfg)

	list := func() []string {
		cmd := exec.Command(path, "mcp", "list", "--json")
		cmd.Env = os.Environ()
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("codex mcp list --json failed on %s: %v", cfg, err)
		}
		var entries []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(out, &entries); err != nil {
			t.Fatalf("list output is not JSON: %v\n%s", err, out)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name)
		}
		return names
	}

	for i := 0; i < 2; i++ { // the second run replaces in place
		if err := runInstall("codex", i == 1, false); err != nil {
			t.Fatalf("install %d: %v", i, err)
		}
		names := list()
		if len(names) != 1 || names[0] != "trvl" {
			t.Errorf("run %d: Codex lists %v, want [trvl]", i, names)
		}
	}
	got := mustRead(t, cfg)
	if countTrvlTables(got) != 1 || !strings.HasPrefix(got, strings.TrimRight(codexFixtureCfg, "\n")) {
		t.Errorf("config after two installs: %q", got)
	}

	// A config Codex cannot load: the install stops with Codex's message, writes nothing.
	dup := got + "\n[mcp_servers.trvl]\ncommand = \"x\"\n"
	if err := os.WriteFile(cfg, []byte(dup), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cfg + ".trvl.bak"); err != nil {
		t.Fatal(err)
	}
	err = runInstall("codex", true, false)
	if err == nil || !strings.Contains(err.Error(), "duplicate key") {
		t.Errorf("want Codex's load error, got %v", err)
	}
	if mustRead(t, cfg) != dup {
		t.Error("the malformed config was changed")
	}
	if _, statErr := os.Stat(cfg + ".trvl.bak"); !os.IsNotExist(statErr) {
		t.Errorf("a backup appeared (%v)", statErr)
	}
}
