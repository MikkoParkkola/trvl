package watch

import (
	"errors"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

// MIK-11113: a rewrite keeps each point under the key it was stored with. The
// key is the observation's identity, not its bytes.

func storedSeqs(t *testing.T, s *Store, watchID string) []uint64 {
	t.Helper()
	db, err := s.openBolt(true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var out []uint64
	_ = db.View(func(tx *bolt.Tx) error {
		if child := tx.Bucket(bucketWatchHistory).Bucket([]byte(watchID)); child != nil {
			_ = child.ForEach(func(k, _ []byte) error {
				out = append(out, decodeSequence(k))
				return nil
			})
		}
		return nil
	})
	return out
}

func evictionMark(t *testing.T, s *Store, watchID string) uint64 {
	t.Helper()
	db, err := s.openBolt(true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var mark uint64
	_ = db.View(func(tx *bolt.Tx) error {
		mark = evictedSeq(tx.Bucket(bucketMeta), []byte(watchID))
		return nil
	})
	return mark
}

// Two observations with identical bytes: when the older one is the one that
// goes, the newer one's key must be the one that stays.
func TestSyncHistory_IdenticalPointsKeepTheRightKey(t *testing.T) {
	s, id := newDropStore(t)
	recordAt(t, s, id, time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC), 300, 300)
	before := storedSeqs(t, s, id)
	if len(before) != 2 {
		t.Fatalf("stored = %v, want two points", before)
	}
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	s.history = s.history[1:] // the older observation is dropped in memory
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	after := storedSeqs(t, s, id)
	if len(after) != 1 || after[0] != before[1] {
		t.Fatalf("stored after = %v, want only the newer key %d", after, before[1])
	}
}

// A stored point whose bytes differ from what Go would write today (another
// writer, an older build) is still the same observation: its key must survive.
func TestSyncHistory_PointWithDifferentBytesKeepsItsKey(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 300)
	before := storedSeqs(t, s, id)
	db, err := s.openBolt(false)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(func(tx *bolt.Tx) error {
		child := tx.Bucket(bucketWatchHistory).Bucket([]byte(id))
		// The same observation, fields in another order.
		raw := `{"timestamp":"2026-12-13T09:00:00Z","currency":"EUR","price":300,"watch_id":"` + id + `"}`
		return child.Put(encodeSequence(before[0]), []byte(raw))
	})
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Add(Watch{Type: "flight", Origin: "HEL", Destination: "AMS", BelowPrice: 100, Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	after := storedSeqs(t, s, id)
	if len(after) != 1 || after[0] != before[0] {
		t.Fatalf("stored after = %v, want the original key %v", after, before)
	}
}

// An eviction that happened before a rewrite is still remembered after it.
func TestSyncHistory_EvictionWatermarkSurvivesARewrite(t *testing.T) {
	s, a := newDropStore(t)
	s.retention = retentionConfig{MaxPointsPerWatch: 2, MaxPointsTotal: 100, RouteTTL: defaultRetention().RouteTTL}
	record(t, s, a, 400)
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	record(t, s, a, 390, 380, 370) // the cap of 2 evicts points the cursor never read
	if _, _, err := s.Add(Watch{Type: "flight", Origin: "HEL", Destination: "AMS", BelowPrice: 100, Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	page, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil || !page.Truncated || len(page.Drops) != 2 {
		t.Fatalf("page = %+v, err = %v; want the two retained drops and truncated", page, err)
	}
}

// A transaction that fails after deleting points and writing the watermark
// rolls both back.
func TestSyncHistory_AbortRollsPointsAndWatermarkBackTogether(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 300, 290, 280)
	before := storedSeqs(t, s, id)
	injected := errors.New("injected abort")
	err := s.withBoltMutation(func(tx *bolt.Tx, _ *[]Watch) (bool, error) {
		parent, all := tx.Bucket(bucketWatchHistory), tx.Bucket(bucketWatchAll)
		if err := deleteKeyFromSeries(parent, all, []byte(id), encodeSequence(before[0]), true); err != nil {
			return false, err
		}
		return true, injected
	})
	if !errors.Is(err, injected) {
		t.Fatalf("err = %v, want the injected abort", err)
	}
	if got := storedSeqs(t, s, id); len(got) != len(before) || got[0] != before[0] {
		t.Fatalf("stored after the abort = %v, want %v", got, before)
	}
	if mark := evictionMark(t, s, id); mark != 0 {
		t.Fatalf("eviction watermark = %d after an aborted delete, want 0", mark)
	}
}

// Two saves in a row, with no reload between them: the first stores the new
// points, the second must see them as stored, not as new.
func TestSyncHistory_ConsecutiveSavesDoNotRenumber(t *testing.T) {
	s, id := newDropStore(t)
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	at := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	s.history = append(s.history,
		PricePoint{WatchID: id, Price: 300, Currency: "EUR", Timestamp: at},
		PricePoint{WatchID: id, Price: 250, Currency: "EUR", Timestamp: at.Add(time.Minute)},
	)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	afterFirst := storedSeqs(t, s, id)
	first, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil || len(first.Drops) != 1 {
		t.Fatalf("first = %+v, err = %v; want the one drop", first, err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	afterSecond := storedSeqs(t, s, id)
	if len(afterSecond) != len(afterFirst) || afterSecond[0] != afterFirst[0] || afterSecond[1] != afterFirst[1] {
		t.Fatalf("keys changed across a second save: %v -> %v", afterFirst, afterSecond)
	}
	second, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil || second.Truncated || len(second.Drops) != 1 || second.Drops[0].EventID != first.Drops[0].EventID {
		t.Fatalf("second = %+v, err = %v; want the same drop and id, not truncated", second, err)
	}
}

// Another process rewrites the store; this one keeps its cursor and the ids it
// has already seen.
func TestSyncHistory_AnotherProcessRewriteKeepsMyCursor(t *testing.T) {
	mine, id := newDropStore(t)
	record(t, mine, id, 400)
	start, _ := mine.PollPriceDrops("", "", PollOptions{})
	record(t, mine, id, 350)
	seen, err := mine.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil || len(seen.Drops) != 1 {
		t.Fatalf("seen = %+v, err = %v", seen, err)
	}

	theirs := NewStore(mine.Dir())
	if err := theirs.Load(); err != nil {
		t.Fatal(err)
	}
	extra, _, err := theirs.Add(Watch{Type: "flight", Origin: "HEL", Destination: "AMS", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := theirs.Remove(extra); err != nil {
		t.Fatal(err)
	}

	again, err := mine.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil || again.Truncated || len(again.Drops) != 1 || again.Drops[0].EventID != seen.Drops[0].EventID {
		t.Fatalf("again = %+v, err = %v; want the same single drop, same id, not truncated", again, err)
	}
}
