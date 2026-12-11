package telemetry

// REDs for the round-2 design (pr966-r2-design.md section 6). Each fails on the
// head before the file-access model for the reason named in its message.

import (
	"context"
	"errors"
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

// A transient read error must leave a stored id alone and send no id this run.
func TestRED_InstallIdentityTransientReadKeepsTheID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, installIDFile)
	if err := os.WriteFile(path, []byte(testInstallID), 0o600); err != nil {
		t.Fatal(err)
	}
	testHookReadState = func(p string) error {
		if filepath.Base(p) == installIDFile {
			return errors.New("injected EIO")
		}
		return nil
	}
	t.Cleanup(func() { testHookReadState = nil })

	id, _ := installIdentity(dir, time.Now())
	if id != "" {
		t.Fatalf("id = %q after a transient read error, want \"\" (no id this run)", id)
	}
	if data, _ := os.ReadFile(path); string(data) != testInstallID {
		t.Fatalf("install-id rewritten to %q after a transient read error, want the original kept", data)
	}
}

// A minted id that could not be saved must not be sent.
func TestRED_InstallIdentityUnsavedMintIsNotReturned(t *testing.T) {
	skipOnWindows(t, "directory permissions do not block writes on Windows")
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if probe, err := os.CreateTemp(dir, "probe"); err == nil {
		_ = probe.Close()
		_ = os.Remove(probe.Name())
		t.Skip("directory is writable despite 0500 (running as root)")
	}
	if id, _ := installIdentity(dir, time.Now()); id != "" {
		t.Fatalf("id = %q although it could not be saved, want \"\"", id)
	}
}

// A reader running between a new id's publication and its day must never pair
// the new id with the old install's day.
func TestRED_InstallIdentityNewIDNeverPairsWithTheOldDay(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, installDateFile), []byte("2026-01-01"), 0o600); err != nil {
		t.Fatal(err)
	}
	var innerID, innerDay string
	testHookAfterMint = func() {
		testHookAfterMint = nil
		innerID, innerDay = installIdentity(dir, time.Now())
	}
	t.Cleanup(func() { testHookAfterMint = nil })

	outerID, _ := installIdentity(dir, time.Now())
	if innerDay == "2026-01-01" {
		t.Fatalf("a concurrent reader got id %q (minted %q) with the old install's day 2026-01-01", innerID, outerID)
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

// heartbeatHits counts heartbeat POSTs a fake receiver got.
func heartbeatHits(t *testing.T) (url string, hits func() int) {
	t.Helper()
	c := newUsageCollector(t)
	return c.srv.URL, func() int {
		n := 0
		for _, rep := range c.got() {
			if rep.Event == heartbeatEvent {
				n++
			}
		}
		return n
	}
}

// waitHits returns the hit count once it is non-zero or after d.
func waitHits(hits func() int, d time.Duration) int {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if n := hits(); n > 0 {
			return n
		}
		time.Sleep(10 * time.Millisecond)
	}
	return hits()
}

// A heartbeat whose daily slot could not be recorded must not be sent.
func TestRED_HeartbeatNotSentWhenTheSlotCannotBeRecorded(t *testing.T) {
	skipOnWindows(t, "HOME does not move the home directory on Windows")
	clearEnv(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	// A directory where the stamp goes: it reads as no stamp, and cannot be
	// replaced by a file.
	if err := os.MkdirAll(filepath.Join(home, ".trvl", heartbeatFile, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	url, hits := heartbeatHits(t)
	dialHeartbeat(context.Background(), "1.0.0", url)
	if n := waitHits(hits, time.Second); n != 0 {
		t.Fatalf("heartbeat sent %d time(s) although its daily slot could not be recorded", n)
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

// ~/.revaluator belongs to other products: trvl never creates it.
func TestRED_MachineIDNeverCreatesTheRevaluatorDir(t *testing.T) {
	home := t.TempDir()
	id := machineID(home)
	if _, err := os.Lstat(filepath.Join(home, ".revaluator")); err == nil {
		t.Fatalf("~/.revaluator was created (machine id %q); it must never be", id)
	}
	if id != "" {
		t.Fatalf("machine id = %q without ~/.revaluator, want \"\"", id)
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

// symlinkedHome points HOME/.trvl at target and returns the home.
func symlinkedHome(t *testing.T, target string) string {
	t.Helper()
	skipOnWindows(t, "HOME does not move the home directory on Windows")
	clearEnv(t)
	home := t.TempDir()
	if err := os.Symlink(target, filepath.Join(home, ".trvl")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	t.Setenv("HOME", home)
	return home
}

// A ~/.trvl that resolves to a directory other users can write to is skipped.
func TestRED_HeartbeatSkipsAGroupWritableStateDir(t *testing.T) {
	target := t.TempDir()
	if err := os.Chmod(target, 0o770); err != nil {
		t.Fatal(err)
	}
	symlinkedHome(t, target)
	url, hits := heartbeatHits(t)
	dialHeartbeat(context.Background(), "1.0.0", url)
	entries, _ := os.ReadDir(target)
	if len(entries) != 0 {
		t.Fatalf("telemetry wrote %d file(s) into a group-writable state dir", len(entries))
	}
	if n := waitHits(hits, 500*time.Millisecond); n != 0 {
		t.Fatalf("heartbeat sent from a group-writable state dir")
	}
}

// Compatibility: a ~/.trvl symlinked to the user's own private directory keeps
// working (dotfile managers do this).
func TestCompat_HeartbeatWorksThroughAnOwnedSymlink(t *testing.T) {
	target := t.TempDir()
	if err := os.Chmod(target, 0o700); err != nil {
		t.Fatal(err)
	}
	symlinkedHome(t, target)
	url, hits := heartbeatHits(t)
	dialHeartbeat(context.Background(), "1.0.0", url)
	if id, ok := readState(filepath.Join(target, installIDFile)); !ok || !machineIDOK(id) {
		t.Fatalf("no install id in the symlink's owned target: %q", id)
	}
	if n := waitHits(hits, 2*time.Second); n != 1 {
		t.Fatalf("heartbeat sent %d time(s) through an owned symlink, want 1", n)
	}
}

// Compatibility: a machine id that still has the election's second link is the
// winner and is kept, never replaced.
func TestCompat_MachineIDKeepsAWinnerWithTwoLinks(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".revaluator")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "machine-id")
	if err := os.WriteFile(path, []byte(testInstallID), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, filepath.Join(dir, "machine-id-staging")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if id := machineID(home); id != testInstallID {
		t.Fatalf("machine id = %q, want the two-link winner kept", id)
	}
	if data, _ := os.ReadFile(path); string(data) != testInstallID {
		t.Fatalf("machine-id replaced with %q", data)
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
