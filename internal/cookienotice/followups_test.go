package cookienotice

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/filelock"
)

// MIK-11522 FU.1: the record's file lock must never hold a browser-cookie read
// up. With the lock held by another handle, Announce still prints its notice,
// falls back to once per process, and returns at once.
func TestAHeldRecordLockDoesNotHoldTheNoticeUp(t *testing.T) {
	rec, dir := useTemp(t)
	unlock, err := filelock.Lock(context.Background(), filepath.Join(dir, fileName+".lock"))
	if err != nil {
		t.Skipf("no inter-process file lock on this platform: %v", err)
	}
	defer unlock()

	start := time.Now()
	Announce("held-lock.test")
	// The lock wait itself is pinned apart from timing: a loaded worker may
	// take long to run the rest of Announce, but the wait is a constant.
	if lockWait > 50*time.Millisecond {
		t.Fatalf("lockWait = %v, want at most 50ms", lockWait)
	}
	// Liveness: far below the old two-second wait, with room for a loaded CI
	// worker.
	if took := time.Since(start); took > time.Second {
		t.Fatalf("Announce took %v with the record lock held elsewhere, want well under 2s", took)
	}
	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices, want 1", n)
	}
	// The fallback is once per process: a second read says nothing more.
	Announce("held-lock.test")
	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices after a second read, want still 1", n)
	}
}

// MIK-11522 FU.2: a record path that is a symlink is not read through and not
// written over. The target lists the site as already announced; the notice
// must still print (the record is treated as unreadable), the target stays as
// it was, and the symlink stays a symlink.
func TestASymlinkAtTheRecordPathIsNeitherReadNorWritten(t *testing.T) {
	rec, dir := useTemp(t)
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	const planted = `["symlink-site.test"]`
	if err := os.WriteFile(target, []byte(planted), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, fileName)
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot create a symlink here: %v", err)
	}

	Announce("symlink-site.test")

	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices, want 1: the symlink's content must not count as the record", n)
	}
	if got, _ := os.ReadFile(target); string(got) != planted {
		t.Fatalf("the symlink's target was written over: %q", got)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symlink was replaced: %v, %v", info, err)
	}
}

// MIK-11522 FU.5: two spellings of one host are one site. A leading dot, a
// trailing dot, and a trailing dot left after the port is removed all reduce
// to the registrable domain; an address and a bare name stay as they are.
func TestSpellingsOfOneHostAreOneSite(t *testing.T) {
	cases := map[string]string{
		"booking.com":        "booking.com",
		".booking.com":       "booking.com",
		"..booking.com":      "booking.com",
		"booking.com.":       "booking.com",
		"booking.com:443":    "booking.com",
		"booking.com.:443":   "booking.com",
		"WWW.Booking.COM.":   "booking.com",
		" www.booking.com ":  "booking.com",
		"www.booking.co.uk":  "booking.co.uk",
		"www.booking.co.uk.": "booking.co.uk",
		"127.0.0.1":          "127.0.0.1",
		"127.0.0.1:8080":     "127.0.0.1",
		"[::1]:8443":         "::1",
		"localhost":          "localhost",
		"":                   "",
		".":                  "",
	}
	for in, want := range cases {
		if got := Site(in); got != want {
			t.Errorf("Site(%q) = %q, want %q", in, got, want)
		}
	}
}
