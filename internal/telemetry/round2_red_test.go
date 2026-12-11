package telemetry

// REDs for the round-2 design (pr966-r2-design.md section 6), usage client
// only. Identity and heartbeat REDs live on feat/mik-6568-identity (MIK-6568).

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func skipOnWindows(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip(why)
	}
}

// muse F1 / GPT G1: install-id found present but rejected (a hard-linked
// secret) must get a fresh id. A different linked secret swapped in before the
// locked step, with its other name removed, must never be accepted.
func TestRED_InstallIDRejectsAThirdFileSwappedInUnderTheLock(t *testing.T) {
	dir := t.TempDir()
	elsewhere := t.TempDir()
	first := filepath.Join(elsewhere, "secret-a")
	if err := os.WriteFile(first, []byte(testInstallID), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, installIDFile)
	if err := os.Link(first, path); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	third := filepath.Join(elsewhere, "secret-b")
	if err := os.WriteFile(third, []byte(otherInstall), 0o600); err != nil {
		t.Fatal(err)
	}
	testHookAfterLock = func(lockPath string) {
		if filepath.Base(lockPath) != installIDFile+".lock" {
			return
		}
		_ = os.Remove(path)
		_ = os.Link(third, path)
		_ = os.Remove(third) // now the swapped-in file has one link
	}
	t.Cleanup(func() { testHookAfterLock = nil })

	if id, _ := installID(dir); id == otherInstall {
		t.Fatalf("the third file swapped in under the lock was accepted as the install id %q", id)
	}
}

// A lock whose name was swapped after it was taken guards nothing: the send
// must not go ahead.
func TestRED_UsageSendRefusesASwappedLock(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	c := newUsageCollector(t)
	testHookAfterLock = func(lockPath string) {
		if filepath.Base(lockPath) != usageLockFile {
			return
		}
		_ = os.Rename(lockPath, lockPath+".old")
		_ = os.WriteFile(lockPath, nil, 0o600)
	}
	t.Cleanup(func() { testHookAfterLock = nil })

	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 0 {
		t.Fatalf("Send went ahead after its lock file was swapped: %d reports", n)
	}
}

// A usage directory other users can write to is not ours to record into.
func TestRED_UsageNotRecordedInAGroupWritableDir(t *testing.T) {
	skipOnWindows(t, "no group write bit on Windows")
	r, _, dir := testUsageRecorder(t)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	r.Record("search_flights", OutcomeOK)
	if files := snapshotFiles(t, dir); len(files) != 0 {
		t.Fatalf("recorded into a group-writable usage dir: %v", files)
	}
}

// A tick whose context is already done sends nothing, not even once.
func TestRED_UsageTickSendsNothingAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sent := 0
	runUsageTick(ctx, make(chan time.Time), func() { sent++ })
	if sent != 0 {
		t.Fatalf("a cancelled tick sent %d time(s), want 0", sent)
	}
}

// Compatibility: a fresh install creates the usage directory owner-only and
// records into it.
func TestCompat_UsageDirCreatedPrivateOnFirstRecord(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	r.Record("search_flights", OutcomeOK)
	if files := snapshotFiles(t, dir); len(files) != 1 {
		t.Fatalf("snapshots after the first record = %v, want 1", files)
	}
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("usage dir mode = %v (%v), want 0700", info.Mode().Perm(), err)
	}
}

// Compatibility: a write whose final rename fails leaves no temp file behind.
func TestCompat_FailedSnapshotWriteLeavesNoTemp(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	r.Record("search_flights", OutcomeOK)
	path := firstSnapshotPath(t, dir)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// A non-empty directory where the snapshot goes makes the rename fail.
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.Record("search_flights", OutcomeOK)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != filepath.Base(path) {
			t.Fatalf("a failed write left %q behind", e.Name())
		}
	}
}
