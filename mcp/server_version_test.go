package mcp

import (
	"encoding/json"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/selfupdate"
)

// serverInfo.version comes from the same resolver as the CLI, so a
// `go install …@vX.Y.Z` build reports its tag to MCP clients (#918).
func TestServerVersionIsResolvedAtInit(t *testing.T) {
	if want := selfupdate.ResolveVersion("dev", debug.ReadBuildInfo); serverVersion != want {
		t.Errorf("serverVersion = %q, want the resolved %q", serverVersion, want)
	}
	resp := NewServer().handleInitialize(&Request{JSONRPC: "2.0", ID: 1, Method: "initialize", Params: json.RawMessage(`{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t","version":"1"}}`)})
	raw, _ := json.Marshal(resp)
	if !strings.Contains(string(raw), `"version":"`+serverVersion+`"`) {
		t.Errorf("initialize does not report serverVersion %q: %s", serverVersion, raw)
	}
}
