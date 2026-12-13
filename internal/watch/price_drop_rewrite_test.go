package watch

import (
	"testing"
)

// MIK-11113: adding or removing a watch rewrites the store. The rewrite keeps
// every retained point's sequence number, so a client's cursor and the event
// ids it already saw stay valid.

func TestPollPriceDrops_WatchAddAndRemoveKeepCursorsAndEventIDs(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 400)
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	record(t, s, id, 350, 300) // two unread drops

	before, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil || len(before.Drops) != 2 || before.Truncated {
		t.Fatalf("before the rewrites: %+v, err = %v", before, err)
	}

	extra, _, err := s.Add(Watch{Type: "flight", Origin: "HEL", Destination: "AMS", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	if removed, err := s.Remove(extra); err != nil || !removed {
		t.Fatalf("Remove: %v, %v", removed, err)
	}

	after, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if after.Truncated || len(after.Drops) != 2 {
		t.Fatalf("after add and remove: %+v, want both drops and not truncated", after)
	}
	for i := range after.Drops {
		if after.Drops[i].EventID != before.Drops[i].EventID {
			t.Fatalf("event id changed across the rewrites: %q -> %q", before.Drops[i].EventID, after.Drops[i].EventID)
		}
	}
	// A drop recorded after the rewrites follows on from the same cursor space.
	record(t, s, id, 250)
	next, err := s.PollPriceDrops("", after.Cursor, PollOptions{})
	if err != nil || len(next.Drops) != 1 || next.Truncated {
		t.Fatalf("next = %+v, err = %v; want the one new drop", next, err)
	}
}

// Removing a watch deletes its history on purpose; a client that had not read
// it is still told.
func TestPollPriceDrops_RemovedWatchDoesNotDisturbOtherWatches(t *testing.T) {
	s, a := newDropStore(t)
	b, _, err := s.Add(Watch{Type: "flight", Origin: "HEL", Destination: "AMS", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	record(t, s, a, 300)
	startA, _ := s.PollPriceDrops(a, "", PollOptions{})
	startAll, _ := s.PollPriceDrops("", "", PollOptions{})
	record(t, s, a, 250)
	record(t, s, b, 500, 450)
	if removed, err := s.Remove(b); err != nil || !removed {
		t.Fatalf("Remove: %v, %v", removed, err)
	}
	pa, err := s.PollPriceDrops(a, startA.Cursor, PollOptions{})
	if err != nil || pa.Truncated || len(pa.Drops) != 1 {
		t.Fatalf("watch a lost nothing: %+v, err = %v", pa, err)
	}
	all, err := s.PollPriceDrops("", startAll.Cursor, PollOptions{})
	if err != nil || len(all.Drops) != 1 {
		t.Fatalf("all watches now see only a's drop: %+v, err = %v", all, err)
	}
}
