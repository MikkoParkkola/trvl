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

// A codex that is on PATH but cannot run (not executable, a dangling link) is a
// broken install to report, not an absent one: LookPath calls both "not found", and
// the fallback must not take them for a missing CLI.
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

// A directory is not an install: LookPath and every shell skip directories, so a
// folder called codex (in a PATH directory, in the current directory through an empty
// PATH component, or a link to one) leaves the normal not-installed route in place.
func TestCodexFallback_ADirectoryNamedCodexIsNotABrokenInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix PATH rules and symlinks")
	}
	for name, tc := range map[string]struct {
		pathEnv func(dir string) string
		chdir   bool
		link    bool
	}{
		"in a PATH directory":      {pathEnv: func(dir string) string { return dir }},
		"in the current directory": {pathEnv: func(string) string { return ":" }, chdir: true},
		"link to a directory":      {pathEnv: func(dir string) string { return dir }, link: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "codex")
			if tc.link {
				real := filepath.Join(dir, "real-dir")
				if err := os.Mkdir(real, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(real, target); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Mkdir(target, 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.chdir {
				t.Chdir(dir)
			}
			t.Setenv("PATH", tc.pathEnv(dir))
			_, cfg := codexLive(t, "")
			if err := runInstall("codex", false, false); err != nil {
				t.Fatalf("a directory named codex must not block the install: %v", err)
			}
			if _, statErr := os.Stat(cfg); statErr != nil {
				t.Errorf("the not-installed route wrote no config (%v)", statErr)
			}
		})
	}
}

// An empty PATH component means the current directory on Unix: a non-executable
// codex file there is a broken install too.
func TestCodexFallback_BrokenCodexInAnEmptyPathComponentIsReported(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an empty PATH component is not the current directory on Windows")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("PATH", ":")
	_, cfg := codexLive(t, "")
	err := runInstall("codex", false, false)
	if err == nil || !strings.Contains(err.Error(), "codex") {
		t.Fatalf("want an error naming the broken codex, got %v", err)
	}
	if _, statErr := os.Stat(cfg); !os.IsNotExist(statErr) {
		t.Errorf("the fallback wrote a config (%v)", statErr)
	}
}
