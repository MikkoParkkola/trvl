package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A fake `codex` executable for the MIK-11428 tests: the test binary re-executes
// itself under the name codex (codex.exe on Windows), so the same tests run on
// POSIX and Windows and need no shell script. It speaks just enough of
// `codex mcp list --json` and `codex mcp add NAME -- CMD ARGS...` to be a stand-in
// for the measured CLI (codex-cli 0.177.4), and edits $CODEX_HOME/config.toml the
// way the measured CLI does: other content is kept, an existing trvl table is
// replaced in place.
//
// Behaviour switches (comma list in FAKE_CODEX_MODE): list-nameless, list-hang,
// add-fail, add-hang, add-noop. FAKE_CODEX_LOG names a file that receives one line
// per call: the CODEX_HOME seen and the argv.

const fakeCodexNameEnv = "TRVL_FAKE_CODEX"

// isFakeCodex reports whether this process was started as the fake codex.
func isFakeCodex() bool {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	return name == "codex" && os.Getenv(fakeCodexNameEnv) == "1"
}

func fakeHas(mode string) bool {
	for _, m := range strings.Split(os.Getenv("FAKE_CODEX_MODE"), ",") {
		if m == mode {
			return true
		}
	}
	return false
}

func fakeCodexMain() int {
	if len(os.Args) == 2 && os.Args[1] == "hold" {
		return holdPipes()
	}
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		fmt.Fprintln(os.Stderr, "fake codex: CODEX_HOME is not set")
		return 2
	}
	if logPath := os.Getenv("FAKE_CODEX_LOG"); logPath != "" {
		f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			cwd, _ := os.Getwd()
			line, _ := json.Marshal(fakeCall{Home: home, Cwd: cwd, Argv: os.Args[1:]})
			_, wErr := fmt.Fprintf(f, "%s\n", line)
			if cErr := f.Close(); wErr == nil {
				wErr = cErr
			}
			if wErr != nil {
				fmt.Fprintf(os.Stderr, "fake codex: cannot write the call log: %v\n", wErr)
				return 2
			}
		}
	}
	_ = os.MkdirAll(filepath.Join(home, "tmp"), 0o755) // the real CLI leaves a scratch directory
	cfgPath := filepath.Join(home, "config.toml")
	raw, _ := os.ReadFile(cfgPath)
	lines := strings.SplitAfter(string(raw), "\n")

	trvlTables := 0
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[mcp_servers.") && strings.HasSuffix(t, "]") {
			n := strings.Trim(strings.TrimSuffix(strings.TrimPrefix(t, "[mcp_servers."), "]"), `"`)
			if n == "trvl" {
				trvlTables++
			}
		}
	}
	if trvlTables > 1 {
		fmt.Fprintf(os.Stderr, "Error: failed to load bootstrap configuration\n\nCaused by:\n    0: %s:10:14: duplicate key\n", cfgPath)
		return 1
	}
	args := os.Args[1:]
	switch {
	case len(args) == 3 && args[0] == "mcp" && args[1] == "list" && args[2] == "--json":
		if fakeHas("list-hang") {
			time.Sleep(15 * time.Second)
		}
		if dir := os.Getenv("FAKE_CODEX_LIST_GATE"); dir != "" {
			// Hold the listing until the test releases it: the test sees the file
			// "listing" appear, decides how long the listing takes, then creates
			// "release". Only the first listing is held.
			if _, err := os.Stat(filepath.Join(dir, "listing")); err != nil {
				_ = os.WriteFile(filepath.Join(dir, "listing"), nil, 0o600)
				for i := 0; i < 3000; i++ { // a bound, so a lost test cannot leave this process behind
					if _, rErr := os.Stat(filepath.Join(dir, "release")); rErr == nil {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
		}
		if ms := os.Getenv("FAKE_CODEX_LIST_DELAY_MS"); ms != "" {
			var d int
			if _, sErr := fmt.Sscan(ms, &d); sErr != nil {
				fmt.Fprintf(os.Stderr, "fake codex: FAKE_CODEX_LIST_DELAY_MS %q is not a number: %v\n", ms, sErr)
				return 2
			}
			time.Sleep(time.Duration(d) * time.Millisecond)
		}
		if raw, ok := os.LookupEnv("FAKE_CODEX_LIST_RAW"); ok {
			fmt.Print(raw) // a listing that is not what Codex prints
			return 0
		}
		if _, err := os.Stat(filepath.Join(home, ".added")); err == nil {
			// The listing after an add: it can be made to fail, to be invalid, or to omit trvl.
			switch os.Getenv("FAKE_CODEX_FINAL_LIST") {
			case "fail":
				fmt.Fprintln(os.Stderr, "Error: final listing failed")
				return 1
			case "badjson":
				fmt.Println("this is not json")
				return 0
			case "omit":
				fmt.Println("[]")
				return 0
			}
		}
		if fakeHas("list-nameless") {
			fmt.Println(`[{"enabled":true}]`)
			return 0
		}
		out := fakeServers(lines)
		data, _ := json.Marshal(out)
		fmt.Println(string(data))
		return 0
	case len(args) >= 5 && args[0] == "mcp" && args[1] == "add" && args[2] == "trvl" && args[3] == "--":
		if dir := os.Getenv("FAKE_CODEX_PAUSE_DIR"); dir != "" {
			// Pause during the call: the test edits the live config, then lets us go on.
			_ = os.WriteFile(filepath.Join(dir, "paused"), nil, 0o600)
			for i := 0; i < 500; i++ {
				if _, err := os.Stat(filepath.Join(dir, "resume")); err == nil {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
		}
		if fakeHas("add-hang") || fakeHas("add-fail") {
			// A failing or stuck add leaves a distinguishable partial result behind.
			_ = os.WriteFile(cfgPath, []byte("# PARTIAL RESULT of an add that did not finish\n"), 0o600)
		}
		if fakeHas("add-hang-orphan") {
			// Hang, with a child that keeps the inherited output pipes open past the deadline.
			if err := startHolder(); err != nil {
				fmt.Fprintln(os.Stderr, "fake codex:", err)
				return 1
			}
			time.Sleep(time.Minute)
		}
		if fakeHas("add-hang") {
			time.Sleep(time.Minute)
		}
		if fakeHas("add-fail") {
			fmt.Print("  add stdout line  \n\n")
			fmt.Fprint(os.Stderr, "Error: add exploded\n\n")
			return 1
		}
		if fakeHas("add-orphan") {
			// Exit successfully while a child still holds the inherited pipes.
			if err := startHolder(); err != nil {
				fmt.Fprintln(os.Stderr, "fake codex:", err)
				return 1
			}
			fmt.Println("Added global MCP server 'trvl'.")
			return 0
		}
		if fakeHas("add-noop") {
			fmt.Println("Added global MCP server 'trvl'.")
			return 0
		}
		quoted := make([]string, 0, len(args)-5)
		for _, a := range args[5:] {
			quoted = append(quoted, fmt.Sprintf("%q", a))
		}
		block := fmt.Sprintf("[mcp_servers.trvl]\ncommand = %q\nargs = [%s]\n", args[4], strings.Join(quoted, ", "))
		// The trvl table is replaced where it stands (its old lines up to the next
		// header are dropped); with no trvl table the block is appended.
		var kept strings.Builder
		skipping, replaced := false, false
		for _, l := range lines {
			t := strings.TrimSpace(l)
			if skipping && (t == "" || strings.HasPrefix(t, "#")) {
				skipping = false // blank and comment lines after a table belong to what follows
			}
			if strings.HasPrefix(t, "[") {
				skipping = t == "[mcp_servers.trvl]" || t == `[mcp_servers."trvl"]`
				if skipping && !replaced {
					kept.WriteString(block)
					replaced = true
				}
			}
			if !skipping {
				kept.WriteString(l)
			}
		}
		body := kept.String()
		if !replaced {
			body = strings.TrimRight(body, "\n")
			if body != "" {
				body += "\n\n"
			}
			body += block
		}
		if err := os.WriteFile(cfgPath, []byte(body), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			return 1
		}
		_ = os.WriteFile(filepath.Join(home, ".added"), nil, 0o600) // marks the listing after an add
		fmt.Println("Added global MCP server 'trvl'.")
		return 0
	}
	fmt.Fprintf(os.Stderr, "fake codex: unsupported arguments %q\n", args)
	return 2
}

// startHolder starts a child of the fake that keeps the inherited output pipes open
// until the test releases it (FAKE_CODEX_HOLD_DIR/child-stop), and returns once the
// child has started, so no sleep decides whether the pipe holder existed.
func startHolder() error {
	dir := os.Getenv("FAKE_CODEX_HOLD_DIR")
	if dir == "" {
		return fmt.Errorf("FAKE_CODEX_HOLD_DIR is not set")
	}
	child := exec.Command(os.Args[0], "hold")
	child.Env = os.Environ()
	child.Stdout, child.Stderr = os.Stdout, os.Stderr
	if err := child.Start(); err != nil {
		return err
	}
	for i := 0; i < 500; i++ {
		if _, err := os.Stat(filepath.Join(dir, "child-started")); err == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("the holder child never started")
}

// holdPipes is the child: it announces itself, waits for the stop file (at most 30 s,
// so a forgotten test cannot leave it for long), and records that it has exited.
func holdPipes() int {
	dir := os.Getenv("FAKE_CODEX_HOLD_DIR")
	_ = os.WriteFile(filepath.Join(dir, "child-started"), nil, 0o600)
	for i := 0; i < 1500; i++ {
		if _, err := os.Stat(filepath.Join(dir, "child-stop")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = os.WriteFile(filepath.Join(dir, "child-exited"), nil, 0o600)
	return 0
}

// fakeServers builds the `codex mcp list --json` entries from config lines: each
// [mcp_servers.NAME] table with its command and args, shaped like the measured CLI
// (name, enabled, transport{type, command, args}).
func fakeServers(lines []string) []map[string]any {
	out := []map[string]any{}
	var cur map[string]any
	var transport map[string]any
	for _, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "[mcp_servers.") && strings.HasSuffix(t, "]"):
			name := strings.Trim(strings.TrimSuffix(strings.TrimPrefix(t, "[mcp_servers."), "]"), `"`)
			transport = map[string]any{"type": "stdio", "command": "", "args": []string{}}
			cur = map[string]any{"name": name, "enabled": true, "transport": transport}
			out = append(out, cur)
		case strings.HasPrefix(t, "["):
			cur, transport = nil, nil
		case cur != nil && strings.HasPrefix(t, "command = "):
			v := strings.TrimPrefix(t, "command = ")
			if strings.HasPrefix(v, "'") {
				transport["command"] = strings.Trim(v, "'")
			} else {
				var s string
				_ = json.Unmarshal([]byte(v), &s)
				transport["command"] = s
			}
		case cur != nil && strings.HasPrefix(t, "args = "):
			var a []string
			if json.Unmarshal([]byte(strings.TrimPrefix(t, "args = ")), &a) == nil {
				transport["args"] = a
			}
		}
	}
	return out
}

// installPipeHolder lets the fake start a pipe-holding child. The test controls its
// life: the child is released and has exited before the temporary directories go
// (it matters on Windows, where a running process pins its directory). It returns the
// directory the child reports in.
func installPipeHolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_CODEX_HOLD_DIR", dir)
	t.Cleanup(func() {
		if _, err := os.Stat(filepath.Join(dir, "child-started")); err != nil {
			return // the child never started: nothing to stop
		}
		_ = os.WriteFile(filepath.Join(dir, "child-stop"), nil, 0o600)
		for i := 0; i < 500; i++ {
			if _, err := os.Stat(filepath.Join(dir, "child-exited")); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Errorf("the pipe-holding child did not exit")
	})
	return dir
}

// installFakeCodex puts a fake codex first on PATH and returns the call log path.
func installFakeCodex(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := "codex"
	if runtime.GOOS == "windows" {
		name = "codex.exe"
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "codex.log")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(fakeCodexNameEnv, "1")
	t.Setenv("FAKE_CODEX_LOG", logPath)
	t.Setenv("FAKE_CODEX_MODE", "")
	return logPath
}

// noCodexOnPath makes sure no codex executable can be found.
func noCodexOnPath(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

// fakeCall is one logged call of the fake codex.
type fakeCall struct {
	Home string   // CODEX_HOME seen by the call
	Cwd  string   // working directory of the call
	Argv []string // arguments after the program name
}

// codexCallsFull returns every logged call with its home, working directory and argv.
func codexCallsFull(t *testing.T, logPath string) []fakeCall {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var calls []fakeCall
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var c fakeCall
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatalf("bad log line %q: %v", line, err)
		}
		calls = append(calls, c)
	}
	return calls
}

// codexCalls returns the logged calls as {CODEX_HOME, argv joined by spaces} pairs.
func codexCalls(t *testing.T, logPath string) [][2]string {
	t.Helper()
	var calls [][2]string
	for _, c := range codexCallsFull(t, logPath) {
		calls = append(calls, [2]string{c.Home, strings.Join(c.Argv, " ")})
	}
	return calls
}
