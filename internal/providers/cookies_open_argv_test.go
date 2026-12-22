//go:build unix

package providers

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// MIK-11546: the plain branches of defaultOpenURL pass the URL as one argument.
// A fake launcher on PATH records what it was started with.
func TestDefaultOpenURL_OneArgumentCommands(t *testing.T) {
	const url = "https://open-argv.test/a?b=1&c=2|d=^e&f=%PATH%&g=\"h\"&i='j'"
	cases := []struct {
		goos, launcher string
		want           []string
	}{
		{"darwin", "open", []string{url}},
		{"linux", "xdg-open", []string{url}},
		{"windows", "rundll32", []string{"url.dll,FileProtocolHandler", url}},
	}
	for _, c := range cases {
		t.Run(c.goos, func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "args")
			script := "#!/bin/sh\n: > '" + out + "'\n" +
				"for a in \"$@\"; do printf '%s\\0' \"$a\" >> '" + out + "'; done\n"
			if err := os.WriteFile(filepath.Join(dir, c.launcher), []byte(script), 0o755); err != nil {
				t.Fatalf("write fake %s: %v", c.launcher, err)
			}
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

			if err := defaultOpenURL(c.goos, "", url); err != nil {
				t.Fatalf("defaultOpenURL: %v", err)
			}
			// The launcher is reaped in the background and defaultOpenURL does not
			// wait for it, so poll briefly for what it recorded.
			var raw []byte
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
				if b, err := os.ReadFile(out); err == nil && len(b) > 0 {
					raw = b
					break
				}
			}
			if len(raw) == 0 {
				t.Fatal("the launcher was not started")
			}
			got := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("launched with %q, want %q", got, c.want)
			}
		})
	}
}
