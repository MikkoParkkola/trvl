package telemetry

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

func claimNames(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, name := range usageFiles(t, dir) {
		if usageClaimPattern.MatchString(name) {
			out = append(out, name)
		}
	}
	return out
}

func TestUsageSendIsOldestFirstWithAtMostEightPostsAndKeepsTheRemainder(t *testing.T) {
	r, clock, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-05", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	// Four full days of wantFullDayChunks requests each: 1 + 4*2 = 9 requests in
	// all, one more than the budget, so the last file is cut after its first.
	seedSnapshot(t, dir, "2026-12-06", "bbbbbbbbbbbbbbbb", testInstallID, fullDay(t))
	seedSnapshot(t, dir, "2026-12-07", "cccccccccccccccc", testInstallID, fullDay(t))
	seedSnapshot(t, dir, "2026-12-08", "dddddddddddddddd", testInstallID, fullDay(t))
	seedSnapshot(t, dir, "2026-12-09", "eeeeeeeeeeeeeeee", testInstallID, fullDay(t))
	c := newUsageCollector(t)

	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	got := c.got()
	if len(got) != usageMaxPosts {
		t.Fatalf("first send made %d posts, want exactly %d", len(got), usageMaxPosts)
	}
	for i := 1; i < len(got); i++ {
		if got[i].UsageDay < got[i-1].UsageDay {
			t.Fatalf("post %d is day %s after day %s: not oldest first", i, got[i].UsageDay, got[i-1].UsageDay)
		}
	}
	if got[0].UsageDay != "2026-12-05" || got[len(got)-1].UsageDay != "2026-12-09" {
		t.Fatalf("first and last days = %s, %s", got[0].UsageDay, got[len(got)-1].UsageDay)
	}
	// The last file was cut after its first request: its claim stays intact.
	if claims := claimNames(t, dir); len(claims) != 1 {
		t.Fatalf("claims left = %v, want the one cut file", claims)
	}
	if snaps := snapshotFiles(t, dir); len(snaps) != 0 {
		t.Fatalf("snapshots left = %v, want none", snaps)
	}

	clock.now = clock.now.Add(21 * time.Hour)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("second send: %v", err)
	}
	seen := map[string]bool{}
	all := c.got()
	if len(all) < usageMaxPosts {
		t.Fatalf("only %d posts in total after the second send, want more than %d", len(all), usageMaxPosts)
	}
	for _, rep := range all[usageMaxPosts:] {
		if rep.UsageNonce != "eeeeeeeeeeeeeeee" {
			t.Fatalf("second send posted nonce %s, want the cut file's", rep.UsageNonce)
		}
		for name := range usageEntries(t, rep.Usage) {
			seen[name] = true
		}
	}
	if len(seen) != len(approvedNames(t)) {
		t.Fatalf("the second send covered %d capabilities, want all %d", len(seen), len(approvedNames(t)))
	}
	if left := usageFiles(t, dir); len(left) != 1 || left[0] != usageLastSendFile {
		t.Fatalf("files left = %v, want only %s", left, usageLastSendFile)
	}
}

func TestUsageSendKeepsTheClaimWhenAChunkFailsAndResendsEverythingLater(t *testing.T) {
	r, clock, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, fullDay(t))
	c := newUsageCollector(t)
	c.answer = func(n int, _ usageReport) (int, string) {
		if n == 2 {
			return http.StatusServiceUnavailable, ""
		}
		return http.StatusNoContent, ""
	}
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err == nil {
		t.Fatal("a failed chunk must be reported as an error")
	}
	if claims := claimNames(t, dir); len(claims) != 1 {
		t.Fatalf("claims = %v, want the failed file kept", claims)
	}

	c.answer = nil
	before := len(c.got())
	clock.now = clock.now.Add(21 * time.Hour)
	// The claim is old enough to take over only after usageClaimStale; the clock
	// moved far past it.
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if n := len(c.got()) - before; n != wantFullDayChunks {
		t.Fatalf("the retry posted %d chunks, want all %d again", n, wantFullDayChunks)
	}
	if left := usageFiles(t, dir); len(left) != 1 || left[0] != usageLastSendFile {
		t.Fatalf("files left = %v", left)
	}
}

func TestUsageSendDropsOnlyA422WithTheExactCode(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		drop   bool
	}{
		{"exact 422 code", 422, "usage_invalid", true},
		{"422 with extra text", 422, "usage_invalid: extra", false},
		{"422 with a newline", 422, "usage_invalid\n", false},
		{"422 with no body", 422, "", false},
		{"400", 400, "malformed json\n", false},
		{"413", 413, "payload too large\n", false},
		{"500", 500, "storage error\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _, dir := testUsageRecorder(t)
			seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
			c := newUsageCollector(t)
			c.answer = func(int, usageReport) (int, string) { return tc.status, tc.body }
			_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
			if n := len(c.got()); n != 1 {
				t.Fatalf("collector saw %d requests, want 1", n)
			}
			left := len(claimNames(t, dir)) + len(snapshotFiles(t, dir))
			if tc.drop && left != 0 {
				t.Fatalf("a final rejection must drop the file, %d left", left)
			}
			if !tc.drop && left != 1 {
				t.Fatalf("a non-final answer must keep the file, %d left", left)
			}
		})
	}
}

func TestUsageSendRetentionHasExactCutoffs(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	// Clock is 2026-12-10: 14 days back is 2026-11-26, the last day kept.
	kept := seedSnapshot(t, dir, "2026-11-26", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	lost := seedSnapshot(t, dir, "2026-11-25", "bbbbbbbbbbbbbbbb", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	c := newUsageCollector(t)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	got := c.got()
	if len(got) != 1 || got[0].UsageDay != "2026-11-26" {
		t.Fatalf("reports = %+v, want only the 14-day-old day", got)
	}
	for _, p := range []string{kept, lost} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s must be gone (sent or expired), stat err = %v", p, err)
		}
	}
}

func TestUsageSendWaitsTwentyHoursBetweenAttempts(t *testing.T) {
	r, clock, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-08", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	c := newUsageCollector(t)
	send := func() {
		t.Helper()
		if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
			t.Fatalf("send: %v", err)
		}
	}
	send()
	if n := len(c.got()); n != 1 {
		t.Fatalf("first send made %d posts, want 1", n)
	}
	seedSnapshot(t, dir, "2026-12-09", "bbbbbbbbbbbbbbbb", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	clock.now = clock.now.Add(20*time.Hour - time.Minute)
	send()
	if n := len(c.got()); n != 1 {
		t.Fatalf("a send 19h59m after the last made %d posts in total, want none new", n)
	}
	clock.now = clock.now.Add(time.Minute)
	send()
	if n := len(c.got()); n != 2 {
		t.Fatalf("a send 20h after the last made %d posts in total, want 2", n)
	}
}
