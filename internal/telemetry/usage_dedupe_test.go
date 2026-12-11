package telemetry

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// Round-3 item (9): the receiver dedupes at query time by (install_id,
// usage_day, usage_nonce, capability), taking the max. That is only sound if a
// capability is never split across two reports of one snapshot, and if a
// resend repeats the same entries. This pins both on the client.
func TestUsageChunksNeverSplitACapabilityAndResendsRepeatEntries(t *testing.T) {
	r, clock, dir := testUsageRecorder(t)
	r.testNoIntervalGuard = true // two sends within the 20 h slot
	counts := fullDay(t)
	snap := usageSnapshot{InstallID: testInstallID, Day: "2026-12-09", Nonce: "aaaaaaaaaaaaaaaa", Counts: counts}

	bodies, ok := r.chunks(snap)
	if !ok || len(bodies) < 2 {
		t.Fatalf("a full day gave %d report(s) (ok=%v); the test needs a split day", len(bodies), ok)
	}
	seen := map[string]int{}
	for _, body := range bodies {
		var rep usageReport
		if err := json.Unmarshal(body, &rep); err != nil {
			t.Fatal(err)
		}
		for name := range usageEntries(t, rep.Usage) {
			seen[name]++
		}
	}
	for name := range counts {
		if seen[name] != 1 {
			t.Fatalf("capability %q is in %d reports of one snapshot, want exactly 1", name, seen[name])
		}
	}

	// A first send fails on its second report; the retry resends the first
	// report's entries unchanged.
	seedSnapshot(t, dir, snap.Day, snap.Nonce, testInstallID, counts)
	c := newUsageCollector(t)
	var failSecond atomic.Bool
	failSecond.Store(true)
	c.answer = func(n int, _ usageReport) (int, string) {
		if n == 2 && failSecond.Load() {
			return http.StatusServiceUnavailable, ""
		}
		return http.StatusNoContent, ""
	}
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	first := c.got()
	if len(first) != 2 {
		t.Fatalf("the failing send made %d request(s), want 2", len(first))
	}
	failSecond.Store(false)
	clock.now = clock.now.Add(usageClaimStale + time.Minute) // the claim is now stale
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("retry: %v", err)
	}
	retry := c.got()[2:]
	if len(retry) != len(bodies) {
		t.Fatalf("the retry made %d request(s), want all %d", len(retry), len(bodies))
	}
	// Every report, the failed one and the acknowledged one included, carries
	// exactly the entries of the matching original chunk.
	want := make([]string, len(bodies))
	for i, body := range bodies {
		var rep usageReport
		if err := json.Unmarshal(body, &rep); err != nil {
			t.Fatal(err)
		}
		want[i] = rep.Usage
	}
	for i, rep := range first {
		if rep.Usage != want[i] || rep.UsageNonce != snap.Nonce {
			t.Fatalf("first send, report %d differs from chunk %d", i+1, i+1)
		}
	}
	for i, rep := range retry {
		if rep.Usage != want[i] || rep.UsageNonce != snap.Nonce {
			t.Fatalf("retry, report %d differs from chunk %d", i+1, i+1)
		}
	}
}
