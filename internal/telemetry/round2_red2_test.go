package telemetry

// Second batch of round-2 REDs (pr966-r2-design.md section 3 as revised in 6).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// G2: a sender configured the way the CLI configures it must still refuse a
// name that is not on the shared list.
func TestRED_UsageCLISenderRefusesAnUnknownName(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	r.cfg.Capabilities = map[string]bool{"other": true} // ConfigureUsage(v, nil)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"not_a_tool": {Calls: 1}})
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 0 {
		t.Fatalf("a CLI-configured sender posted %d report(s) naming not_a_tool", n)
	}
}

// G3: a claim that could not be read for a transient reason stays for a retry.
func TestRED_UsageTransientClaimReadKeepsTheClaim(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	testHookReadState = func(p string) error {
		if strings.Contains(filepath.Base(p), ".upload-") {
			return errors.New("injected EIO")
		}
		return nil
	}
	t.Cleanup(func() { testHookReadState = nil })
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if claims := claimNames(t, dir); len(claims) != 1 {
		t.Fatalf("claims after a transient read error = %v, want the one claim kept", claims)
	}
}

// G4: cleanup never reaches outside the usage directory, even when the usage
// directory itself is a symlink to somewhere else.
func TestRED_UsageCleanupStaysInsideTheUsageDir(t *testing.T) {
	skipOnWindows(t, "directory symlinks need privileges on Windows")
	r, _, dir := testUsageRecorder(t)
	outside := t.TempDir()
	old := filepath.Join(outside, "2026-11-01-aaaaaaaaaaaaaaaa.json")
	if err := os.WriteFile(old, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if _, err := os.Lstat(old); err != nil {
		t.Fatalf("a file outside the usage dir was removed through a symlink: %v", err)
	}
}

// G6: the time compared with the last send is read under the lock. A sender
// whose clock was read before it waited for the lock must still be refused
// when another sender took the slot meanwhile.
func TestRED_UsageSlotTimeIsReadUnderTheLock(t *testing.T) {
	r, clock, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	taken := clock.now.Add(5 * time.Minute) // the other sender's slot
	if err := os.WriteFile(filepath.Join(dir, usageLastSendFile), []byte(taken.Format(time.RFC3339)), 0o600); err != nil {
		t.Fatal(err)
	}
	locked := false
	testHookAfterLock = func(string) { locked = true }
	t.Cleanup(func() { testHookAfterLock = nil })
	r.cfg.Now = func() time.Time {
		if locked {
			return clock.now.Add(6 * time.Minute) // time passed while waiting
		}
		return clock.now
	}
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 0 {
		t.Fatalf("sent %d report(s) one minute after another sender took the slot", n)
	}
}

// G8: a snapshot with a second link elsewhere is not sent.
func TestRED_UsageLinkedSnapshotIsNotSent(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	path := seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	elsewhere := filepath.Join(t.TempDir(), "kept")
	if err := os.Link(path, elsewhere); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 0 {
		t.Fatalf("a hard-linked snapshot was sent (%d report(s))", n)
	}
	if _, err := os.Lstat(elsewhere); err != nil {
		t.Fatalf("the other link was touched: %v", err)
	}
}
