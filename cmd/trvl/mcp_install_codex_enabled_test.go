package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// The listing after `add` must show trvl enabled, as a stdio server, with the
// requested command and arguments. Each way to fall short is refused with its own
// reason, and the live config is left alone.
func TestCodexInstall_PostAddListingRefusalsNameTheirReason(t *testing.T) {
	cases := []struct {
		name, enabled, transport, command, reason string
	}{
		{"disabled", `"enabled":false,`, "stdio", "BIN", "lists trvl as disabled"},
		{"not stdio", `"enabled":true,`, "streamable_http", "BIN", "not as a stdio server"},
		{"other command", `"enabled":true,`, "stdio", "/somewhere/else", "different command or arguments"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			installFakeCodex(t)
			bin, err := installBinaryPath()
			if err != nil {
				t.Fatal(err)
			}
			command := c.command
			if command == "BIN" {
				command = bin
			}
			quoted, err := json.Marshal(command)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("FAKE_CODEX_LIST_RAW", `[{"name":"trvl",`+c.enabled+`"transport":{"type":"`+c.transport+`","command":`+string(quoted)+`,"args":["mcp"]}}]`)
			_, cfg := codexLive(t, codexCfgWithTrvl)
			err = runInstall("codex", true, false)
			if err == nil || !strings.Contains(err.Error(), c.reason) {
				t.Fatalf("want a refusal saying %q, got %v", c.reason, err)
			}
			if mustRead(t, cfg) != codexCfgWithTrvl {
				t.Error("the live config changed")
			}
		})
	}
}
