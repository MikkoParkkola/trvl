package watch

import (
	"bufio"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

// MIK-10965 review round: the file lock really gates a second process, a
// lowered cap evicts several records, and a schema-2 store takes a write.

const lockHelperEnv = "TRVL_WATCH_LOCK_HELPER_DIR"

// TestAttemptLockHelper is the child process of the lock test: it holds the
// store's file lock for a moment, announces it, then lets go.
func TestAttemptLockHelper(t *testing.T) {
	dir := os.Getenv(lockHelperEnv)
	if dir == "" {
		t.Skip("child process of TestAttempts_AWriterInAnotherProcessWaitsForTheFileLock")
	}
	s := NewStore(dir)
	lock, err := acquireFileLock(s.lockPath())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = os.Stdout.WriteString("locked\n")
	time.Sleep(1500 * time.Millisecond)
	releaseFileLock(lock)
}

func TestAttempts_AWriterInAnotherProcessWaitsForTheFileLock(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if err := s.RecordAttempt(Attempt{WatchID: "w", At: time.Now(), GotPrice: true}); err != nil { // creates the store
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestAttemptLockHelper$")
	cmd.Env = append(os.Environ(), lockHelperEnv+"="+dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Wait() })
	if line, _ := bufio.NewReader(out).ReadString('\n'); !strings.Contains(line, "locked") {
		t.Fatalf("the child never took the lock: %q", line)
	}
	start := time.Now()
	if err := s.RecordAttempt(Attempt{WatchID: "w", At: time.Now(), GotPrice: true}); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited < 700*time.Millisecond {
		t.Fatalf("the write committed after %v while another process held the lock", waited)
	}
	if got, _ := s.Attempts(); len(got) != 2 {
		t.Fatalf("attempts = %d, want 2", len(got))
	}
}

func TestAttempts_LoweringTheCapEvictsSeveralRecords(t *testing.T) {
	dir := t.TempDir()
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	s := NewStore(dir)
	for i := 0; i < 6; i++ {
		if err := s.RecordAttempt(Attempt{WatchID: "w", At: t0.Add(time.Duration(i) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	old := maxAttemptRecords
	t.Cleanup(func() { maxAttemptRecords = old })
	maxAttemptRecords = 2
	if err := NewStore(dir).RecordAttempt(Attempt{WatchID: "w", At: t0.Add(6 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	got, _ := NewStore(dir).Attempts()
	if len(got) != 2 || !got[0].At.Equal(t0.Add(5*time.Hour)) || !got[1].At.Equal(t0.Add(6*time.Hour)) {
		t.Fatalf("attempts = %+v, want the newest two", got)
	}
}

// The first attempt written to a store still at schema 2 keeps it readable:
// the price-drop poll upgrades it, and a history rewrite keeps the attempts.
func TestAttempts_ASchemaTwoStoreTakesAWriteAndKeepsPollingAndRewrites(t *testing.T) {
	s, ids := attemptStore(t, 2)
	record(t, s, ids[0], 400, 350)
	db, err := s.openBolt(false)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		for _, k := range [][]byte{keyEpoch, keyEpochStart, keyInstance} {
			if err := meta.Delete(k); err != nil {
				return err
			}
		}
		return meta.Put(keySchemaVersion, []byte("2"))
	}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	if err := s.RecordAttempt(Attempt{WatchID: ids[0], At: time.Now(), GotPrice: true}); err != nil {
		t.Fatalf("first attempt on a schema-2 store: %v", err)
	}
	if _, err := s.PollPriceDrops("", "", PollOptions{}); err != nil {
		t.Fatalf("the price-drop poll after the write: %v", err)
	}
	if _, err := s.Remove(ids[1]); err != nil { // a history rewrite
		t.Fatal(err)
	}
	again := NewStore(s.dir)
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	if got, _ := again.Attempts(); len(got) != 1 {
		t.Fatalf("attempts after poll and rewrite = %d, want 1", len(got))
	}
	if got := len(again.History(ids[0])); got != 2 {
		t.Fatalf("history = %d points, want 2", got)
	}
}
