package telemetry

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUsageSendPostsASnapshotAndDeletesIt(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	counts := map[string]usageCount{
		"search_flights": {Calls: 3, Empty: 1, Errors: 1},
		"get_weather":    {Calls: 2},
	}
	path := seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, counts)
	c := newUsageCollector(t)

	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	got := c.got()
	if len(got) != 1 {
		t.Fatalf("collector got %d reports, want 1", len(got))
	}
	rep := got[0]
	if rep.Project != "trvl" || rep.Event != "usage" || rep.Version != "1.33.0" ||
		rep.Runtime != "linux/amd64/go1.27.4" || rep.InstallID != testInstallID ||
		rep.UsageDay != "2026-12-09" || rep.UsageNonce != "aaaaaaaaaaaaaaaa" {
		t.Fatalf("report fields = %+v", rep)
	}
	entries := usageEntries(t, rep.Usage)
	if len(entries) != len(counts) {
		t.Fatalf("usage = %q, want %d entries", rep.Usage, len(counts))
	}
	for name, want := range counts {
		if entries[name] != want {
			t.Fatalf("entry %s = %+v, want %+v", name, entries[name], want)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the snapshot must be gone after a 2xx, stat err = %v", err)
	}
	if left := usageFiles(t, dir); len(left) != 1 || left[0] != usageLastSendFile {
		t.Fatalf("files left = %v, want only %s", left, usageLastSendFile)
	}
}

func TestUsageSendClampsCountsBeforeEncoding(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{
		"search_flights": {Calls: 150000, Empty: 120000, Errors: 90000},
		"search_hotels":  {Calls: 10, Empty: 3, Errors: 9},
	})
	c := newUsageCollector(t)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	entries := usageEntries(t, c.first(t).Usage)
	if got := entries["search_flights"]; got != (usageCount{Calls: 99999, Empty: 99999}) {
		t.Fatalf("clamped flights = %+v, want 99999 calls, 99999 empty, 0 errors", got)
	}
	if got := entries["search_hotels"]; got != (usageCount{Calls: 10, Empty: 3, Errors: 7}) {
		t.Fatalf("clamped hotels = %+v, want 10 calls, 3 empty, 7 errors", got)
	}
}

// wantFullDayChunks is the number of reports a day with every capability at
// the largest counts needs when each whole request must fit in 2048 bytes. It
// is an exact figure, fixed by the fixture, not an upper bound.
const wantFullDayChunks = 4

func TestUsageSendChunksAFullDayWithinTheWholeRequestLimit(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	counts := fullDay(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, counts)
	c := newUsageCollector(t)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	got := c.got()
	if len(got) != wantFullDayChunks {
		t.Fatalf("a full day took %d reports, want exactly %d", len(got), wantFullDayChunks)
	}
	union := map[string]usageCount{}
	for _, rep := range got {
		if rep.size > usageMaxRequest {
			t.Fatalf("a request was %d bytes, over the %d-byte limit", rep.size, usageMaxRequest)
		}
		for name, entry := range usageEntries(t, rep.Usage) {
			if _, dup := union[name]; dup {
				t.Fatalf("capability %s appears in two reports", name)
			}
			union[name] = entry
		}
	}
	if len(union) != len(counts) {
		t.Fatalf("the reports carry %d capabilities, the day had %d", len(union), len(counts))
	}
	for name, want := range counts {
		if union[name] != want {
			t.Fatalf("%s = %+v, want %+v", name, union[name], want)
		}
	}
}

func TestUsageSendNeverSendsOrDeletesToday(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	today := seedSnapshot(t, dir, "2026-12-10", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	c := newUsageCollector(t)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	if n := len(c.got()); n != 0 {
		t.Fatalf("today's snapshot was sent in %d reports", n)
	}
	if _, err := os.Stat(today); err != nil {
		t.Fatalf("today's snapshot must stay: %v", err)
	}
}

func TestUsageSendDiscardsASnapshotCountedUnderAnotherInstallID(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	old := seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", otherInstall, map[string]usageCount{"search_flights": {Calls: 4}})
	mine := seedSnapshot(t, dir, "2026-12-09", "bbbbbbbbbbbbbbbb", testInstallID, map[string]usageCount{"search_flights": {Calls: 2}})
	c := newUsageCollector(t)
	if err := r.Send(context.Background(), c.srv.URL, c.srv.Client()); err != nil {
		t.Fatalf("send: %v", err)
	}
	got := c.got()
	if len(got) != 1 || got[0].InstallID != testInstallID || got[0].UsageNonce != "bbbbbbbbbbbbbbbb" {
		t.Fatalf("reports = %+v, want only the current id's snapshot", got)
	}
	for _, p := range []string{old, mine} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s should be gone (sent or discarded), stat err = %v", filepath.Base(p), err)
		}
	}
}

func TestUsageSendWithNoInstallIDOrWhenDisabledSendsNothing(t *testing.T) {
	for name, mutate := range map[string]func(*usageRecorder){
		"no install id": func(r *usageRecorder) { r.cfg.InstallID = func() string { return "" } },
		"disabled":      func(r *usageRecorder) { r.cfg.Enabled = func() bool { return false } },
	} {
		t.Run(name, func(t *testing.T) {
			r, _, dir := testUsageRecorder(t)
			snap := seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
			claim := filepath.Join(dir, "2026-12-08-bbbbbbbbbbbbbbbb.json.upload-cccccccccccccccc")
			if err := os.WriteFile(claim, []byte(`{}`), 0o600); err != nil {
				t.Fatal(err)
			}
			old := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			if err := os.Chtimes(claim, old, old); err != nil {
				t.Fatal(err)
			}
			mutate(r)
			c := newUsageCollector(t)
			_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
			if n := len(c.got()); n != 0 {
				t.Fatalf("%d reports sent", n)
			}
			for _, p := range []string{snap, claim} {
				if _, err := os.Stat(p); err != nil {
					t.Fatalf("%s must be untouched: %v", filepath.Base(p), err)
				}
			}
		})
	}

	// Control: with an install id and enabled, the same seeds are sent.
	r, _, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 1 {
		t.Fatalf("control sent %d reports, want 1", n)
	}
}
