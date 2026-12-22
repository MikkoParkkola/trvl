//go:build unix

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// MIK-11546: openBrowser passes the URL to the launcher as one argument. A fake
// launcher on PATH records what it was started with.
func TestOpenBrowser_OneArgumentCommand(t *testing.T) {
	const url = "https://open-argv.test/a?b=1&c=2|d=^e&f=%PATH%&g=\"h\"&i='j'"
	launcher := map[string]string{"darwin": "open", "linux": "xdg-open"}[runtime.GOOS]
	if launcher == "" {
		t.Skip("no launcher fake for " + runtime.GOOS)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "args")
	script := "#!/bin/sh\n: > '" + out + "'\n" +
		"for a in \"$@\"; do printf '%s\\0' \"$a\" >> '" + out + "'; done\n"
	if err := os.WriteFile(filepath.Join(dir, launcher), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", launcher, err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := openBrowser(url); err != nil {
		t.Fatalf("openBrowser: %v", err)
	}
	// openBrowser starts the launcher and does not wait for it, so poll briefly.
	var raw []byte
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(out); err == nil && len(b) > 0 {
			raw = b
			break
		}
	}
	got := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	if want := []string{url}; !reflect.DeepEqual(got, want) {
		t.Fatalf("launched with %q, want %q", got, want)
	}
}
