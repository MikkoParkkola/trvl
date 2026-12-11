package telemetry

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestUsageRecordCountsAndPublishesTheWholeDay(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	r.Record("search_flights", OutcomeOK)
	r.Record("search_flights", OutcomeEmpty)
	r.Record("search_flights", OutcomeError)
	r.Record("get_weather", OutcomeOK)

	files := snapshotFiles(t, dir)
	if len(files) != 1 {
		t.Fatalf("snapshot files = %v, want exactly one", files)
	}
	snap := readSnapshot(t, filepath.Join(dir, files[0]))
	if snap.InstallID != testInstallID || snap.Day != "2026-12-10" || snap.Seq != 4 {
		t.Fatalf("snapshot header = %+v", snap)
	}
	want := map[string]usageCount{
		"search_flights": {Calls: 3, Empty: 1, Errors: 1},
		"get_weather":    {Calls: 1},
	}
	if len(snap.Counts) != len(want) {
		t.Fatalf("counts = %+v, want %+v", snap.Counts, want)
	}
	for name, c := range want {
		if snap.Counts[name] != c {
			t.Fatalf("counts[%s] = %+v, want %+v", name, snap.Counts[name], c)
		}
	}
	if !usageSnapshotPattern.MatchString(files[0]) {
		t.Fatalf("file name %q does not match the snapshot grammar", files[0])
	}
}

func TestUsageRecordFoldsUnknownCapabilitiesIntoOtherOnce(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	r.Record("not_a_capability", OutcomeOK)
	r.Record("another_unknown", OutcomeError)
	r.Record("Helsinki", OutcomeOK) // a name that looks like a place never reaches the file
	path := firstSnapshotPath(t, dir)
	snap := readSnapshot(t, path)
	if len(snap.Counts) != 1 {
		t.Fatalf("counts = %+v, want a single other entry", snap.Counts)
	}
	if got := snap.Counts["other"]; got != (usageCount{Calls: 3, Errors: 1}) {
		t.Fatalf("other = %+v, want 3 calls and 1 error", got)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(raw)), "helsinki") {
		t.Fatalf("the snapshot kept an unapproved name: %s", raw)
	}
}

func TestUsageRecordWritesNothingWhenDisabledOrWithoutAnInstallID(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	// Positive control: the same recorder writes when enabled.
	r.Record("search_flights", OutcomeOK)
	if len(snapshotFiles(t, dir)) != 1 {
		t.Fatal("control: an enabled recorder must write a snapshot")
	}

	off, _, offDir := testUsageRecorder(t)
	off.cfg.Enabled = func() bool { return false }
	off.Record("search_flights", OutcomeOK)
	if got := usageFiles(t, offDir); len(got) != 0 {
		t.Fatalf("a disabled recorder wrote %v", got)
	}

	noID, _, noIDDir := testUsageRecorder(t)
	noID.cfg.InstallID = func() string { return "" }
	noID.Record("search_flights", OutcomeOK)
	if got := usageFiles(t, noIDDir); len(got) != 0 {
		t.Fatalf("a recorder with no install id wrote %v", got)
	}
}

func TestUsageRecordStartsANewFileEachUTCDay(t *testing.T) {
	r, clock, dir := testUsageRecorder(t)
	r.Record("search_flights", OutcomeOK)
	firstPath := firstSnapshotPath(t, dir)
	first := filepath.Base(firstPath)
	before := readSnapshot(t, firstPath)

	clock.now = clock.now.Add(24 * time.Hour)
	r.Record("search_flights", OutcomeOK)
	files := snapshotFiles(t, dir)
	if len(files) != 2 {
		t.Fatalf("snapshot files = %v, want one per day", files)
	}
	if after := readSnapshot(t, filepath.Join(dir, first)); after.Seq != before.Seq || totalCalls(after) != 1 {
		t.Fatalf("the earlier day's file changed: %+v", after)
	}
}

func TestUsageInstallIDChangeStartsABucketAndNeverRewritesTheOldFile(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	id := testInstallID
	r.cfg.InstallID = func() string { return id }
	r.Record("search_flights", OutcomeOK)
	id = otherInstall
	r.Record("search_flights", OutcomeOK)
	r.Record("search_hotels", OutcomeOK)

	files := snapshotFiles(t, dir)
	if len(files) != 2 {
		t.Fatalf("snapshot files = %v, want one per install id", files)
	}
	byID := map[string]usageSnapshot{}
	nonces := map[string]bool{}
	for _, name := range files {
		snap := readSnapshot(t, filepath.Join(dir, name))
		byID[snap.InstallID] = snap
		nonces[snap.Nonce] = true
	}
	if len(nonces) != 2 {
		t.Fatalf("the two buckets share a nonce: %v", nonces)
	}
	if got := byID[testInstallID]; totalCalls(got) != 1 || got.Counts["search_hotels"].Calls != 0 {
		t.Fatalf("the old id's file was rewritten with new-id counts: %+v", got)
	}
	if got := byID[otherInstall]; totalCalls(got) != 2 {
		t.Fatalf("new id's file = %+v, want 2 calls", got)
	}
}

