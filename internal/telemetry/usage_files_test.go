package telemetry

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// writeRawSnapshot writes snapshot JSON under a given file name, whatever the
// JSON says about itself.
func writeRawSnapshot(t *testing.T, dir, fileName string, snap usageSnapshot) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fileName)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUsageSendDiscardsAFileWhoseContentsDisagreeWithItsNameOrTheList(t *testing.T) {
	good := map[string]usageCount{"search_flights": {Calls: 1}}
	cases := []struct {
		name string
		snap usageSnapshot
	}{
		{"a nonce that is not the file name's", usageSnapshot{InstallID: testInstallID, Day: "2026-12-09", Nonce: "bbbbbbbbbbbbbbbb", Counts: good}},
		{"a day that is not the file name's", usageSnapshot{InstallID: testInstallID, Day: "2026-12-08", Nonce: "aaaaaaaaaaaaaaaa", Counts: good}},
		{"a name that looks like a place", usageSnapshot{InstallID: testInstallID, Day: "2026-12-09", Nonce: "aaaaaaaaaaaaaaaa", Counts: map[string]usageCount{"Helsinki": {Calls: 1}}}},
		{"a well-formed name outside the list", usageSnapshot{InstallID: testInstallID, Day: "2026-12-09", Nonce: "aaaaaaaaaaaaaaaa", Counts: map[string]usageCount{"helsinki_hotels": {Calls: 1}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _, dir := testUsageRecorder(t)
			path := writeRawSnapshot(t, dir, "2026-12-09-aaaaaaaaaaaaaaaa.json", tc.snap)
			c := newUsageCollector(t)
			_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
			if n := len(c.got()); n != 0 {
				t.Fatalf("an invalid file was sent in %d requests", n)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("the invalid file must be discarded, stat err = %v", err)
			}
		})
	}
}

func TestUsageSendIgnoresASymlinkAndDiscardsAnOversizedFile(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	elsewhere := filepath.Join(t.TempDir(), "other.json")
	data, _ := json.Marshal(usageSnapshot{InstallID: testInstallID, Day: "2026-12-08", Nonce: "bbbbbbbbbbbbbbbb", Counts: map[string]usageCount{"search_flights": {Calls: 1}}})
	if err := os.WriteFile(elsewhere, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "2026-12-08-bbbbbbbbbbbbbbbb.json")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	big := filepath.Join(dir, "2026-12-07-cccccccccccccccc.json")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", 1<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())

	if n := len(c.got()); n != 0 {
		t.Fatalf("%d requests: neither a link nor an oversized file may be sent", n)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symbolic link must be left alone: %v", err)
	}
	if _, err := os.Stat(elsewhere); err != nil {
		t.Fatalf("the link's target must be left alone: %v", err)
	}
	if _, err := os.Stat(big); !os.IsNotExist(err) {
		t.Fatalf("an oversized file cannot be ours and is discarded, stat err = %v", err)
	}
}

func TestUsageSendNeverEncodesAReportOverTheLimit(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	r.cfg.Version = strings.Repeat("v", 2100) // every report would be over 2048 bytes
	path := seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	c := newUsageCollector(t)
	_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
	if n := len(c.got()); n != 0 {
		t.Fatalf("%d requests were sent although none could fit the limit", n)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a day that can never be sent is discarded, stat err = %v", err)
	}
}

func TestUsageConcurrentSendersShareOneAttemptAndOneBudget(t *testing.T) {
	_, _, dir := testUsageRecorder(t)
	for day := 1; day <= 9; day++ { // 9 full days = 18 requests, far over one budget
		nonce := strings.Repeat(strconv.Itoa(day), 16) // 1111... to 9999..., all hex
		seedSnapshot(t, dir, "2026-12-0"+strconv.Itoa(day), nonce, testInstallID, fullDay(t))
	}
	c := newUsageCollector(t)

	var senders []*usageRecorder
	for i := 0; i < 2; i++ {
		r, _, _ := testUsageRecorder(t)
		r.cfg.Dir = dir
		senders = append(senders, r)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(r *usageRecorder) {
			defer wg.Done()
			_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
		}(senders[i%2])
	}
	wg.Wait()
	if n := len(c.got()); n != usageMaxPosts {
		t.Fatalf("eight concurrent sends made %d requests in all, want one budget of %d", n, usageMaxPosts)
	}
}

func TestUsageRecordPrunesDaysThatAreOver(t *testing.T) {
	r, clock, _ := testUsageRecorder(t)
	r.Record("search_flights", OutcomeOK)
	clock.now = clock.now.AddDate(0, 0, 3)
	r.Record("search_flights", OutcomeOK)

	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.buckets) != 1 {
		t.Fatalf("the recorder holds %d day buckets, want only today's", len(r.buckets))
	}
}
