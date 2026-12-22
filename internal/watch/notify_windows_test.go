//go:build windows

package watch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// MIK-11546: run the real constant read script under the real PowerShell and
// show that the text comes back as data. The show half is not run (a
// NotifyIcon on a build machine may hang); evaluation could only happen in the
// read half, which is what this exercises.
func TestPowerShellReadScript_ReturnsTheTextLiterally(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	payloads := []string{
		"Grand $(New-Item -ItemType File -Path '" + marker + "') Hotel",
		"back`tick and `$(x) and \"double\" and 'single'",
		"semi; pipe | amp & dollar $env:USERNAME ${env:PATH}",
		"line one\nline two",
	}
	for _, payload := range payloads {
		script := notifyPSRead + `[Console]::Out.Write($t + '|' + $m)`
		cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
		cmd.Env = append(os.Environ(),
			notifyEnvTitle+"=trvl: Price Alert!",
			notifyEnvMessage+"="+payload,
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("powershell failed for %q: %v\n%s", payload, err, out)
		}
		want := "trvl: Price Alert!|" + payload
		if got := strings.ReplaceAll(string(out), "\r\n", "\n"); got != want {
			t.Fatalf("payload %q came back as %q, want %q", payload, got, want)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("payload %q ran a command: %s exists", payload, marker)
		}
	}
}
