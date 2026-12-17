package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// snapshotTree records every path under root with its type, mode and content (or
// link target), so a test can prove that a refused run touched nothing.
func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		entry := info.Mode().String()
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, _ := os.Readlink(path)
			entry += " -> " + target
		case info.Mode().IsRegular():
			data, _ := os.ReadFile(path)
			entry += " " + string(data)
		}
		snap[path] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func assertSnapshotsEqual(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p, b := range before {
		if a, ok := after[p]; !ok || a != b {
			t.Errorf("%s changed:\n before: %q\n after:  %q", p, b, a)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("%s appeared", p)
		}
	}
}

// MIK-11425: a dry run and a real run apply the same validation, so they give the
// same typed refusal, for the stated reason, for the same destination, and neither
// touches anything.
func TestPublishValidation_DryRunAndRealRunRefuseTheSame(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("link creation needs privileges on Windows")
	}
	cases := map[string]struct {
		reason string
		setup  func(t *testing.T, cfg string)
	}{
		"backup is the config": {"it is the same file as the config", func(t *testing.T, cfg string) {
			writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
			if err := os.Link(cfg, cfg+".trvl.bak"); err != nil {
				t.Skipf("hard links unavailable: %v", err)
			}
		}},
		"dangling config link": {"refusing to create", func(t *testing.T, cfg string) {
			if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(filepath.Dir(cfg), "nowhere"), cfg); err != nil {
				t.Fatal(err)
			}
		}},
		"dangling backup link": {"refusing to create", func(t *testing.T, cfg string) {
			writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
			if err := os.Symlink(filepath.Join(filepath.Dir(cfg), "nowhere"), cfg+".trvl.bak"); err != nil {
				t.Fatal(err)
			}
		}},
		"config is a directory": {"not a regular file", func(t *testing.T, cfg string) {
			if err := os.MkdirAll(cfg, 0o755); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, _ := publishFixture(t)
			tc.setup(t, cfg)
			home, _ := os.UserHomeDir()
			before := snapshotTree(t, home)
			var dryErr, realErr error
			captureStdout(t, func() { dryErr = runInstall("cursor", false, true) })
			captureStdout(t, func() { realErr = runInstall("cursor", false, false) })
			for run, err := range map[string]error{"dry run": dryErr, "real run": realErr} {
				var plan *configPlanError
				if !errors.As(err, &plan) || !plan.collision {
					t.Errorf("%s: want a typed refusal, got %v", run, err)
					continue
				}
				if !strings.Contains(err.Error(), tc.reason) {
					t.Errorf("%s: want reason %q, got %v", run, tc.reason, err)
				}
			}
			if dryErr != nil && realErr != nil && dryErr.Error() != realErr.Error() {
				t.Errorf("different refusals:\n dry:  %v\n real: %v", dryErr, realErr)
			}
			assertSnapshotsEqual(t, before, snapshotTree(t, home))
		})
	}
}
