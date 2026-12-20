package cookienotice

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// records stands in for stderr and keeps every line written to it, so a test
// can count the notices.
type records struct {
	mu  sync.Mutex
	got []string
}

func (r *records) Write(p []byte) (int, error) {
	r.mu.Lock()
	r.got = append(r.got, string(p))
	r.mu.Unlock()
	return len(p), nil
}

func (r *records) notices() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, line := range r.got {
		if strings.Contains(line, "browser's cookie store") {
			out = append(out, line)
		}
	}
	return out
}

// useTemp points the record at a temporary directory, catches the notice's
// output and forgets what this process has already announced.
func useTemp(t *testing.T) (*records, string) {
	t.Helper()
	rec := &records{}
	dir := t.TempDir()
	oldOut, oldDir := output, stateDir
	output = func() io.Writer { return rec }
	stateDir = func() (string, error) { return dir, nil }
	resetProcessMemory()
	t.Cleanup(func() { output = oldOut; stateDir = oldDir; resetProcessMemory() })
	return rec, dir
}

func TestFirstReadForASiteLogsOneWarning(t *testing.T) {
	rec, dir := useTemp(t)
	Announce("www.booking.com")
	got := rec.notices()
	if len(got) != 1 {
		t.Fatalf("got %d notices, want 1: %q", len(got), got)
	}
	for _, want := range []string{"trvl:", "for booking.com", "TRVL_NO_BROWSER_COOKIES"} {
		if !strings.Contains(got[0], want) {
			t.Fatalf("notice %q lacks %q", got[0], want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, fileName)); err != nil {
		t.Fatalf("record not written: %v", err)
	}
}

// Hosts of one registrable domain are one site; a different site is new.
func TestOneNoticePerSite(t *testing.T) {
	rec, _ := useTemp(t)
	Announce("www.booking.com")
	Announce("secure.booking.com:443")
	Announce("booking.com")
	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices for three hosts of one site, want 1", n)
	}
	Announce("www.thetrainline.com")
	if n := len(rec.notices()); n != 2 {
		t.Fatalf("got %d notices after a second site, want 2", n)
	}
}

// A second process on the same machine reads the record and stays quiet.
func TestAnotherProcessRemembersTheSite(t *testing.T) {
	rec, _ := useTemp(t)
	Announce("booking.com")
	resetProcessMemory()
	Announce("booking.com")
	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices across two processes, want 1", n)
	}
}

// A record that exists but cannot be parsed is kept as it is: the notice
// falls back to once per process and the file is not overwritten.
func TestUnreadableRecordIsNotOverwritten(t *testing.T) {
	rec, dir := useTemp(t)
	path := filepath.Join(dir, fileName)
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	Announce("booking.com")
	Announce("booking.com")
	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices, want 1 (once per process)", n)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "not json" {
		t.Fatalf("unreadable record was overwritten: %q", raw)
	}
}

// The lock is taken and the record is readable (absent), but the atomic writer
// cannot create its file: the notice shows once in this process, is not
// recorded, and a later process says it again.
func TestRecordWriteFailureAfterTheLock(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory the test user cannot write")
	}
	rec, dir := useTemp(t)
	lockPath := filepath.Join(dir, fileName+".lock")
	if err := os.WriteFile(lockPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	Announce("booking.com")
	Announce("booking.com")
	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices in one process, want 1", n)
	}
	// The lock was taken and the atomic writer reached: it is what failed.
	if lastWriteErr == nil {
		t.Fatal("the record writer was not reached, or did not fail; the test proves nothing")
	}
	if _, err := os.Stat(filepath.Join(dir, fileName)); err == nil {
		t.Fatal("the record exists although its directory was read-only")
	}
	resetProcessMemory()
	Announce("booking.com")
	if n := len(rec.notices()); n != 2 {
		t.Fatalf("got %d notices after a new process, want 2 (nothing was recorded)", n)
	}
}

// failingWriter is a stderr whose every write fails.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("stderr closed") }

// A notice that could not be written is not recorded, so the next read says
// it again (round-2 seat finding, HIGH). Announce still returns, so the read
// it precedes goes ahead (lead ruling, round 3: reads stay on).
func TestFailedWriteIsNotRecorded(t *testing.T) {
	rec, dir := useTemp(t)
	output = func() io.Writer { return failingWriter{} }
	Announce("booking.com")
	if _, err := os.Stat(filepath.Join(dir, fileName)); err == nil {
		t.Fatal("a notice that failed to write was recorded on disk")
	}
	output = func() io.Writer { return rec }
	Announce("booking.com")
	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices after the failed write, want 1", n)
	}
}

// A quiet log level cannot hide the notice: it goes to stderr itself, not
// through the logger (lead ruling, round 3).
func TestRaisedLogLevelStillPrintsTheNotice(t *testing.T) {
	_, _ = useTemp(t)
	file := filepath.Join(t.TempDir(), "stderr")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	oldStderr, oldLog := os.Stderr, slog.Default()
	os.Stderr = f
	output = func() io.Writer { return os.Stderr }
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError})))
	t.Cleanup(func() { os.Stderr = oldStderr; slog.SetDefault(oldLog); _ = f.Close() })
	Announce("booking.com")
	got, _ := os.ReadFile(file)
	if !strings.Contains(string(got), "browser's cookie store for booking.com") {
		t.Fatalf("stderr = %q, want the notice although the log level is Error", got)
	}
}

func TestEmptyHostLogsNothing(t *testing.T) {
	rec, _ := useTemp(t)
	Announce("")
	if n := len(rec.notices()); n != 0 {
		t.Fatalf("empty host logged %d notices", n)
	}
}

// Under go test the default record location is empty, so no test in any
// package writes the real ~/.trvl.
func TestDefaultRecordIsOffUnderGoTest(t *testing.T) {
	if dir, _ := stateDir(); dir != "" {
		t.Fatalf("default state dir under go test = %q, want empty", dir)
	}
}
