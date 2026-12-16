//go:build !windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A FIFO at the config path is refused before it is read: reading one would block
// forever. The run is time-bounded, and nothing is created or changed.
func TestPublishValidation_FifoConfigIsRefused(t *testing.T) {
	cfg, _ := publishFixture(t)
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(cfg, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	home, _ := os.UserHomeDir()
	before := snapshotTree(t, home)

	for _, dryRun := range []bool{true, false} {
		done := make(chan error, 1)
		go func() {
			var err error
			captureStdout(t, func() { err = runInstall("cursor", false, dryRun) })
			done <- err
		}()
		select {
		case err := <-done:
			var plan *configPlanError
			if !errors.As(err, &plan) || !strings.Contains(err.Error(), "not a regular file") {
				t.Errorf("dryRun=%v: want a typed 'not a regular file' refusal, got %v", dryRun, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("dryRun=%v: the install blocked on the FIFO", dryRun)
		}
	}
	assertSnapshotsEqual(t, before, snapshotTree(t, home))
}
