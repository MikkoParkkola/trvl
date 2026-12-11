package telemetry

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestUsageTwoSendersClaimAFileOnce(t *testing.T) {
	_, _, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	c := newUsageCollector(t)

	// A barrier holds both senders just before the claim, so both reach the
	// rename at the same moment.
	var arrive sync.WaitGroup
	arrive.Add(2)
	barrier := func() {
		arrive.Done()
		arrive.Wait()
	}
	var senders []*usageRecorder
	for i := 0; i < 2; i++ {
		r, _, _ := testUsageRecorder(t)
		r.cfg.Dir = dir
		r.testNoIntervalGuard = true
		r.testHookBeforeClaim = barrier
		senders = append(senders, r)
	}
	var done sync.WaitGroup
	for _, r := range senders {
		done.Add(1)
		go func() {
			defer done.Done()
			_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
		}()
	}
	done.Wait()

	if n := len(c.got()); n != 1 {
		t.Fatalf("collector saw %d reports, want the file sent exactly once", n)
	}
	if left := usageFiles(t, dir); len(left) > 1 {
		t.Fatalf("files left = %v", left)
	}
}

func TestUsageAckNeverDeletesANewerSnapshotUnderTheOldName(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	original := seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	r.testHookAfterClaim = func(string) {
		// The live process, past midnight in its own mind, rewrites the day.
		seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 9}})
	}
	c := newUsageCollector(t)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	got := c.got()
	if len(got) != 1 || usageEntries(t, got[0].Usage)["search_flights"].Calls != 1 {
		t.Fatalf("reports = %+v, want the claimed (older) counts", got)
	}
	if snap := readSnapshot(t, original); totalCalls(snap) != 9 {
		t.Fatalf("the newer snapshot was lost or changed: %+v", snap)
	}
	if claims := claimNames(t, dir); len(claims) != 0 {
		t.Fatalf("claims left = %v", claims)
	}
}

// claimName is the name of a claim taken at the given time: the time is part
// of the name, so it is there the instant the claim is.
func claimName(snapshot string, takenAt time.Time) string {
	return snapshot + ".upload-" + strconv.FormatInt(takenAt.Unix(), 10) + "-dddddddddddddddd"
}

// claimFile turns a seeded snapshot into a claim taken the given time ago.
func claimFile(t *testing.T, snapshot string, now time.Time, age time.Duration) string {
	t.Helper()
	claim := claimName(snapshot, now.Add(-age))
	if err := os.Rename(snapshot, claim); err != nil {
		t.Fatal(err)
	}
	// A recent mtime must not make an old claim look active: only the name counts.
	if err := os.Chtimes(claim, now, now); err != nil {
		t.Fatal(err)
	}
	return claim
}

func TestUsageClaimsAreTakenOverOnlyAtTenMinutesIdle(t *testing.T) {
	r, clock, dir := testUsageRecorder(t)
	fresh := claimFile(t, seedSnapshot(t, dir, "2026-12-08", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}}), clock.now, usageClaimStale-time.Second)
	stale := claimFile(t, seedSnapshot(t, dir, "2026-12-09", "bbbbbbbbbbbbbbbb", testInstallID, map[string]usageCount{"search_flights": {Calls: 2}}), clock.now, usageClaimStale)
	c := newUsageCollector(t)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	got := c.got()
	if len(got) != 1 || got[0].UsageNonce != "bbbbbbbbbbbbbbbb" {
		t.Fatalf("reports = %+v, want only the claim idle exactly 10 minutes", got)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("a claim idle 9m59s is still active and must stay: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("the stale claim should be gone after its send, stat err = %v", err)
	}
}

func TestUsageTakingOverAStaleClaimKeepsTheNewerSnapshot(t *testing.T) {
	r, clock, dir := testUsageRecorder(t)
	claimFile(t, seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 3}}), clock.now, time.Hour)
	// The recorder has since recreated the original name with a larger count.
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 5}})
	c := newUsageCollector(t)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	calls := map[int]bool{}
	for _, rep := range c.got() {
		calls[usageEntries(t, rep.Usage)["search_flights"].Calls] = true
	}
	if !calls[3] || !calls[5] {
		t.Fatalf("reports carried counts %v, want both the claim's 3 and the newer 5", calls)
	}
	if left := usageFiles(t, dir); len(left) != 1 || left[0] != usageLastSendFile {
		t.Fatalf("files left = %v, want only %s", left, usageLastSendFile)
	}
}

func TestUsageSendTouchesOnlyFilesWithAValidName(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	// An old send attempt, so the interval does not hold this run back.
	if err := os.WriteFile(filepath.Join(dir, usageLastSendFile), []byte("2026-12-01T00:00:00Z"), 0o600); err != nil {
		t.Fatal(err)
	}
	strays := []string{
		"2026-12-09-bbbbbbbbbbbbbbbb.json.tmp-12345-abcdef",
		"orphan.tmp",
		"2026-12-09-xyz.json",
		"2026-12-09-aaaaaaaaaaaaaaaa",
		"notes.txt",
	}
	for _, name := range strays {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("stray "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := newUsageCollector(t)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	if n := len(c.got()); n != 1 {
		t.Fatalf("collector saw %d reports, want only the valid snapshot's", n)
	}
	for _, name := range strays {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(got, []byte("stray "+name)) {
			t.Fatalf("%s must be untouched, got %q, err %v", name, got, err)
		}
	}
}
