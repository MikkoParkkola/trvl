package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// MIK-11425: a dry run and a real run apply the same validation, so they give the
// same typed refusal for the same destination.
func TestPublishValidation_DryRunAndRealRunRefuseTheSame(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("link creation needs privileges on Windows")
	}
	cases := map[string]func(t *testing.T, cfg string){
		"backup is the config": func(t *testing.T, cfg string) {
			writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
			if err := os.Link(cfg, cfg+".trvl.bak"); err != nil {
				t.Skipf("hard links unavailable: %v", err)
			}
		},
		"dangling config link": func(t *testing.T, cfg string) {
			if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(filepath.Dir(cfg), "nowhere"), cfg); err != nil {
				t.Fatal(err)
			}
		},
		"dangling backup link": func(t *testing.T, cfg string) {
			writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
			if err := os.Symlink(filepath.Join(filepath.Dir(cfg), "nowhere"), cfg+".trvl.bak"); err != nil {
				t.Fatal(err)
			}
		},
		"config is a directory": func(t *testing.T, cfg string) {
			if err := os.MkdirAll(cfg, 0o755); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, _ := publishFixture(t)
			setup(t, cfg)
			var dryErr, realErr error
			captureStdout(t, func() { dryErr = runInstall("cursor", false, true) })
			captureStdout(t, func() { realErr = runInstall("cursor", false, false) })
			if realErr == nil {
				t.Fatal("the real run was not refused")
			}
			if dryErr == nil {
				t.Fatalf("the dry run was not refused; the real run said: %v", realErr)
			}
			if dryErr.Error() != realErr.Error() {
				t.Errorf("different refusals:\n dry:  %v\n real: %v", dryErr, realErr)
			}
		})
	}
}
