package main

import (
	"fmt"
	"strings"
	"testing"
)

// 11. The dry run prints the complete quoted argv of the add it would run, and the
// fallback prints and writes the complete entry text.
func TestCodexTight_DryRunPrintsTheCompleteQuotedArgv(t *testing.T) {
	installFakeCodex(t)
	const awkward = "/opt/my tools/tr\tvl"
	orig := installBinaryPath
	installBinaryPath = func() (string, error) { return awkward, nil }
	t.Cleanup(func() { installBinaryPath = orig })
	codexLive(t, codexFixtureCfg)
	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, true) })
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(" %q %q %q %q %q %q\n", "mcp", "add", "trvl", "--", awkward, "mcp")
	if !strings.Contains(out, want) {
		t.Errorf("the dry run lacks the complete quoted argv %q:\n%s", want, out)
	}
}

func TestCodexTight_FallbackEntryTextIsExact(t *testing.T) {
	noCodexOnPath(t)
	const path = `C:\Program Files\trvl\trvl.exe`
	orig := installBinaryPath
	installBinaryPath = func() (string, error) { return path, nil }
	t.Cleanup(func() { installBinaryPath = orig })
	_, cfg := codexLive(t, "")
	wantEntry := "[mcp_servers.trvl]\ncommand = '" + path + "'\nargs = [\"mcp\"]\n"

	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, true) })
	if err != nil || !strings.Contains(out, wantEntry) {
		t.Errorf("the dry run must print the full entry %q: %v\n%s", wantEntry, err, out)
	}
	if err := runInstall("codex", false, false); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, cfg); got != wantEntry {
		t.Errorf("written entry = %q, want %q", got, wantEntry)
	}
	// An existing config is refused with that same full entry text.
	writeInstallFile(t, cfg, []byte(codexFixtureCfg))
	err = runInstall("codex", false, false)
	if err == nil || !strings.Contains(err.Error(), wantEntry) {
		t.Errorf("the refusal must carry the full entry %q: %v", wantEntry, err)
	}
}
