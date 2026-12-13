package watch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

// MIK-11113 round 2.

// A drop is recorded when its observation is committed. Evicting the point
// before it later must not erase a drop the client has not read.
func TestPollPriceDrops_EvictedPredecessorKeepsTheRecordedDrop(t *testing.T) {
	s, id := newDropStore(t)
	s.retention = retentionConfig{MaxPointsPerWatch: 1, MaxPointsTotal: 100, RouteTTL: defaultRetention().RouteTTL}
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	record(t, s, id, 300, 250) // 250 is a drop; the cap of 1 then evicts 300
	page, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Drops) != 1 || page.Drops[0].PreviousPrice != 300 || page.Drops[0].Price != 250 {
		t.Fatalf("drops = %+v, want the recorded 300 -> 250", page.Drops)
	}
	if !page.Truncated {
		t.Fatalf("the evicted point was never read: %+v", page)
	}
}

// A cursor issued before the database was first published must not skip drops
// committed between that publish and the next poll.
func TestPollPriceDrops_FirstCursorSurvivesTheFirstPublish(t *testing.T) {
	dir := t.TempDir()
	raw, _ := json.Marshal([]Watch{{ID: "legacy1", Type: "flight", Origin: "HEL", Destination: "BCN", BelowPrice: 100, Currency: "EUR"}})
	if err := os.WriteFile(filepath.Join(dir, "watches.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	reader := NewStore(dir)
	first, err := reader.PollPriceDrops("", "", PollOptions{}) // publishes the database
	if err != nil {
		t.Fatal(err)
	}
	writer := NewStore(dir) // the watch checker, in another process
	record(t, writer, "legacy1", 300, 250)
	page, err := reader.PollPriceDrops("", first.Cursor, PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// 300 -> 250 is committed after the first cursor was issued.
	if len(page.Drops) != 1 || page.Truncated {
		t.Fatalf("page = %+v, want the one drop and not truncated", page)
	}
}

func TestPollPriceDrops_EventIDsNameTheirDatabase(t *testing.T) {
	a, ida := newDropStore(t)
	b, idb := newDropStore(t)
	startA, _ := a.PollPriceDrops("", "", PollOptions{})
	startB, _ := b.PollPriceDrops("", "", PollOptions{})
	record(t, a, ida, 300, 250)
	record(t, b, idb, 300, 250)
	pa, _ := a.PollPriceDrops("", startA.Cursor, PollOptions{})
	pb, _ := b.PollPriceDrops("", startB.Cursor, PollOptions{})
	if len(pa.Drops) != 1 || len(pb.Drops) != 1 {
		t.Fatalf("pages = %+v / %+v", pa, pb)
	}
	if pa.Drops[0].EventID == pb.Drops[0].EventID {
		t.Fatalf("two databases produced the same event id %q", pa.Drops[0].EventID)
	}
	cur, _ := parseDropCursor(startA.Cursor)
	if !strings.Contains(pa.Drops[0].EventID, cur.instance) {
		t.Fatalf("event id %q lacks the database id %q", pa.Drops[0].EventID, cur.instance)
	}
}

func TestPollPriceDrops_MaxAgeZeroIsAnAgeNotUnbounded(t *testing.T) {
	s, id := newDropStore(t)
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	recordAt(t, s, id, time.Now().Add(-time.Hour), 300, 250)
	all, _ := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if len(all.Drops) != 1 {
		t.Fatalf("without an age limit: %+v", all)
	}
	capped, err := s.PollPriceDrops("", start.Cursor, PollOptions{MaxAge: 0, HasMaxAge: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(capped.Drops) != 0 || !capped.Truncated {
		t.Fatalf("maxAge 0 skips an hour-old drop and says so: %+v", capped)
	}
	window, _ := s.PollPriceDrops("", start.Cursor, PollOptions{MaxAge: 2 * time.Hour, HasMaxAge: true})
	if len(window.Drops) != 1 || window.Truncated {
		t.Fatalf("a window that covers it: %+v", window)
	}
}

// A database written by the schema-2 build has no epoch, no database id and no
// eviction watermarks. The first poll upgrades it and issues a usable cursor.
func TestPollPriceDrops_FirstPollOnASchema2Database(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 400, 350) // history from before this build
	db, err := s.openBolt(false)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(func(tx *bolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		for _, k := range [][]byte{keyEpoch, keyEpochStart, keyInstance} {
			if err := meta.Delete(k); err != nil {
				return err
			}
		}
		return meta.Put(keySchemaVersion, []byte("2"))
	})
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}

	first, err := s.PollPriceDrops("", "", PollOptions{})
	if err != nil {
		t.Fatalf("first poll on schema 2: %v", err)
	}
	if got := readSchema(t, s); got != "3" {
		t.Fatalf("schema after the first poll = %q, want 3", got)
	}
	record(t, s, id, 300)
	page, err := s.PollPriceDrops("", first.Cursor, PollOptions{})
	if err != nil || len(page.Drops) != 1 || page.Truncated {
		t.Fatalf("page = %+v, err = %v; want the new drop, not truncated", page, err)
	}
}
