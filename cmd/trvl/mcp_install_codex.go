package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Seams for the MIK-11428 Codex delegation, with their production values.
var (
	// codexDeadline is the one deadline shared by every Codex subprocess call.
	codexDeadline = 30 * time.Second
	// installBinaryPath names the trvl binary written into the client config.
	installBinaryPath = trvlBinaryPath
)

// codexWaitDelay bounds how long the installer waits for inherited pipes after a
// Codex process was killed at the deadline.
const codexWaitDelay = 2 * time.Second

// codexConfigPath is $CODEX_HOME/config.toml when CODEX_HOME is set and non-empty,
// otherwise ~/.codex/config.toml: the file Codex itself edits.
func codexConfigPath(home string) string {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return filepath.Join(dir, "config.toml")
	}
	return filepath.Join(home, ".codex", "config.toml")
}

// codexEnv is the environment for a Codex call with CODEX_HOME pointed at home; the
// rest of the environment passes through.
func codexEnv(home string) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "CODEX_HOME=") {
			env = append(env, kv)
		}
	}
	return append(env, "CODEX_HOME="+home)
}

// runCodex runs the Codex CLI without a shell, arguments as a slice, in the given
// home, under ctx. A failure carries Codex's own output verbatim.
func runCodex(ctx context.Context, codexPath, home string, args ...string) ([]byte, error) {
	// #nosec G204 -- codexPath comes from exec.LookPath("codex"); the arguments are
	// fixed words plus the trvl binary path, passed as a slice with no shell.
	cmd := exec.CommandContext(ctx, codexPath, args...)
	cmd.Env = codexEnv(home)
	cmd.Dir = home
	cmd.WaitDelay = codexWaitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("codex %q timed out (deadline %s); nothing was changed", args, codexDeadline)
	}
	// Codex's own words, both streams, unchanged.
	var text []string
	if s := strings.TrimSpace(stdout.String()); s != "" {
		text = append(text, s)
	}
	if s := strings.TrimSpace(stderr.String()); s != "" {
		text = append(text, s)
	}
	return nil, fmt.Errorf("codex %q failed: %v\n%s", args, err, strings.Join(text, "\n"))
}

// codexServers lists the MCP server names Codex knows in home, from
// `codex mcp list --json`. The output is accepted only as a JSON array in which
// every element has a non-empty string name; anything else is an error, so a failure
// to load the config can never be read as "not installed".
func codexServers(ctx context.Context, codexPath, home string) ([]string, error) {
	out, err := runCodex(ctx, codexPath, home, "mcp", "list", "--json")
	if err != nil {
		return nil, err
	}
	var entries []map[string]any
	// null decodes to an empty list without error: only a real array is accepted.
	if trimmed := bytes.TrimSpace(out); len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, fmt.Errorf("codex mcp list --json did not print a JSON array:\n%s", trimmed)
	}
	if err := json.Unmarshal(out, &entries); err != nil {
		return nil, fmt.Errorf("codex mcp list --json printed something that is not a JSON array: %v\n%s", err, bytes.TrimSpace(out))
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		name, ok := e["name"].(string)
		if !ok || name == "" {
			return nil, fmt.Errorf("codex mcp list --json has an entry without a name:\n%s", bytes.TrimSpace(out))
		}
		names = append(names, name)
	}
	return names, nil
}

func hasName(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}
