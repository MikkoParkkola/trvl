package telemetry

// Section-7 REDs (pr966-r2-design.md section 7): D2, D7, D8, D9; D10 and the
// wild-future-stamp case pass on the head and are compatibility tests.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/filelock"
)

func sendOneDay(t *testing.T) (*usageRecorder, *usageClock, string, *usageCollector) {
	t.Helper()
	r, clock, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	return r, clock, dir, newUsageCollector(t)
}

func writeStamp(t *testing.T, dir string, at time.Time) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, usageLastSendFile), []byte(at.Format(time.RFC3339)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// D2: a snapshot other users can read is not ours to send.
func TestRED_UsageSnapshotReadableByOthersIsNotSent(t *testing.T) {
	skipOnWindows(t, "no group bits on Windows")
	r, _, dir := testUsageRecorder(t)
	path := seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 0 {
		t.Fatalf("a group-readable snapshot was sent (%d report(s))", n)
	}
}

// D7: a last send stamped up to 20 h in the future (a clock moved back a
// little) still holds the slot.
func TestRED_UsageSlotHeldByANearFutureStamp(t *testing.T) {
	r, clock, dir, c := sendOneDay(t)
	writeStamp(t, dir, clock.now.Add(time.Hour))
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 0 {
		t.Fatalf("sent %d report(s) although the last send is stamped 1 h ahead", n)
	}
}

// D7: a last-send stamp that cannot be read for a transient reason defers the
// send; it is not taken for a missing stamp.
func TestRED_UsageTransientStampReadDefers(t *testing.T) {
	r, clock, dir, c := sendOneDay(t)
	writeStamp(t, dir, clock.now.Add(-time.Hour))
	testHookReadState = func(p string) error {
		if filepath.Base(p) == usageLastSendFile {
			return errors.New("injected EIO")
		}
		return nil
	}
	t.Cleanup(func() { testHookReadState = nil })
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 0 {
		t.Fatalf("sent %d report(s) although the last-send stamp could not be read", n)
	}
}

// D8: a cancel that lands after the lock is taken stops the send before the
// stamp is written.
func TestRED_UsageCancelAfterTheLockWritesNoStamp(t *testing.T) {
	r, _, dir, c := sendOneDay(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	testHookAfterLock = func(lockPath string) {
		if filepath.Base(lockPath) == usageLockFile {
			cancel()
		}
	}
	t.Cleanup(func() { testHookAfterLock = nil })
	_ = r.Send(ctx, c.srv.URL, c.srv.Client())
	if _, err := os.Lstat(filepath.Join(dir, usageLastSendFile)); err == nil {
		t.Fatal("a cancelled send still wrote the last-send stamp")
	}
	if n := len(c.got()); n != 0 {
		t.Fatalf("a cancelled send posted %d report(s)", n)
	}
}

// D9: a send lock held elsewhere makes Send give up fast, without sending.
func TestRED_UsageSendGivesUpFastOnAHeldLock(t *testing.T) {
	r, _, dir, c := sendOneDay(t)
	unlock, err := filelock.Lock(context.Background(), filepath.Join(dir, usageLockFile))
	if err != nil {
		t.Skipf("no file lock here: %v", err)
	}
	defer unlock()
	start := time.Now()
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if took := time.Since(start); took > time.Second {
		t.Fatalf("Send waited %v for a held lock, want under 1 s", took.Round(time.Millisecond))
	}
	if n := len(c.got()); n != 0 {
		t.Fatalf("Send posted %d report(s) without the lock", n)
	}
}

// Compatibility (D7): a stamp 30 h in the future is a wild stamp; the slot is free.
func TestCompat_UsageWildFutureStampFreesTheSlot(t *testing.T) {
	r, clock, dir, c := sendOneDay(t)
	writeStamp(t, dir, clock.now.Add(30*time.Hour))
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 1 {
		t.Fatalf("sent %d report(s) with a stamp 30 h ahead, want 1", n)
	}
}

// Compatibility (D10): two recorders whose first Record runs at once on a fresh
// install both record.
func TestCompat_UsageConcurrentFirstUseBothRecord(t *testing.T) {
	r1, _, dir := testUsageRecorder(t)
	r2 := newUsageRecorder(r1.cfg)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, r := range []*usageRecorder{r1, r2} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r.Record("search_flights", OutcomeOK)
		}()
	}
	close(start)
	wg.Wait()
	if files := snapshotFiles(t, dir); len(files) != 2 {
		t.Fatalf("snapshots after two concurrent first records = %v, want 2", files)
	}
}
