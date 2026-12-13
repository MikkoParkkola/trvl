package watch

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// MIK-10965: every finished check leaves an attempt record.

func attemptStore(t *testing.T, n int) (*Store, []string) {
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

type checkerFunc func(context.Context, Watch) (float64, string, string, error)

func (f checkerFunc) CheckPrice(ctx context.Context, w Watch) (float64, string, string, error) {
	return f(ctx, w)
}

func attemptsByWatch(t *testing.T, s *Store) map[string][]Attempt {
	t.Helper()
	all, err := s.Attempts()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]Attempt{}
	for _, a := range all {
		out[a.WatchID] = append(out[a.WatchID], a)
	}
	return out
}

func TestAttempts_EveryFinishedCheckIsRecorded(t *testing.T) {
	s, ids := attemptStore(t, 2)
	CheckAll(context.Background(), s, &mockChecker{price: 90, currency: "EUR"})
	got := attemptsByWatch(t, s)
	for _, id := range ids {
		if len(got[id]) != 1 || !got[id][0].GotPrice || got[id][0].At.IsZero() {
			t.Fatalf("attempts for %s = %+v, want one that got a price", id, got[id])
		}
	}
}

func TestAttempts_NoUsablePriceIsRecordedAsSuch(t *testing.T) {
	s, ids := attemptStore(t, 1)
	CheckAll(context.Background(), s, &mockChecker{err: errors.New("provider blocked")})
	CheckAll(context.Background(), s, &mockChecker{price: 0, currency: "EUR"}) // a zero price is no price
	got := attemptsByWatch(t, s)[ids[0]]
	if len(got) != 2 || got[0].GotPrice || got[1].GotPrice {
		t.Fatalf("attempts = %+v, want two with no usable price", got)
	}
}

func TestAttempts_AWatchTheRoundNeverReachedHasNoAttempt(t *testing.T) {
	s, _ := attemptStore(t, 2)
	ctx, cancel := context.WithCancel(context.Background())
	checker := checkerFunc(func(context.Context, Watch) (float64, string, string, error) {
		cancel() // the round is cut short after the first watch
		return 90, "EUR", "", nil
	})
	CheckAll(ctx, s, checker)
	all, _ := s.Attempts()
	if len(all) != 1 {
		t.Fatalf("attempts = %+v, want only the watch that was reached", all)
	}
}

func TestAttempts_BoundedChecksRecordToo(t *testing.T) {
	s, ids := attemptStore(t, 2)
	CheckAllBounded(context.Background(), s, &mockChecker{price: 90, currency: "EUR"}, nil, BoundedOptions{})
	got := attemptsByWatch(t, s)
	if len(got[ids[0]]) != 1 || len(got[ids[1]]) != 1 {
		t.Fatalf("attempts = %+v, want one per watch", got)
	}
}

func TestAttempts_ARoundOverOneOwnersWatchesIsNotRecorded(t *testing.T) {
	s, _ := attemptStore(t, 2)
	CheckAllBounded(context.Background(), s, &mockChecker{price: 90, currency: "EUR"}, nil, BoundedOptions{OwnerScoped: true, Owner: "oauth:sub:alice"})
	if all, _ := s.Attempts(); len(all) != 0 {
		t.Fatalf("attempts = %+v, want none: it is not the watcher's round", all)
	}
}

func TestAttempts_NoWatchesLeavesNoRecord(t *testing.T) {
	s := NewStore(t.TempDir())
	CheckAll(context.Background(), s, &mockChecker{price: 90, currency: "EUR"})
	if all, _ := s.Attempts(); len(all) != 0 {
		t.Fatalf("attempts = %+v, want none", all)
	}
}

// Two stores in one process recording at once lose nothing. The file lock
// across real processes is shown in attempts_process_test.go.
func TestAttempts_ConcurrentStoresLoseNoAttempt(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	for p := 0; p < 2; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := NewStore(dir)
			for i := 0; i < 10; i++ {
				if err := s.RecordAttempt(Attempt{WatchID: "w", At: time.Now(), GotPrice: true}); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	got, err := NewStore(dir).Attempts()
	if err != nil || len(got) != 20 {
		t.Fatalf("attempts = %d (err %v), want 20", len(got), err)
	}
}
