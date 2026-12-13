package watch

import (
	"errors"
	"os"
	"testing"
)

// MIK-11113: a cursor belongs to one database and one filter.

// A cursor was issued, then the database file went away: the client is told it
// may have missed events, with a fresh cursor; it is not an error.
func TestPollPriceDrops_CursorAfterTheDatabaseVanishedIsTruncated(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 200)
	issued, err := s.PollPriceDrops("", "", PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.databasePath()); err != nil {
		t.Fatal(err)
	}
	page, err := s.PollPriceDrops("", issued.Cursor, PollOptions{})
	if err != nil {
		t.Fatalf("err = %v, want a truncated result", err)
	}
	if !page.Truncated || page.Cursor == "" || len(page.Drops) != 0 {
		t.Fatalf("page = %+v, want truncated, a fresh cursor and no events", page)
	}
}

func TestPollPriceDrops_CursorIsBoundToItsFilter(t *testing.T) {
	s, a := newDropStore(t)
	b, _, err := s.Add(Watch{Type: "flight", Origin: "HEL", Destination: "AMS", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	record(t, s, a, 200)
	forA, _ := s.PollPriceDrops(a, "", PollOptions{})
	all, _ := s.PollPriceDrops("", "", PollOptions{})

	if _, err := s.PollPriceDrops(a, forA.Cursor, PollOptions{}); err != nil {
		t.Fatalf("the same filter: %v", err)
	}
	if _, err := s.PollPriceDrops(b, forA.Cursor, PollOptions{}); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("another watch's filter: err = %v, want ErrBadCursor", err)
	}
	if _, err := s.PollPriceDrops(a, all.Cursor, PollOptions{}); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("an all-watches cursor with a filter: err = %v, want ErrBadCursor", err)
	}
	if _, err := s.PollPriceDrops("", forA.Cursor, PollOptions{}); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("a filtered cursor without the filter: err = %v, want ErrBadCursor", err)
	}
}

// A cursor from another database (a store rebuilt or replaced) is stale, not
// an error, whatever its epoch and sequence happen to be.
func TestPollPriceDrops_CursorFromAnotherDatabaseIsTruncated(t *testing.T) {
	first, id := newDropStore(t)
	record(t, first, id, 300, 290)
	issued, err := first.PollPriceDrops("", "", PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	second, id2 := newDropStore(t)
	record(t, second, id2, 300, 290, 280)
	page, err := second.PollPriceDrops("", issued.Cursor, PollOptions{})
	if err != nil {
		t.Fatalf("err = %v, want a truncated result", err)
	}
	if !page.Truncated || len(page.Drops) != 0 || page.Cursor == "" || page.Cursor == issued.Cursor {
		t.Fatalf("page = %+v, want truncated, no events, a fresh cursor of this database", page)
	}
}

func TestPollPriceDrops_InstanceSurvivesRewriteAndReopen(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 200)
	issued, _ := s.PollPriceDrops("", "", PollOptions{})
	reopened := NewStore(s.Dir())
	if err := reopened.Load(); err != nil {
		t.Fatal(err)
	}
	record(t, reopened, id, 150)
	page, err := reopened.PollPriceDrops("", issued.Cursor, PollOptions{})
	if err != nil || page.Truncated || len(page.Drops) != 1 {
		t.Fatalf("the same database, reopened: page = %+v, err = %v; want one drop, not truncated", page, err)
	}
}