func TestUsageRecordFailedWriteIsRepairedByTheNextCall(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "blocker")
	if err := os.WriteFile(blocker, []byte("a file where the directory belongs"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, _, _ := testUsageRecorder(t)
	r.cfg.Dir = filepath.Join(blocker, "usage")

	r.Record("search_flights", OutcomeOK) // the write fails; it must not panic
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	r.Record("search_flights", OutcomeOK)

	files := snapshotFiles(t, r.cfg.Dir)
	if len(files) != 1 {
		t.Fatalf("snapshot files = %v, want one after the repair", files)
	}
	if got := readSnapshot(t, filepath.Join(r.cfg.Dir, files[0])); totalCalls(got) != 2 {
		t.Fatalf("after the repair the snapshot holds %d calls, want both", totalCalls(got))
	}
}

func TestUsageRecordReplacesTheFileAtomicallyWhileAReaderRuns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("usage is disabled on Windows, and Windows cannot rename over a file that is open")
	}
	r, _, dir := testUsageRecorder(t)
	r.Record("search_flights", OutcomeOK) // the file exists before the reader starts
	path := firstSnapshotPath(t, dir)

	stop := make(chan struct{})
	watched := watchSnapshot(path, stop)
	for i := 0; i < 500; i++ {
		r.Record("search_flights", OutcomeOK)
	}
	close(stop)
	if w := <-watched; w.err != nil {
		t.Fatalf("a reader running during the replacements: %v", w.err)
	}
	if got := totalCalls(readSnapshot(t, path)); got != 501 {
		t.Fatalf("final calls = %d, want 501", got)
	}
}

func TestUsageRecordConcurrentCallsPublishNeverDecreasingSnapshots(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("usage is disabled on Windows, and Windows cannot rename over a file that is open")
	}
	r, _, dir := testUsageRecorder(t)
	r.Record("search_flights", OutcomeOK) // so the file exists
	path := firstSnapshotPath(t, dir)

	stop := make(chan struct{})
	watched, first, progressed := watchSnapshotProgress(path, stop)
	// Release the writers only once the watcher has seen the seeded snapshot,
	// so "a snapshot before the final one" is always observable.
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		close(stop)
		<-watched
		t.Fatal("the watcher did not see the seeded snapshot within 5 s")
	}

	var wg sync.WaitGroup
	for g := 0; g < 50; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				r.Record("search_flights", OutcomeOK)
			}
		}()
	}
	wg.Wait()
	// Hold the final publication until the watcher saw a snapshot before it, so
	// the test always observes an intermediate state.
	select {
	case <-progressed:
	case <-time.After(5 * time.Second):
		close(stop)
		<-watched
		t.Fatal("the watcher saw no second snapshot within 5 s")
	}
	r.Record("search_flights", OutcomeOK)
	close(stop)
	w := <-watched
	if w.err != nil {
		t.Fatalf("the watcher: %v", w.err)
	}
	seen := w.seen
	if len(seen) < 2 || seen[1].Seq >= 1002 {
		t.Fatalf("the watcher saw %d snapshot(s); want one strictly before the final seq 1002", len(seen))
	}

	last := 0
	for _, snap := range seen {
		if total := totalCalls(snap); total < last {
			t.Fatalf("snapshot seq %d holds %d calls after one holding %d", snap.Seq, total, last)
		} else {
			last = total
		}
	}
	final := readSnapshot(t, path)
	if got := totalCalls(final); got != 1002 || final.Seq != 1002 {
		t.Fatalf("final snapshot has %d calls at seq %d, want 1002 of each", got, final.Seq)
	}
}

func TestUsageEnabledFollowsTheHeartbeatSuppressor(t *testing.T) {
	unsetSwitches := func(t *testing.T) {
		t.Helper()
		// Every variable the heartbeat's CI and opt-out checks read, so the test
		// is the same on a developer machine and on a CI runner.
		for _, k := range []string{
			"CI", "CONTINUOUS_INTEGRATION", "GITHUB_ACTIONS", "GITLAB_CI", "CIRCLECI", "TRAVIS",
			"BUILDKITE", "DRONE", "JENKINS_URL", "TEAMCITY_VERSION", "BITBUCKET_BUILD_NUMBER",
			"APPVEYOR", "CODEBUILD_BUILD_ID", "TRVL_DISABLE_UPDATE_CHECK",
			"TRVL_NO_TELEMETRY", "NO_TELEMETRY", "DO_NOT_TRACK",
		} {
			t.Setenv(k, "")
		}
	}
	unsetSwitches(t)
	if !usageEnabled("1.33.0", "linux") {
		t.Fatal("control: a release build with no switch set must be enabled")
	}
	if usageEnabled("1.33.0", "windows") {
		t.Fatal("usage must be off on Windows")
	}
	if usageEnabled("dev", "linux") || usageEnabled("", "linux") {
		t.Fatal("a dev build must not record usage")
	}
	for _, key := range []string{"TRVL_NO_TELEMETRY", "NO_TELEMETRY", "DO_NOT_TRACK"} {
		unsetSwitches(t)
		t.Setenv(key, "1")
		if usageEnabled("1.33.0", "linux") {
			t.Fatalf("%s=1 must stop usage", key)
		}
	}
	unsetSwitches(t)
	t.Setenv("CI", "true")
	if usageEnabled("1.33.0", "linux") {
		t.Fatal("a CI environment must not record usage")
	}
}
