package main

import (
	"strings"
	"testing"
)

// A forced reinstall whose add did nothing (the old entry is still listed, with the
// old command) must fail: the name alone does not prove the requested command.
func TestCodexForce_NoOpAddWithAStaleEntryFails(t *testing.T) {
	installFakeCodex(t)
	t.Setenv("FAKE_CODEX_MODE", "add-noop")
	const before = "[mcp_servers.trvl]\ncommand = \"/old/trvl\"\nargs = [\"mcp\"]\n"
	_, cfg := codexLive(t, before)
	err := runInstall("codex", true, false)
	if err == nil || !strings.Contains(err.Error(), "lists trvl with a different command or arguments") {
		t.Fatalf("want the post-add check to fail, got %v", err)
	}
	if mustRead(t, cfg) != before {
		t.Error("the live config changed")
	}
}
