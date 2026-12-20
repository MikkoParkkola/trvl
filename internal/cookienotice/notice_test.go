package cookienotice

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// records collects every log record so a test can count the notices.
type records struct {
	mu  sync.Mutex
	got []string
}

func (r *records) Enabled(context.Context, slog.Level) bool { return true }
func (r *records) WithAttrs([]slog.Attr) slog.Handler       { return r }
func (r *records) WithGroup(string) slog.Handler            { return r }
func (r *records) Handle(_ context.Context, rec slog.Record) error {
	var b strings.Builder
	b.WriteString(rec.Level.String() + " " + rec.Message)
	rec.Attrs(func(a slog.Attr) bool {
		b.WriteString(" " + a.Key + "=" + a.Value.String())
		return true
	})
	r.mu.Lock()
	r.got = append(r.got, b.String())
	r.mu.Unlock()
	return nil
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

// useTemp points the record at a temporary directory, captures the logger and
// forgets what this process has already announced.
func useTemp(t *testing.T) (*records, string) {
	t.Helper()
	rec := &records{}
	dir := t.TempDir()
	oldLog, oldDir := slog.Default(), stateDir
	slog.SetDefault(slog.New(rec))
	stateDir = func() (string, error) { return dir, nil }
	resetProcessMemory()
	t.Cleanup(func() { slog.SetDefault(oldLog); stateDir = oldDir; resetProcessMemory() })
	return rec, dir
}

func TestFirstReadForASiteLogsOneWarning(t *testing.T) {
	rec, dir := useTemp(t)
	Announce("www.booking.com")
	got := rec.notices()
	if len(got) != 1 {
		t.Fatalf("got %d notices, want 1: %q", len(got), got)
	}
	for _, want := range []string{"WARN", "site=booking.com", "TRVL_NO_BROWSER_COOKIES"} {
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
	if _, err := os.Stat(filepath.Join(dir, fileName)); err == nil {
		t.Fatal("the record exists although its directory was read-only")
	}
	resetProcessMemory()
	Announce("booking.com")
	if n := len(rec.notices()); n != 2 {
		t.Fatalf("got %d notices after a new process, want 2 (nothing was recorded)", n)
	}
}

// failingHandler accepts every level and fails every write.
type failingHandler struct{ records }

func (*failingHandler) Handle(context.Context, slog.Record) error { return errors.New("stderr closed") }

// A notice the logger could not write is not recorded, so the next read says
// it again (round-2 seat finding, HIGH).
func TestFailedWriteIsNotRecorded(t *testing.T) {
	rec, dir := useTemp(t)
	slog.SetDefault(slog.New(&failingHandler{}))
	Announce("booking.com")
	if _, err := os.Stat(filepath.Join(dir, fileName)); err == nil {
		t.Fatal("a notice that failed to write was recorded on disk")
	}
	slog.SetDefault(slog.New(rec))
	Announce("booking.com")
	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices after the failed write, want 1", n)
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
