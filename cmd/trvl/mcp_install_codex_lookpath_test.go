package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Only "not found" selects the fallback: a codex that exists but cannot be used
// (here: found only through a relative PATH entry) is reported, not worked around.
func TestCodexFallback_OtherLookPathErrorsAreReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH lookup of the current directory differs on Windows")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "codex"), data, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("PATH", ".")
	_, cfg := codexLive(t, "")

	err = runInstall("codex", false, false)
	if err == nil || !errors.Is(err, exec.ErrDot) || !strings.Contains(err.Error(), "codex") {
		t.Fatalf("want the LookPath error reported as itself, got %v", err)
	}
	if _, statErr := os.Stat(cfg); !os.IsNotExist(statErr) {
		t.Errorf("the fallback wrote a config (%v)", statErr)
	}
}
