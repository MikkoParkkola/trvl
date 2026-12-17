package main

import (
	"fmt"
	"strings"
	"testing"
)

// 3. A forced reinstall replaces the table at its original position; the output is
// compared whole for a quoted trvl table followed by comments and another table.
func TestCodexTight_ForceReplacesAtTheOriginalPosition(t *testing.T) {
	calls := installFakeCodex(t)
	const before = "model = \"gpt\"\n\n[mcp_servers.\"trvl\"]\ncommand = \"old\"\nargs = [\"mcp\"]\n\n# keep this comment\n[mcp_servers.other]\ncommand = \"x\" # trailing\n"
	_, cfg := codexLive(t, before)
	if err := runInstall("codex", true, false); err != nil {
		t.Fatal(err)
	}
	bin, _ := trvlBinaryPath()
	// The fake replaces the table's own lines and keeps the blank line and the comment
	// that follow it, as the measured CLI keeps comments.
	want := "model = \"gpt\"\n\n[mcp_servers.trvl]\ncommand = " + fmt.Sprintf("%q", bin) + "\nargs = [\"mcp\"]\n\n# keep this comment\n[mcp_servers.other]\ncommand = \"x\" # trailing\n"
	got := mustRead(t, cfg)
	if got != want {
		t.Errorf("--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if !strings.Contains(got, "[mcp_servers.other]") || len(codexCalls(t, calls)) != 3 {
		t.Errorf("unexpected result or call count: %v", codexCalls(t, calls))
	}
}

// 4. Installed (quoted entry) without --force: exactly one list call, the message, and
// the live bytes unchanged.
func TestCodexTight_InstalledQuotedEntryWithoutForce(t *testing.T) {
	calls := installFakeCodex(t)
	const before = "[mcp_servers.\"trvl\"]\ncommand = \"old\"\nargs = [\"mcp\"]\n"
	_, cfg := codexLive(t, before)
	var err error
	out := captureStdout(t, func() { err = runInstall("codex", false, false) })
	if err != nil {
		t.Fatal(err)
	}
	if got := codexCalls(t, calls); len(got) != 1 || got[0][1] != "mcp list --json" {
		t.Errorf("want exactly one list call, got %v", got)
	}
	if !strings.Contains(out, "already installed") {
		t.Errorf("message: %q", out)
	}
	if mustRead(t, cfg) != before {
		t.Error("the live bytes changed")
	}
}
