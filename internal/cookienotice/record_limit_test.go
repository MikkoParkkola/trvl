package cookienotice

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// MIK-11522 FU.9: the record is read up to a small limit. A record larger
// than that is an unreadable record: the notice still prints (the per-process
// fallback), and the file is left as it was.
func TestARecordOverTheLimitIsUnreadableAndLeftAlone(t *testing.T) {
	rec, dir := useTemp(t)
	path := filepath.Join(dir, fileName)
	// A valid list that names the site, padded with spaces past the limit: if
	// it were read whole, the site would count as announced.
	big := append([]byte(`["big-record.test"]`), bytes.Repeat([]byte(" "), maxRecordBytes)...)
	if err := os.WriteFile(path, big, 0o600); err != nil {
		t.Fatal(err)
	}

	Announce("big-record.test")

	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices, want 1: an over-limit record must not count as the record", n)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, big) {
		t.Fatal("the over-limit record was written over")
	}
}

// A record just inside the limit is still read.
func TestARecordWithinTheLimitIsStillRead(t *testing.T) {
	rec, dir := useTemp(t)
	path := filepath.Join(dir, fileName)
	body := append([]byte(`["small-record.test"]`), bytes.Repeat([]byte(" "), maxRecordBytes-64)...)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}

	Announce("small-record.test")

	if n := len(rec.notices()); n != 0 {
		t.Fatalf("got %d notices, want 0: the recorded site is already announced", n)
	}
}
