package watch

import (
	"encoding/json"
	"errors"
	"testing"

	bolt "go.etcd.io/bbolt"
)

// MIK-11359 round 1: owner identity is exact, polling ignores it, ids never
// collide across owners, one owner cannot evict another's history, and cursors
// issued before owners existed still work for the local subject.

func TestOwner_IdentityIsExactNotTrimmed(t *testing.T) {
	s := NewStore(t.TempDir())
	a := addOwned(t, s, "oauth:carol", "BCN")
	b := addOwned(t, s, "oauth:carol ", "BCN") // a different subject that only differs by a space
	if a == b {
		t.Fatalf("subjects %q and %q share watch %s", "oauth:carol", "oauth:carol ", a)
	}
	if got := s.ListFor("oauth:carol"); len(got) != 1 || got[0].ID != a {
		t.Fatalf("ListFor(carol) = %+v, want only %s", got, a)
	}
	if _, ok := s.GetFor("oauth:carol", b); ok {
		t.Fatal("carol reads the watch of the subject with a trailing space")
	}
}

func TestOwner_PollingKeyIgnoresTheOwner(t *testing.T) {
	w1 := Watch{Owner: ownerA, Type: "flight", Origin: "HEL", Destination: "BCN", Currency: "EUR"}
	w2 := w1
	w2.Owner = ownerB
	if w1.pollKey() != w2.pollKey() {
		t.Fatal("two owners watching one route must share one provider call")
	}
	if w1.dedupeKey() == w2.dedupeKey() {
		t.Fatal("two owners watching one route must stay two watches")
	}
}

func TestOwner_WatchIDCollisionIsRetried(t *testing.T) {
	ids := []string{"deadbeef", "deadbeef", "cafef00d"}
	old := newWatchID
	t.Cleanup(func() { newWatchID = old })
	newWatchID = func() string {
		id := ids[0]
		if len(ids) > 1 {
			ids = ids[1:]
		}
		return id
	}
	s := NewStore(t.TempDir())
	a := addOwned(t, s, ownerA, "BCN")
	b := addOwned(t, s, ownerB, "AMS")
	if a == b {
		t.Fatalf("two watches got the same id %s", a)
	}
}

func TestOwner_HistoryCapEvictsTheInsertingOwnersPoints(t *testing.T) {
	s := NewStore(t.TempDir())
	a := addOwned(t, s, ownerA, "BCN")
	b := addOwned(t, s, ownerB, "AMS")
	s.retention = retentionConfig{MaxPointsPerWatch: 50, MaxPointsTotal: 4, RouteTTL: defaultRetention().RouteTTL}
	record(t, s, a, 300, 290) // the oldest points in the store
	record(t, s, b, 500, 490, 480, 470, 460, 450)
	if got := len(s.History(a)); got != 2 {
		t.Fatalf("alice has %d points, want 2: bob's inserts must not push hers out", got)
	}
	if got := len(s.History(b)); got != 2 {
		t.Fatalf("bob has %d points, want 2 (the cap is 4 in all)", got)
	}
}

// A cursor from before owners existed carried the unscoped fingerprint. The
// local subject keeps using it and gets a current one back.
func TestOwner_LegacyCursorWorksForTheLocalSubject(t *testing.T) {
	s, id := newDropStore(t)
	local := PollOptions{Owner: "", OwnerScoped: true}
	start, err := s.PollPriceDrops("", "", local)
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseDropCursor(start.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	c.filter = legacyFilterTag("")
	legacy := c.String()
	record(t, s, id, 300, 250)

	page, err := s.PollPriceDrops("", legacy, local)
	if err != nil {
		t.Fatalf("a pre-upgrade cursor must still work for the local subject: %v", err)
	}
	if len(page.Drops) != 1 {
		t.Fatalf("drops = %+v, want the one drop since the cursor", page.Drops)
	}
	next, err := parseDropCursor(page.Cursor)
	if err != nil || next.filter != filterTag("", local) {
		t.Fatalf("the returned cursor is not in the current format: %+v, err = %v", next, err)
	}
	// Another subject never gets to use it.
	if _, err := s.PollPriceDrops("", legacy, PollOptions{Owner: ownerA, OwnerScoped: true}); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("an OAuth subject with the legacy cursor: err = %v, want ErrBadCursor", err)
	}
}

// A database written by the build before owners: schema 2 or 3, watch records
// without an owner key. They stay with the local subject, history intact.
func TestOwner_PreOwnerBoltStoreBelongsToTheLocalSubject(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	id, _, err := s.Add(Watch{Type: "flight", Origin: "HEL", Destination: "BCN", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	record(t, s, id, 400, 350)
	db, err := s.openBolt(false)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(func(tx *bolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		var raw []map[string]any
		if err := json.Unmarshal(meta.Get(keyWatches), &raw); err != nil {
			return err
		}
		for _, w := range raw {
			delete(w, "owner") // what the old build wrote
		}
		out, _ := json.Marshal(raw)
		if err := meta.Put(keyWatches, out); err != nil {
			return err
		}
		return meta.Put(keySchemaVersion, []byte("2"))
	})
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}

	again := NewStore(dir)
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	if got := again.ListFor(""); len(got) != 1 || got[0].ID != id {
		t.Fatalf("ListFor(local) = %+v, want the pre-owner watch", got)
	}
	if h := again.History(id); len(h) != 2 {
		t.Fatalf("history = %d points, want 2", len(h))
	}
	if other := again.ListFor(ownerA); len(other) != 0 {
		t.Fatalf("an OAuth subject sees the operator's watch: %+v", other)
	}
}
