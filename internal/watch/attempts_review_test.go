package watch

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// MIK-10965 review round: attempts are recorded only for checks that really
// ran, and a usable price is a usable price whatever happened after it.

func TestAttempts_ARoomWatchWithoutARoomCheckerIsNotAnAttempt(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, _, err := s.Add(Watch{Type: "room", HotelName: "Lutetia", RoomKeywords: []string{"suite"}, DepartDate: "2027-03-01", ReturnDate: "2027-03-03", BelowPrice: 900, Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	CheckAll(context.Background(), s, &mockChecker{price: 90, currency: "EUR"})
	CheckAllBounded(context.Background(), s, &mockChecker{price: 90, currency: "EUR"}, nil, BoundedOptions{})
	if all, _ := s.Attempts(); len(all) != 0 {
		t.Fatalf("attempts = %+v, want none: no room check was dispatched", all)
	}
}

func TestAttempts_ACancelledRoundDispatchesAndRecordsNothing(t *testing.T) {
	s, _ := attemptStore(t, 2)
	var calls atomic.Int32
	checker := checkerFunc(func(context.Context, Watch) (float64, string, string, error) {
		calls.Add(1)
		return 90, "EUR", "", nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	CheckAll(ctx, s, checker)
	for i := 0; i < 40; i++ { // the slot select is a coin toss when both cases are ready
		CheckAllBounded(ctx, s, checker, nil, BoundedOptions{})
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("the checker ran %d times under a cancelled context, want 0", got)
	}
	if all, _ := s.Attempts(); len(all) != 0 {
		t.Fatalf("attempts = %+v, want none", all)
	}
}

func TestAttempts_AUsablePriceCountsWhateverHappenedAfterIt(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := map[string]struct {
		r    CheckResult
		want bool
	}{
		"priced":                 {CheckResult{NewPrice: 90}, true},
		"price then write error": {CheckResult{NewPrice: 90, Error: errors.New("update watch and record price: disk full")}, true},
		"provider error":         {CheckResult{Error: errors.New("blocked")}, false},
		"zero price":             {CheckResult{}, false},
		"stale answer":           {CheckResult{NewPrice: 90, Stale: true}, false},
	}
	for name, c := range cases {
		c.r.Watch = Watch{ID: "w"}
		if got := attemptFor(c.r, at); got.GotPrice != c.want || got.WatchID != "w" || !got.At.Equal(at) {
			t.Errorf("%s: attempt = %+v, want GotPrice %v", name, got, c.want)
		}
	}
}

func TestAttempts_AnOwnerScopedRoundReallyRanAndIsNotRecorded(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, _, err := s.Add(Watch{Owner: "oauth:sub:alice", Type: "flight", Origin: "HEL", Destination: "BCN", DepartDate: "2027-03-01", BelowPrice: 100, Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	checker := checkerFunc(func(context.Context, Watch) (float64, string, string, error) {
		calls.Add(1)
		return 90, "EUR", "", nil
	})
	CheckAllBounded(context.Background(), s, checker, nil, BoundedOptions{OwnerScoped: true, Owner: "oauth:sub:alice"})
	if calls.Load() != 1 {
		t.Fatalf("the checker ran %d times, want 1: alice's watch was checked", calls.Load())
	}
	if all, _ := s.Attempts(); len(all) != 0 {
		t.Fatalf("attempts = %+v, want none from an owner-scoped round", all)
	}
}

func TestAttempts_EmptyAndReversedWindowsAgree(t *testing.T) {
	s := NewStore(t.TempDir())
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, w := range map[string][2]time.Time{"empty": {t0, t0}, "reversed": {t0.Add(time.Hour), t0}} {
		if got := spans(t, s, "w", w[0], w[1], time.Hour); len(got) != 0 {
			t.Errorf("%s window with no attempts = %+v, want no spans", name, got)
		}
	}
	if err := s.RecordAttempt(Attempt{WatchID: "w", At: t0, GotPrice: true}); err != nil {
		t.Fatal(err)
	}
	for name, w := range map[string][2]time.Time{"empty": {t0, t0}, "reversed": {t0.Add(time.Hour), t0}} {
		if got := spans(t, s, "w", w[0], w[1], time.Hour); len(got) != 0 {
			t.Errorf("%s window with attempts = %+v, want no spans", name, got)
		}
	}
}
