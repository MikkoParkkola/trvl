package main

import (
	"strings"
	"testing"
)

// The listing after `add` must show trvl enabled and as a stdio server: Codex
// prints both fields, and a disabled or non-stdio entry is not an installed trvl.
func TestCodexInstall_PostAddListingMustBeEnabledStdio(t *testing.T) {
	entry := func(extra string) string {
		return `[{"name":"trvl",` + extra + `"transport":{"type":"stdio","command":"` + "BIN" + `","args":["mcp"]}}]`
	}
	cases := map[string]string{
		"disabled":  entry(`"enabled":false,`),
		"not stdio": strings.Replace(entry(`"enabled":true,`), `"type":"stdio"`, `"type":"streamable_http"`, 1),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			installFakeCodex(t)
			bin, err := installBinaryPath()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("FAKE_CODEX_LIST_RAW", strings.Replace(raw, "BIN", strings.ReplaceAll(bin, `\`, `\\`), 1))
			_, cfg := codexLive(t, codexCfgWithTrvl)
			err = runInstall("codex", true, false)
			if err == nil || !strings.Contains(err.Error(), "does not show trvl") {
				t.Fatalf("want the post-add check to refuse, got %v", err)
			}
			if mustRead(t, cfg) != codexCfgWithTrvl {
				t.Error("the live config changed")
			}
		})
	}
}
