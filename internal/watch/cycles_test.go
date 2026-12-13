package watch

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

// MIK-10965: every check round leaves a record, so a series' history can tell
// a watcher that was not running (a gap) from a round that ran and found no
// price (a thin market).

func cycleStore(t *testing.T, n int) (*Store, []string) {
	t.Helper()
	s := NewStore(t.TempDir())
	var ids []string
	for i := 0; i < n; i++ {
		id, _, err := s.Add(Watch{Type: "flight", Origin: "HEL", Destination: []string{"BCN", "AMS", "ARN"}[i], DepartDate: "2027-03-01", BelowPrice: 100, Currency: "EUR"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return s, ids
}

func TestCycles_ACheckRoundIsRecorded(t *testing.T) {
	s, _ := cycleStore(t, 2)
	CheckAll(context.Background(), s, &mockChecker{price: 90, currency: "EUR"})
	got, err := s.Cycles()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Checked != 2 || len(got[0].Failed) != 0 || got[0].At.IsZero() {
		t.Fatalf("cycles = %+v, want one round of 2 watches with no failures", got)
	}
}

func TestCycles_AWatchWithoutAPriceIsListedAsFailed(t *testing.T) {
	s, ids := cycleStore(t, 1)
	CheckAll(context.Background(), s, &mockChecker{err: errors.New("provider blocked")})
	CheckAll(context.Background(), s, &mockChecker{price: 0, currency: "EUR"}) // a zero price is no price
	got, _ := s.Cycles()
	if len(got) != 2 {
		t.Fatalf("cycles = %+v, want two rounds", got)
	}
	for i, c := range got {
		if !slices.Equal(c.Failed, ids) {
			t.Errorf("round %d failed = %v, want %v", i, c.Failed, ids)
		}
	}
}

func TestCycles_AWatchTheRoundNeverReachedCountsAsFailed(t *testing.T) {
	s, ids := cycleStore(t, 2)
	ctx, cancel := context.WithCancel(context.Background())
	checker := checkerFunc(func(context.Context, Watch) (float64, string, string, error) {
		cancel() // the round is cut short after the first watch
		return 90, "EUR", "", nil
	})
	CheckAll(ctx, s, checker)
	got, _ := s.Cycles()
	if len(got) != 1 || got[0].Checked != 2 {
		t.Fatalf("cycles = %+v, want one round that was asked to check 2 watches", got)
	}
	if len(got[0].Failed) != 1 || !slices.Contains(ids, got[0].Failed[0]) {
		t.Fatalf("failed = %v, want exactly the unreached watch", got[0].Failed)
	}
}

func TestCycles_BoundedChecksRecordToo(t *testing.T) {
	s, _ := cycleStore(t, 2)
	CheckAllBounded(context.Background(), s, &mockChecker{price: 90, currency: "EUR"}, nil, BoundedOptions{})
	got, _ := s.Cycles()
	if len(got) != 1 || got[0].Checked != 2 {
		t.Fatalf("cycles = %+v, want one round of 2 watches", got)
	}
}

func TestCycles_NoWatchesLeavesNoRecord(t *testing.T) {
	s := NewStore(t.TempDir())
	CheckAll(context.Background(), s, &mockChecker{price: 90, currency: "EUR"})
	if got, _ := s.Cycles(); len(got) != 0 {
		t.Fatalf("cycles = %+v, want none: nothing was observed", got)
	}
}

func TestCycles_TheCapKeepsTheNewest(t *testing.T) {
	old := maxCycleRecords
	t.Cleanup(func() { maxCycleRecords = old })
	maxCycleRecords = 3
	s, _ := cycleStore(t, 1)
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		if err := s.RecordCycle(CycleRecord{At: base.Add(time.Duration(i) * time.Hour), Checked: i + 1}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.Cycles()
	if len(got) != 3 || got[0].Checked != 3 || got[2].Checked != 5 {
		t.Fatalf("cycles = %+v, want the newest three in order", got)
	}
}

func TestCycles_CoverageGapsTellSleepFromAThinMarket(t *testing.T) {
	s, ids := cycleStore(t, 1)
	t0 := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)
	rounds := []CycleRecord{
		{At: t0, Checked: 1},
		{At: t0.Add(30 * time.Minute), Checked: 1, Failed: ids}, // ran, found nothing: not a gap
		{At: t0.Add(60 * time.Minute), Checked: 1, Failed: ids},
		{At: t0.Add(9 * time.Hour), Checked: 1}, // the machine slept 8 hours
	}
	for _, r := range rounds {
		if err := s.RecordCycle(r); err != nil {
			t.Fatal(err)
		}
	}
	gaps, err := s.CoverageGaps(t0, t0.Add(9*time.Hour), 2*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	want := []Interval{{From: t0.Add(60 * time.Minute), To: t0.Add(9 * time.Hour)}}
	if !slices.Equal(gaps, want) {
		t.Fatalf("gaps = %+v, want %+v", gaps, want)
	}
	// With no rounds at all in the window, the whole window is a gap.
	empty, _ := s.CoverageGaps(t0.Add(48*time.Hour), t0.Add(60*time.Hour), 2*time.Hour)
	if len(empty) != 1 || empty[0].From != t0.Add(48*time.Hour) || empty[0].To != t0.Add(60*time.Hour) {
		t.Fatalf("a window with no rounds = %+v, want the whole window", empty)
	}
}

// A store written before cycles existed gains the bucket on the first round,
// without a rewrite of its watches or history.
func TestCycles_APreChangeStoreGainsTheBucketQuietly(t *testing.T) {
	s, ids := cycleStore(t, 1)
	record(t, s, ids[0], 300, 280)
	before := s.History(ids[0])
	if err := s.RecordCycle(CycleRecord{At: time.Now(), Checked: 1}); err != nil {
		t.Fatal(err)
	}
	again := NewStore(s.dir)
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	if got := again.History(ids[0]); len(got) != len(before) {
		t.Fatalf("history changed: %d points, want %d", len(got), len(before))
	}
	if got := readSchema(t, again); got != "3" {
		t.Fatalf("schema = %q, want 3", got)
	}
	if c, _ := again.Cycles(); len(c) != 1 {
		t.Fatalf("cycles after reload = %+v, want 1", c)
	}
}

type checkerFunc func(context.Context, Watch) (float64, string, string, error)

func (f checkerFunc) CheckPrice(ctx context.Context, w Watch) (float64, string, string, error) {
	return f(ctx, w)
}

// Two processes (two stores on one directory) recording rounds at once lose
// none: the file lock serialises them.
func TestCycles_ConcurrentStoresLoseNoRound(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for p := 0; p < 2; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := NewStore(dir)
			for i := 0; i < 10; i++ {
				if err := s.RecordCycle(CycleRecord{At: time.Now(), Checked: 1}); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	got, err := NewStore(dir).Cycles()
	if err != nil || len(got) != 20 {
		t.Fatalf("cycles = %d (err %v), want 20", len(got), err)
	}
}
