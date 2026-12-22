//go:build unix

package cookies

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// MIK-11546: the page address reaches osascript as an argument, never as part
// of the script text. A fake osascript on PATH records every call.

func fakeOsascript(t *testing.T) (callFile func(n int) string) {
	t.Helper()
	dir := t.TempDir()
	page := strings.Repeat("0123456789", 12) // longer than the 100 characters a read needs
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

func TestBrowserReadPageWith_PassesTheURLAsAnArgument(t *testing.T) {
	const url = `https://read-argv.test/a?b="c"&d='e'\f"; do shell script "x"`
	cases := []struct {
		browser string
		want    []string
	}{
		{"Google Chrome", []string{
			"-e", "on run argv",
			"-e", "set theURL to item 2 of argv",
			"-e", `tell application "Google Chrome"`,
			"-e", "activate",
			"-e", "if (count of windows) = 0 then",
			"-e", "make new window",
			"-e", "end if",
			"-e", "set URL of active tab of front window to theURL",
			"-e", "end tell",
			"-e", "end run",
			"open", url,
		}},
		{"Safari", []string{
			"-e", "on run argv",
			"-e", "set theURL to item 2 of argv",
			"-e", `tell application "Safari"`,
			"-e", "activate",
			"-e", "if (count of documents) = 0 then",
			"-e", "make new document",
			"-e", "end if",
			"-e", "set URL of front document to theURL",
			"-e", "end tell",
			"-e", "end run",
			"open", url,
		}},
	}
	for _, c := range cases {
		t.Run(c.browser, func(t *testing.T) {
			callFile := fakeOsascript(t)
			if _, err := browserReadPageWith(context.Background(), c.browser, url, 1); err != nil {
				t.Fatalf("browserReadPageWith: %v", err)
			}
			second := recordedCall(t, callFile(2))
			if want := []string{"-e", readScripts[c.browser]}; !reflect.DeepEqual(second, want) {
				t.Fatalf("second call:\n got %q\nwant %q", second, want)
			}
			if _, err := os.Stat(callFile(3)); err == nil {
				t.Fatal("osascript was started a third time")
			}
			if got := recordedCall(t, callFile(1)); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("first call:\n got %q\nwant %q", got, c.want)
			}
			for i, a := range recordedCall(t, callFile(1))[:len(c.want)-1] {
				if strings.Contains(a, "read-argv.test") {
					t.Fatalf("the read call carries the address in argument %d: %q", i, a)
				}
			}
		})
	}
}

// readScripts are the scripts of the second call, which reads the page text and
// takes no address.
var readScripts = map[string]string{
	"Google Chrome": "tell application \"Google Chrome\"\n\texecute front window's active tab javascript \"document.body.innerText\"\nend tell",
	"Safari":        "tell application \"Safari\"\n\tdo JavaScript \"document.body.innerText\" in front document\nend tell",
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
