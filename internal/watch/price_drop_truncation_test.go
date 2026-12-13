package watch

import (
	"testing"

	bolt "go.etcd.io/bbolt"
)

// MIK-11113: truncation follows real evictions, and a second process sees the
// drops another one recorded.

func TestPollPriceDrops_TruncatedOnlyWhenSelectedHistoryWasEvicted(t *testing.T) {
	s, id := newDropStore(t)
	s.retention = retentionConfig{MaxPointsPerWatch: 3, MaxPointsTotal: 100, RouteTTL: defaultRetention().RouteTTL}
	record(t, s, id, 300)
	start, _ := s.PollPriceDrops("", "", PollOptions{})

	record(t, s, id, 290, 280) // two points: nothing evicted yet (cap 3, three retained)
	page, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil || page.Truncated || len(page.Drops) != 2 {
		t.Fatalf("before eviction: page = %+v, err = %v; want 2 drops, not truncated", page, err)
	}

	record(t, s, id, 270, 260, 250) // evicts points newer than the stale cursor
	stale, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !stale.Truncated {
		t.Fatalf("a cursor older than evicted points must report truncated: %+v", stale)
	}
	// 270 is the oldest retained point and its predecessor is gone, but the drop
	// was recorded when it was committed: all three retained drops are delivered.
	fresh, _ := s.PollPriceDrops("", page.Cursor, PollOptions{})
	if fresh.Truncated || len(fresh.Drops) != 3 {
		t.Fatalf("a cursor at the newest seen point lost nothing: %+v", fresh)
	}
	current, _ := s.PollPriceDrops("", "", PollOptions{})
	again, err := s.PollPriceDrops("", current.Cursor, PollOptions{})
	if err != nil || again.Truncated {
		t.Fatalf("a current cursor is not truncated: %+v, err = %v", again, err)
	}
}

func TestPollPriceDrops_TotalCapEvictionCountsForTheEvictedWatch(t *testing.T) {
	s, a := newDropStore(t)
	b, _, err := s.Add(Watch{Type: "flight", Origin: "HEL", Destination: "AMS", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	s.retention = retentionConfig{MaxPointsPerWatch: 50, MaxPointsTotal: 4, RouteTTL: defaultRetention().RouteTTL}
	record(t, s, a, 300)
	start, _ := s.PollPriceDrops(a, "", PollOptions{})
	startB, _ := s.PollPriceDrops(b, "", PollOptions{}) // both cursors predate the eviction
	record(t, s, a, 290)
	record(t, s, b, 500, 490, 480, 470) // the total cap evicts watch a's oldest points

	page, err := s.PollPriceDrops(a, start.Cursor, PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !page.Truncated {
		t.Fatalf("a total-cap eviction of watch a's points must report truncated for a: %+v", page)
	}
	other, err := s.PollPriceDrops(b, startB.Cursor, PollOptions{})
	if err != nil || other.Truncated {
		t.Fatalf("watch b lost nothing it had not seen: %+v, err = %v", other, err)
	}
}

func TestPollPriceDrops_RebuiltHistoryInvalidatesTheSequenceSpace(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 300, 290)
	cursor, _ := s.PollPriceDrops("", "", PollOptions{})
	// What recovery from a corrupt database does: history rebuilt, a new epoch.
	err := s.withBoltMutation(func(tx *bolt.Tx, _ *[]Watch) (bool, error) {
		meta := tx.Bucket(bucketMeta)
		if err := bumpEpochTx(meta); err != nil {
			return false, err
		}
		return true, meta.Put(keyEpochStart, encodeSequence(meta.Sequence()))
	})
	if err != nil {
		t.Fatal(err)
	}
	record(t, s, id, 280) // committed after the rewrite: must not be skipped
	page, err := s.PollPriceDrops("", cursor.Cursor, PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !page.Truncated {
		t.Fatalf("a cursor from before a full rewrite must report truncated: %+v", page)
	}
	if len(page.Drops) != 1 || page.Drops[0].Price != 280 {
		t.Fatalf("drops after the rewrite = %+v, want the one committed after it (290 -> 280)", page.Drops)
	}
	if page.Cursor == "" || page.Cursor == cursor.Cursor {
		t.Fatalf("truncated poll must hand back a fresh cursor: %+v", page)
	}
}

// A currency change purges the watch's history; a client that had not read it
// is told.
func TestPollPriceDrops_PurgedHistoryIsTruncation(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 300)
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	record(t, s, id, 290)
	// The purge a confirmed currency change makes inside its own transaction.
	err := s.withBoltMutation(func(tx *bolt.Tx, _ *[]Watch) (bool, error) {
		return true, purgeWatchHistoryTx(tx, id)
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil || !page.Truncated {
		t.Fatalf("page = %+v, err = %v; want truncated after a purge of unread points", page, err)
	}
}

func TestPollPriceDrops_AnotherProcessSeesTheDrop(t *testing.T) {
	reader, id := newDropStore(t)
	record(t, reader, id, 200)
	cursor, err := reader.PollPriceDrops("", "", PollOptions{})
	if err != nil {
		t.Fatal(err)
	}

	writer := NewStore(reader.Dir()) // the watch checker, in another process
	if err := writer.Load(); err != nil {
		t.Fatal(err)
	}
	record(t, writer, id, 150)

	page, err := reader.PollPriceDrops("", cursor.Cursor, PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Drops) != 1 || page.Drops[0].Price != 150 || page.Drops[0].PreviousPrice != 200 {
		t.Fatalf("drops = %+v, want 200 -> 150 recorded by the other store", page.Drops)
	}
}

func TestPollPriceDrops_PagesAdvertiseAShorterPollWhenMoreRemain(t *testing.T) {
	s, id := newDropStore(t)
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	record(t, s, id, 300, 290, 280, 270)
	page, err := s.PollPriceDrops("", start.Cursor, PollOptions{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !page.More || len(page.Drops) != 2 {
		t.Fatalf("page = %+v, want 2 drops and More", page)
	}
	rest, _ := s.PollPriceDrops("", page.Cursor, PollOptions{Limit: 2})
	if rest.More || len(rest.Drops) != 1 {
		t.Fatalf("rest = %+v, want the last drop and no More", rest)
	}
}
