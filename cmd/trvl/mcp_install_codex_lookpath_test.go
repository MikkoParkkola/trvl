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

// A codex that is on PATH but cannot run (not executable, a dangling link, a
// directory) is a broken install to report, not an absent one: LookPath calls all
// three "not found", and the fallback must not take them for a missing CLI.
func TestCodexFallback_BrokenCodexOnPathIsReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix file modes and symlinks")
	}
	cases := map[string]func(t *testing.T, path string){
		"not executable": func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"dangling link": func(t *testing.T, path string) {
			if err := os.Symlink(filepath.Join(filepath.Dir(path), "gone"), path); err != nil {
				t.Fatal(err)
			}
		},
		"directory": func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			setup(t, filepath.Join(dir, "codex"))
			t.Setenv("PATH", dir)
			_, cfg := codexLive(t, "")

			err := runInstall("codex", false, false)
			if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, "codex")) {
				t.Fatalf("want an error naming %s, got %v", filepath.Join(dir, "codex"), err)
			}
			if _, statErr := os.Stat(cfg); !os.IsNotExist(statErr) {
				t.Errorf("the fallback wrote a config (%v)", statErr)
			}
		})
	}
}
