package telemetry

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	testInstallID = "0123456789abcdef0123456789abcdef"
	otherInstall  = "fedcba9876543210fedcba9876543210"
)

// usageClock is a clock a test moves by hand.
type usageClock struct{ now time.Time }

func (c *usageClock) Now() time.Time { return c.now }

// testUsageRecorder returns a recorder over a fresh directory with a release
// build's switches on, the clock at 2026-12-10 12:00 UTC, and a small approved
// set. The caller may change the returned config's fields before use by
// building its own recorder from the config.
func testUsageRecorder(t *testing.T) (*usageRecorder, *usageClock, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "usage")
	clock := &usageClock{now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)}
	capabilities := map[string]bool{}
	for _, name := range approvedNames(t) {
		capabilities[name] = true
	}
	r := newUsageRecorder(usageConfig{
		Dir:          dir,
		Now:          clock.Now,
		InstallID:    func() string { return testInstallID },
		Enabled:      func() bool { return true },
		Capabilities: capabilities,
		Version:      "1.33.0",
		Runtime:      "linux/amd64/go1.27.4",
	})
	return r, clock, dir
}

// leftovers lists what is in dir apart from the two bookkeeping files a send
// keeps (the last attempt and the lock that guards it).
func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, name := range usageFiles(t, dir) {
		if name != usageLastSendFile && name != usageLockFile {
			out = append(out, name)
		}
	}
	return out
}

// usageFiles lists the files in dir by name, sorted.
func usageFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read %s: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// snapshotFiles lists the names in dir that match the snapshot grammar.
func snapshotFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, name := range usageFiles(t, dir) {
		if usageSnapshotPattern.MatchString(name) {
			out = append(out, name)
		}
	}
	return out
}

// firstSnapshotPath returns the path of the first snapshot in dir, failing the
// test with what the directory does hold when there is none.
func firstSnapshotPath(t *testing.T, dir string) string {
	t.Helper()
	files := snapshotFiles(t, dir)
	if len(files) == 0 {
		t.Fatalf("no snapshot file in %s; it holds %v", dir, usageFiles(t, dir))
	}
	return filepath.Join(dir, files[0])
}

// snapshotWatch is what a watcher saw: each distinct snapshot in order, or the
// first read that was not a complete snapshot.
type snapshotWatch struct {
	seen []usageSnapshot
	err  error
}

// watchSnapshot reads path in a loop until stop closes and sends what it saw on
// the returned channel. It never touches the test, so a failed read cannot
// strand the test goroutine. Where the platform lets a reader fail to open a
// file that is being replaced (Windows), an open error is retried; elsewhere a
// rename is atomic and any open error is itself a failure.
func watchSnapshot(path string, stop <-chan struct{}) <-chan snapshotWatch {
	out, _, _ := watchSnapshotProgress(path, stop)
	return out
}

// watchSnapshotProgress is watchSnapshot plus two channels: first closes once
// the watcher has seen a snapshot (so writers can wait for it before they
// start), progressed once it has seen two distinct snapshots (so a writer can
// hold its final publication until one before it was observed).
func watchSnapshotProgress(path string, stop <-chan struct{}) (<-chan snapshotWatch, <-chan struct{}, <-chan struct{}) {
	out := make(chan snapshotWatch, 1)
	first := make(chan struct{})
	progressed := make(chan struct{})
	go func() {
		var w snapshotWatch
		defer func() { out <- w }()
		for {
			select {
			case <-stop:
				return
			default:
			}
			data, err := os.ReadFile(path)
			if err != nil {
				if runtime.GOOS == "windows" {
					continue
				}
				w.err = err
				return
			}
			var snap usageSnapshot
			if err := json.Unmarshal(data, &snap); err != nil {
				w.err = fmt.Errorf("a read saw a partial or invalid snapshot: %w", err)
				return
			}
			if n := len(w.seen); n == 0 || w.seen[n-1].Seq != snap.Seq {
				w.seen = append(w.seen, snap)
				switch len(w.seen) {
				case 1:
					close(first)
				case 2:
					close(progressed)
				}
			}
		}
	}()
	return out, first, progressed
}

func readSnapshot(t *testing.T, path string) usageSnapshot {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	var snap usageSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		t.Fatalf("snapshot %s is not complete JSON: %v", path, err)
	}
	return snap
}

// seedSnapshot writes a snapshot file as a recording process would have.
func seedSnapshot(t *testing.T, dir, day, nonce, installID string, counts map[string]usageCount) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(usageSnapshot{InstallID: installID, Day: day, Nonce: nonce, Seq: 1, Counts: counts})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	path := filepath.Join(dir, day+"-"+nonce+".json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write snapshot: %v", err)
	}
	return path
}

// totalCalls sums the calls in a snapshot.
func totalCalls(s usageSnapshot) int {
	total := 0
	for _, c := range s.Counts {
		total += c.Calls
	}
	return total
}

// usageEntries parses a report's usage string into its entries by name.
func usageEntries(t *testing.T, usage string) map[string]usageCount {
	t.Helper()
	out := map[string]usageCount{}
	for _, entry := range strings.Split(usage, ",") {
		parts := strings.Split(entry, ":")
		if len(parts) != 4 {
			t.Fatalf("bad usage entry %q", entry)
		}
		var c usageCount
		for i, dst := range []*int{&c.Calls, &c.Empty, &c.Errors} {
			n := 0
			for _, ch := range parts[i+1] {
				n = n*10 + int(ch-'0')
			}
			*dst = n
		}
		if _, dup := out[parts[0]]; dup {
			t.Fatalf("usage repeats %q", parts[0])
		}
		out[parts[0]] = c
	}
	return out
}
