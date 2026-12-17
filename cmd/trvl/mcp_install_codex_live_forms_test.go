package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// liveCodexEntry is one server as the real Codex lists it.
type liveCodexEntry struct {
	Name      string `json:"name"`
	Transport struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	} `json:"transport"`
}

// liveCodexList lists the servers the real Codex sees in the current CODEX_HOME. The
// call is bounded so a hung Codex cannot stall the opt-in run.
func liveCodexList(t *testing.T, path string) []liveCodexEntry {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "mcp", "list", "--json")
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("codex mcp list --json: %v", err)
	}
	var entries []liveCodexEntry
	if err := json.Unmarshal(out, &entries); err != nil {
		t.Fatalf("list output is not JSON: %v\n%s", err, out)
	}
	return entries
}

func liveCodexNames(t *testing.T, path string) []string {
	t.Helper()
	var names []string
	for _, e := range liveCodexList(t, path) {
		names = append(names, e.Name)
	}
	return names
}

func requireLiveCodex(t *testing.T) string {
	t.Helper()
	if os.Getenv("TRVL_TEST_LIVE_INTEGRATIONS") != "1" {
		t.Skip("set TRVL_TEST_LIVE_INTEGRATIONS=1 to run against the real codex CLI")
	}
	path, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex is not on PATH")
	}
	return path
}

// DETECT.1 and FORCE.1 against the real Codex TOML reader: an existing trvl entry in
// dotted, inline or quoted form is recognised and left alone without --force, and
// replaced by exactly one entry with --force.
func TestCodexLive_ExistingEntryForms(t *testing.T) {
	path := requireLiveCodex(t)
	forms := map[string]string{
		"dotted": "[mcp_servers]\ntrvl.command = \"/old/trvl\"\ntrvl.args = [\"mcp\"]\n",
		"inline": "mcp_servers = { trvl = { command = \"/old/trvl\", args = [\"mcp\"] } }\n",
		"quoted": "[mcp_servers.\"trvl\"]\ncommand = \"/old/trvl\"\nargs = [\"mcp\"]\n",
	}
	for name, body := range forms {
		t.Run(name, func(t *testing.T) {
			cfgText := "model = \"gpt\"\n" + body
			_, cfg := codexLive(t, cfgText)
			if got := liveCodexNames(t, path); len(got) != 1 || got[0] != "trvl" {
				t.Fatalf("the fixture is not a trvl entry for Codex: %v", got)
			}
			if err := runInstall("codex", false, false); err != nil {
				t.Fatal(err)
			}
			if mustRead(t, cfg) != cfgText {
				t.Error("without --force the config changed")
			}
			if err := runInstall("codex", true, false); err != nil {
				t.Fatalf("--force: %v", err)
			}
			bin, binErr := installBinaryPath()
			if binErr != nil {
				t.Fatal(binErr)
			}
			after := liveCodexList(t, path)
			if len(after) != 1 || after[0].Name != "trvl" || after[0].Transport.Command != bin ||
				!slices.Equal(after[0].Transport.Args, []string{"mcp"}) {
				t.Errorf("after --force Codex lists %+v, want one trvl entry running %q with [mcp]", after, bin)
			}
			if mustRead(t, cfg+".trvl.bak") != cfgText {
				t.Error("the backup does not hold the original config")
			}
		})
	}
}

// KEEP.1 against the real Codex: tables that only look like the trvl entry, or hold a
// hash sign in a quoted key, come out of an install byte for byte.
func TestCodexLive_UnrelatedTablesSurvive(t *testing.T) {
	path := requireLiveCodex(t)
	look := "['mcp_servers.trvl']\nnote = \"a table whose one quoted key contains a dot\"\n\n"
	hash := "[projects.\"/work/a#b\"]\ntrust = \"trusted\" # keep this comment\n"
	cfgText := "model = \"gpt\"\n\n" + look + hash
	_, cfg := codexLive(t, cfgText)
	if err := runInstall("codex", false, false); err != nil {
		t.Fatal(err)
	}
	got := mustRead(t, cfg)
	for _, part := range []string{look, hash} {
		if !strings.Contains(got, part) {
			t.Errorf("an unrelated table changed; config now:\n%s", got)
		}
	}
	if names := liveCodexNames(t, path); len(names) != 1 || names[0] != "trvl" {
		t.Errorf("Codex lists %v, want [trvl]", names)
	}
}
