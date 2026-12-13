package watch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// MIK-11359: a watch belongs to the subject that created it. The empty owner is
// the local subject: the operator, stdio, the CLI and every watch stored before
// owners existed.

const (
	ownerA = "oauth:alice"
	ownerB = "oauth:bob"
)

func addOwned(t *testing.T, s *Store, owner, dest string) string {
	t.Helper()
	id, _, err := s.Add(Watch{Owner: owner, Type: "flight", Origin: "HEL", Destination: dest, BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatalf("Add(%s, %s): %v", owner, dest, err)
	}
	return id
}

func TestOwner_TheSameRouteForTwoSubjectsIsTwoWatches(t *testing.T) {
	s := NewStore(t.TempDir())
	a1 := addOwned(t, s, ownerA, "BCN")
	b1 := addOwned(t, s, ownerB, "BCN")
	a2 := addOwned(t, s, ownerA, "BCN") // the same subject re-watching: the same watch
	if a1 == b1 {
		t.Fatal("two subjects watching the same route share one watch")
	}
	if a1 != a2 {
		t.Fatalf("the same subject re-watching forked a second watch: %s, %s", a1, a2)
	}
	if got := len(s.List()); got != 2 {
		t.Fatalf("List() = %d watches, want 2", got)
	}
}

func TestOwner_ListGetAndRemoveAreScopedToTheOwner(t *testing.T) {
	s := NewStore(t.TempDir())
	a := addOwned(t, s, ownerA, "BCN")
	b := addOwned(t, s, ownerB, "AMS")
	local := addOwned(t, s, "", "FRA")

	if got := s.ListFor(ownerA); len(got) != 1 || got[0].ID != a {
		t.Fatalf("ListFor(alice) = %+v, want only her watch", got)
	}
	if got := s.ListFor(""); len(got) != 1 || got[0].ID != local {
		t.Fatalf("ListFor(local) = %+v, want only the local watch", got)
	}
	if _, ok := s.GetFor(ownerB, a); ok {
		t.Fatal("bob read alice's watch")
	}
	if w, ok := s.GetFor(ownerA, a); !ok || w.ID != a {
		t.Fatalf("alice cannot read her own watch: %+v, %v", w, ok)
	}
	if removed, err := s.RemoveFor(ownerB, a); err != nil || removed {
		t.Fatalf("bob removing alice's watch: removed = %v, err = %v; want not found", removed, err)
	}
	if _, ok := s.GetFor(ownerA, a); !ok {
		t.Fatal("alice's watch is gone after bob's remove")
	}
	if removed, err := s.RemoveFor(ownerA, a); err != nil || !removed {
		t.Fatalf("alice removing her watch: removed = %v, err = %v", removed, err)
	}
	if _, ok := s.GetFor(ownerB, b); !ok {
		t.Fatal("bob's watch vanished")
	}
	// The checker and the CLI still see everything that is left.
	if got := len(s.List()); got != 2 {
		t.Fatalf("List() = %d, want 2", got)
	}
}

func TestOwner_PriceDropPollsSeeOnlyTheOwnersWatches(t *testing.T) {
	s := NewStore(t.TempDir())
	a := addOwned(t, s, ownerA, "BCN")
	b := addOwned(t, s, ownerB, "AMS")
	asA := PollOptions{Owner: ownerA, OwnerScoped: true}
	asB := PollOptions{Owner: ownerB, OwnerScoped: true}

	startA, _ := s.PollPriceDrops("", "", asA)
	record(t, s, a, 300, 250)
	record(t, s, b, 500, 450)

	pageA, err := s.PollPriceDrops("", startA.Cursor, asA)
	if err != nil || len(pageA.Drops) != 1 || pageA.Drops[0].WatchID != a {
		t.Fatalf("alice's poll = %+v, err = %v; want only her drop", pageA, err)
	}
	if _, err := s.PollPriceDrops(b, "", asA); !errors.Is(err, ErrUnknownWatch) {
		t.Fatalf("alice polling bob's watch id: err = %v, want ErrUnknownWatch", err)
	}
	// A cursor belongs to the subject it was issued to.
	if _, err := s.PollPriceDrops("", startA.Cursor, asB); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("bob using alice's cursor: err = %v, want ErrBadCursor", err)
	}
	// An unscoped poll (the checker's side, internal callers) sees every watch.
	all, _ := s.PollPriceDrops("", "", PollOptions{})
	record(t, s, a, 200)
	record(t, s, b, 400)
	next, _ := s.PollPriceDrops("", all.Cursor, PollOptions{})
	if len(next.Drops) != 2 {
		t.Fatalf("unscoped poll = %+v, want both drops", next)
	}
}

// A store written before owners existed: its watches have no owner field. They
// are the local subject's, with all their history.
func TestOwner_PreMigrationStoreBelongsToTheLocalSubject(t *testing.T) {
	dir := t.TempDir()
	w := Watch{ID: "old1", Type: "flight", Origin: "HEL", Destination: "BCN", BelowPrice: 100, Currency: "EUR", CreatedAt: time.Now(), RenewedAt: time.Now()}
	raw, _ := json.Marshal([]Watch{w}) // Owner is omitempty: no such key in the file
	if err := os.WriteFile(filepath.Join(dir, "watches.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	hist, _ := json.Marshal([]PricePoint{
		{WatchID: "old1", Price: 300, Currency: "EUR", Timestamp: time.Now().Add(-2 * time.Hour)},
		{WatchID: "old1", Price: 280, Currency: "EUR", Timestamp: time.Now().Add(-time.Hour)},
	})
	if err := os.WriteFile(filepath.Join(dir, "price-history.json"), hist, 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewStore(dir)
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	got := s.ListFor("")
	if len(got) != 1 || got[0].ID != "old1" {
		t.Fatalf("ListFor(local) = %+v, want the pre-migration watch", got)
	}
	if h := s.History("old1"); len(h) != 2 {
		t.Fatalf("history = %d points, want 2 (no data loss)", len(h))
	}
	if other := s.ListFor(ownerA); len(other) != 0 {
		t.Fatalf("an OAuth subject sees the operator's pre-migration watch: %+v", other)
	}
}
