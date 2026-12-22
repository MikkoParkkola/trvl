//go:build unix

package cookies

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MIK-11546: the page address reaches osascript as an argument, never as part
// of the script text. A fake osascript on PATH records every call.

func fakeOsascript(t *testing.T) (callFile func(n int) string) {
	t.Helper()
	dir := t.TempDir()
	page := strings.Repeat("0123456789", 12) // longer than the 100 characters a read needs
	// Each record is written to a .part file and renamed, so a read never sees
	// half a record.
	script := "#!/bin/sh\n" +
		"n=1\n" +
		"while [ -e '" + dir + "/call'$n ]; do n=$((n+1)); done\n" +
		"f='" + dir + "/call'$n\n" +
		": > \"$f.part\"\n" +
		"for a in \"$@\"; do printf '%s\\0' \"$a\" >> \"$f.part\"; done\n" +
		"mv \"$f.part\" \"$f\"\n" +
		"printf '%s' '" + page + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "osascript"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake osascript: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func(n int) string { return filepath.Join(dir, "call"+string(rune('0'+n))) }
}

func recordedCall(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("osascript was not started for %s: %v", filepath.Base(path), err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

// The open call is exactly [-e, script, a fixed word, address]; the script reads
// the address from its arguments (the fixed word keeps an address that starts
// with a dash from being read as an option) and does not contain it.
func TestBrowserReadPageWith_PassesTheURLAsAnArgument(t *testing.T) {
	const url = `https://read-argv.test/a?b="c"&d='e'\f"; do shell script "x"`
	for _, browser := range []string{"Google Chrome", "Safari"} {
		t.Run(browser, func(t *testing.T) {
			callFile := fakeOsascript(t)
			if _, err := browserReadPageWith(context.Background(), browser, url, 1); err != nil {
				t.Fatalf("browserReadPageWith: %v", err)
			}
			first, second := recordedCall(t, callFile(1)), recordedCall(t, callFile(2))

			if len(first) != 4 || first[0] != "-e" || first[2] != "open" || first[3] != url {
				t.Fatalf("first call = %q, want [-e <script> open <address>]", first)
			}
			script := first[1]
			if !strings.HasPrefix(script, "on run argv\nset theURL to item 2 of argv\n") {
				t.Errorf("script does not start by reading the address from its arguments: %q", script)
			}
			if !strings.HasSuffix(script, "\nend run") {
				t.Errorf("script does not end with end run: %q", script)
			}
			if !strings.Contains(script, `tell application "`+browser+`"`) {
				t.Errorf("script does not address %s: %q", browser, script)
			}
			if strings.Contains(script, "read-argv.test") || strings.Contains(script, "shell script") {
				t.Errorf("the address is part of the script text: %q", script)
			}
			if n := strings.Count(script, "theURL"); n != 2 {
				t.Errorf("theURL appears %d times, want 2 (set once, used once): %q", n, script)
			}

			if len(second) != 2 || second[0] != "-e" || !strings.Contains(second[1], "document.body.innerText") {
				t.Errorf("second call = %q, want [-e <read script>]", second)
			}
			if strings.Contains(strings.Join(second, "\x00"), "read-argv.test") {
				t.Errorf("the read call carries the address: %q", second)
			}
			if _, err := os.Stat(callFile(3)); err == nil {
				t.Error("osascript was started a third time")
			}
		})
	}
}

// The deny-list that stripped quotes and backslashes is gone: the address
// arrives unchanged, because it is no longer part of any script.
func TestBrowserReadPageWith_KeepsTheAddressUnchanged(t *testing.T) {
	callFile := fakeOsascript(t)
	const url = `https://read-argv.test/"quoted"\path`
	if _, err := browserReadPageWith(context.Background(), "Google Chrome", url, 1); err != nil {
		t.Fatalf("browserReadPageWith: %v", err)
	}
	got := recordedCall(t, callFile(1))
	if last := got[len(got)-1]; last != url {
		t.Fatalf("address argument = %q, want %q", last, url)
	}
}
