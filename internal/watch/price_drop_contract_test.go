package watch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"
)

// MIK-11113: the poll refuses what it cannot serve honestly.

func TestPollPriceDrops_CursorBeyondTheHighWaterMarkIsRejected(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 200)
	now, _ := s.PollPriceDrops("", "", PollOptions{})
	cur, err := parseDropCursor(now.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	cur.seq += 1000
	if _, err := s.PollPriceDrops("", cur.String(), PollOptions{}); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("a cursor from the future: err = %v, want ErrBadCursor", err)
	}
	cur.seq = ^uint64(0)
	if _, err := s.PollPriceDrops("", cur.String(), PollOptions{}); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("the largest sequence must not wrap the scan: err = %v, want ErrBadCursor", err)
	}
}

// A watch that exists only in the legacy JSON file, before the bbolt database
// is published, is a known watch.
func TestPollPriceDrops_WatchInTheLegacyFileIsKnown(t *testing.T) {
	dir := t.TempDir()
	raw, _ := json.Marshal([]Watch{{ID: "legacy1", Type: "flight", Origin: "HEL", Destination: "BCN", Currency: "EUR"}})
	if err := os.WriteFile(filepath.Join(dir, "watches.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewStore(dir)
	if _, err := s.PollPriceDrops("legacy1", "", PollOptions{}); err != nil {
		t.Fatalf("legacy watch: err = %v, want none", err)
	}
	if _, err := s.PollPriceDrops("other", "", PollOptions{}); !errors.Is(err, ErrUnknownWatch) {
		t.Fatalf("unknown watch: err = %v, want ErrUnknownWatch", err)
	}
}

func setSchema(t *testing.T, s *Store, version string) {
	t.Helper()
	db, err := s.openBolt(false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketMeta).Put(keySchemaVersion, []byte(version))
	}); err != nil {
		t.Fatal(err)
	}
}

func readSchema(t *testing.T, s *Store) string {
	t.Helper()
	db, err := s.openBolt(true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var v string
	_ = db.View(func(tx *bolt.Tx) error {
		v = string(tx.Bucket(bucketMeta).Get(keySchemaVersion))
		return nil
	})
	return v
}

// The eviction watermark and the epoch live in the database, so a build that
// does not maintain them must refuse it: the schema version is bumped, and a
// build that reads a schema it does not know refuses too.
func TestPollPriceDrops_SchemaVersionGuardsTheDatabase(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 200)
	if got := readSchema(t, s); got != "3" {
		t.Fatalf("schema = %q, want 3 once the price-drop metadata exists", got)
	}
	setSchema(t, s, "9")
	if _, err := s.PollPriceDrops("", "", PollOptions{}); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("an unknown schema: err = %v, want a schema refusal", err)
	}
}

// A database written by a build before the bump is upgraded when events are
// first polled, so an older checker cannot keep writing to it unnoticed.
func TestPollPriceDrops_UpgradesAnOlderSchemaInPlace(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 200)
	setSchema(t, s, "2")
	if _, err := s.PollPriceDrops("", "", PollOptions{}); err != nil {
		t.Fatalf("schema 2 must still be readable: %v", err)
	}
	if got := readSchema(t, s); got != "3" {
		t.Fatalf("schema after the first poll = %q, want 3", got)
	}
}
