//go:build darwin

package watch

import (
	"os/exec"
	"strings"
	"testing"
)

// MIK-11546: run the real constant argument-reading line under the real
// osascript. CI has no macOS job, so this one runs on a developer Mac. The
// show line is not run: it would put a banner on the screen.
func TestOsascriptReadScript_ReturnsTheTextLiterally(t *testing.T) {
	cases := []struct{ title, msg string }{
		{"trvl: Price Alert!", "-h x-canonical-private-synchronous:1"},
		{"trvl: Price Alert!", ""},
		{"trvl: Price Alert!", `$(x) "double" 'single' \ back; | & <b>`},
		{"-t", "-e display dialog"},
	}
	for _, c := range cases {
		cmd := exec.Command("osascript",
			"-e", "on run argv",
			"-e", notifyOSARead,
			"-e", `return t & "|" & m`,
			"-e", "end run",
			"notify", c.title, c.msg)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("osascript failed for %q %q: %v\n%s", c.title, c.msg, err, out)
		}
		want := c.title + "|" + c.msg
		if got := strings.TrimSuffix(string(out), "\n"); got != want {
			t.Fatalf("%q %q came back as %q, want %q", c.title, c.msg, got, want)
		}
	}
}
