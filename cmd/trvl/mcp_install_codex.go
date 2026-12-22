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
	"slices"
	"strings"
	"time"
)

// Seams for the MIK-11428 Codex delegation, with their production values.
var (
	// codexDeadline is the one deadline shared by every Codex subprocess call.
	codexDeadline = 30 * time.Second
	// installBinaryPath names the trvl binary written into the client config.
	installBinaryPath = trvlBinaryPath
	// codexRunner runs one Codex command; a test wraps it to see the context
	// each command is run with.
	codexRunner = runCodex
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
	// Codex's own words, both streams, exactly as printed (untrimmed), also on a timeout.
	streams := fmt.Sprintf("stdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("codex %q timed out (deadline %s); nothing was changed\n%s", args, codexDeadline, streams)
	}
	return nil, fmt.Errorf("codex %q failed: %v\n%s", args, err, streams)
}

// codexServer is one entry of `codex mcp list --json`: its name and, for a stdio
// server, the command and arguments Codex will launch.
type codexServer struct {
	Name    string
	Command string
	Args    []string
	// Disabled and NotStdio are set only when Codex says so; a listing that omits the
	// fields counts as enabled stdio.
	Disabled bool
	NotStdio bool
}

// codexServers lists the MCP servers Codex knows in home, from
// `codex mcp list --json`. The output is accepted only as a JSON array in which
// every element has a non-empty string name; anything else is an error, so a failure
// to load the config can never be read as "not installed".
func codexServers(ctx context.Context, codexPath, home string) ([]codexServer, error) {
	out, err := codexRunner(ctx, codexPath, home, "mcp", "list", "--json")
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Name      any   `json:"name"`
		Enabled   *bool `json:"enabled"`
		Transport struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"transport"`
	}
	// null decodes to an empty list without error: only a real array is accepted.
	if trimmed := bytes.TrimSpace(out); len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, fmt.Errorf("codex mcp list --json did not print a JSON array; stdout:\n%s", out)
	}
	if err := json.Unmarshal(out, &entries); err != nil {
		return nil, fmt.Errorf("codex mcp list --json printed something that is not a JSON array: %v; stdout:\n%s", err, out)
	}
	servers := make([]codexServer, 0, len(entries))
	for _, e := range entries {
		name, ok := e.Name.(string)
		if !ok || name == "" {
			return nil, fmt.Errorf("codex mcp list --json has an entry without a name; stdout:\n%s", out)
		}
		servers = append(servers, codexServer{
			Name: name, Command: e.Transport.Command, Args: e.Transport.Args,
			Disabled: e.Enabled != nil && !*e.Enabled,
			NotStdio: e.Transport.Type != "" && e.Transport.Type != "stdio",
		})
	}
	return servers, nil
}

func hasName(servers []codexServer, want string) bool {
	for _, s := range servers {
		if s.Name == want {
			return true
		}
	}
	return false
}

// launchProblem says why the listing does not show an enabled stdio server called name
// that starts exactly the given command with exactly the given arguments; "" means it
// does. The reason is that of the first entry with that name.
func launchProblem(servers []codexServer, name, command string, args []string) string {
	problem := "does not list " + name
	first := true
	for _, s := range servers {
		if s.Name != name {
			continue
		}
		var why string
		switch {
		case s.Disabled:
			why = "lists " + name + " as disabled"
		case s.NotStdio:
			why = "lists " + name + ", but not as a stdio server"
		case s.Command != command || !slices.Equal(s.Args, args):
			why = "lists " + name + " with a different command or arguments"
		default:
			return ""
		}
		if first {
			problem, first = why, false
		}
	}
	return problem
}
