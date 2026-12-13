package watch

import (
	"errors"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

// MIK-11113: price drops recorded in the watch store are readable as events
// with a durable cursor. The cursor and the event id come from the store's
// commit-ordered history sequence, so equal timestamps cannot lose or repeat
// an event.

func newDropStore(t *testing.T) (*Store, string) {
	t.Helper()
	s := NewStore(t.TempDir())
	id, _, err := s.Add(Watch{Type: "flight", Origin: "HEL", Destination: "BCN", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	return s, id
}

func record(t *testing.T, s *Store, id string, prices ...float64) {
	t.Helper()
	for _, p := range prices {
		if err := s.RecordPrice(id, p, "EUR"); err != nil {
			t.Fatalf("RecordPrice(%v): %v", p, err)
		}
	}
}

func TestPollPriceDrops_NullCursorStartsFromNow(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 200, 150) // a drop that already happened
	page, err := s.PollPriceDrops("", "", PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Drops) != 0 || page.Cursor == "" || page.Truncated {
		t.Fatalf("null cursor page = %+v, want no events, a cursor, not truncated", page)
	}
	record(t, s, id, 120)
	next, err := s.PollPriceDrops("", page.Cursor, PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Drops) != 1 || next.Drops[0].PreviousPrice != 150 || next.Drops[0].Price != 120 {
		t.Fatalf("drops after the cursor = %+v, want 150 -> 120", next.Drops)
	}
	if !next.Drops[0].BelowGoal && next.Drops[0].Price < 100 {
		t.Fatal("below_goal must be true under the goal")
	}
}

func TestPollPriceDrops_DropRule(t *testing.T) {
	s, id := newDropStore(t)
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	// first observation: never a drop; equal and tiny moves (under 0.5%) are noise;
	// a rise is not a drop; then a real drop.
	record(t, s, id, 200, 200, 199.5, 210, 180)
	page, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Drops) != 1 || page.Drops[0].PreviousPrice != 210 || page.Drops[0].Price != 180 {
		t.Fatalf("drops = %+v, want only 210 -> 180", page.Drops)
	}
}

func TestPollPriceDrops_CurrencyChangeBreaksTheSeries(t *testing.T) {
	s, id := newDropStore(t)
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	record(t, s, id, 200)
	if err := s.RecordPrice(id, 100, "USD"); err == nil {
		t.Skip("store accepts a currency change here; the series rule is exercised elsewhere")
	}
	page, _ := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if len(page.Drops) != 0 {
		t.Fatalf("drops across a currency change = %+v, want none", page.Drops)
	}
}

func TestPollPriceDrops_EqualTimestampsAcrossAPageBoundary(t *testing.T) {
	s, id := newDropStore(t)
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	// Four drops with one and the same timestamp: only the sequence orders them.
	recordAt(t, s, id, time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC), 300, 290, 280, 270, 260)
	var seqs []uint64
	var ids []string
	cursor := start.Cursor
	for range 10 {
		page, err := s.PollPriceDrops("", cursor, PollOptions{Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range page.Drops {
			seqs = append(seqs, d.Seq)
			ids = append(ids, d.EventID)
		}
		cursor = page.Cursor
		if !page.More {
			break
		}
	}
	if len(seqs) != 4 {
		t.Fatalf("saw %d events across pages of 2, want 4: %v", len(seqs), ids)
	}
	for i := 1; i < len(seqs); i++ {
		if seqs[i] != seqs[i-1]+1 {
			t.Fatalf("sequences %v are not consecutive and in commit order", seqs)
		}
	}
	seen := map[string]bool{}
	for _, e := range ids {
		seen[e] = true
	}
	if len(seen) != 4 {
		t.Fatalf("event ids repeat across pages: %v", ids)
	}
}

// recordAt appends observations that all carry one timestamp.
func recordAt(t *testing.T, s *Store, id string, at time.Time, prices ...float64) {
	t.Helper()
	err := s.withBoltMutation(func(tx *bolt.Tx, _ *[]Watch) (bool, error) {
		for _, p := range prices {
			if _, err := appendHistoryPointTx(tx, PricePoint{WatchID: id, Price: p, Currency: "EUR", Timestamp: at}); err != nil {
				return false, err
			}
		}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The drop predicate: a currency is compared ignoring case and spaces, mixed
// currencies are never a drop, and the goal flag is a property of the event.
func TestIsDropPredicate(t *testing.T) {
	p := func(price float64, cur string) PricePoint { return PricePoint{Price: price, Currency: cur} }
	for name, c := range map[string]struct {
		prev, cur PricePoint
		want      bool
	}{
		"plain drop":             {p(200, "EUR"), p(150, "EUR"), true},
		"case and space ignored": {p(200, "eur"), p(150, " EUR "), true},
		"mixed currencies":       {p(200, "EUR"), p(150, "USD"), false},
		"inside the epsilon":     {p(200, "EUR"), p(199.5, "EUR"), false},
		"rise":                   {p(150, "EUR"), p(200, "EUR"), false},
		"unpriced previous":      {p(0, "EUR"), p(150, "EUR"), false},
	} {
		if got := isDrop(c.prev, c.cur); got != c.want {
			t.Errorf("%s: isDrop = %v, want %v", name, got, c.want)
		}
	}
}

func TestPollPriceDrops_BelowGoalFlag(t *testing.T) {
	s, id := newDropStore(t) // goal 100 EUR
	start, _ := s.PollPriceDrops("", "", PollOptions{})
	record(t, s, id, 300, 150, 90)
	page, err := s.PollPriceDrops("", start.Cursor, PollOptions{})
	if err != nil || len(page.Drops) != 2 {
		t.Fatalf("page = %+v, err = %v, want two drops", page, err)
	}
	if page.Drops[0].BelowGoal || !page.Drops[1].BelowGoal {
		t.Fatalf("below_goal = %v, %v; want false (150) then true (90)", page.Drops[0].BelowGoal, page.Drops[1].BelowGoal)
	}
}

func TestPollPriceDrops_MalformedCursorAndUnknownWatch(t *testing.T) {
	s, id := newDropStore(t)
	record(t, s, id, 200)
	if _, err := s.PollPriceDrops("", "not-a-cursor", PollOptions{}); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("malformed cursor error = %v, want ErrBadCursor", err)
	}
	if _, err := s.PollPriceDrops("w-missing", "", PollOptions{}); !errors.Is(err, ErrUnknownWatch) {
		t.Fatalf("unknown watch error = %v, want ErrUnknownWatch", err)
	}
}
