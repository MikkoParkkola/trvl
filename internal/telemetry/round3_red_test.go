package telemetry

// Round-3 REDs (code review of the round-2 fixes).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/filelock"
)

// (1) An existing install-id that cannot be read for a transient reason keeps
// the identity: no id this run, nothing written.
func TestRED3_InstallIDTransientReadKeepsTheID(t *testing.T) {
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

	if id, _ := installID(dir); id != "" {
		t.Fatalf("id = %q after a transient read error, want \"\"", id)
	}
	if data, _ := os.ReadFile(path); string(data) != testInstallID {
		t.Fatalf("install-id rewritten to %q after a transient read error", data)
	}
}

// (2) When another caller replaced a rejected install-id while this one waited
// for the lock, this caller must not replace it again.
func TestRED3_InstallIDDoesNotReplaceAnotherCallersRepair(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, installIDFile)
	if err := os.WriteFile(path, []byte("not-an-id"), 0o600); err != nil {
		t.Fatal(err)
	}
	testHookAfterLock = func(lockPath string) {
		if filepath.Base(lockPath) != installIDFile+".lock" {
			return
		}
		// The other caller's repair: a new file renamed into place.
		tmp := path + ".other"
		_ = os.WriteFile(tmp, []byte(otherInstall), 0o600)
		_ = os.Rename(tmp, path)
	}
	t.Cleanup(func() { testHookAfterLock = nil })

	id, _ := installID(dir)
	if data, _ := os.ReadFile(path); string(data) != otherInstall {
		t.Fatalf("the other caller's repaired id was replaced with %q (returned %q)", data, id)
	}
}

// (3) A lock that cannot be had means no new id: never an unlocked write.
func TestRED3_InstallIDLockTimeoutMintsNothing(t *testing.T) {
	dir := t.TempDir()
	unlock, err := filelock.Lock(context.Background(), filepath.Join(dir, installIDFile+".lock"))
	if err != nil {
		t.Skipf("no file lock here: %v", err)
	}
	defer unlock()

	if id, _ := installID(dir); id != "" {
		t.Fatalf("id = %q minted without the lock, want \"\"", id)
	}
	if _, err := os.Lstat(filepath.Join(dir, installIDFile)); err == nil {
		t.Fatal("install-id was written without the lock")
	}
}

// (10) A claim stamped in the future (the clock was corrected backwards) is
// abandoned, not stranded until the clock catches up.
func TestRED3_UsageFutureDatedClaimIsRetried(t *testing.T) {
	r, clock, dir := testUsageRecorder(t)
	snap := seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	claimFile(t, snap, clock.now, -48*time.Hour) // taken "two days from now"
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 1 {
		t.Fatalf("a future-dated claim sent %d report(s), want 1", n)
	}
}
