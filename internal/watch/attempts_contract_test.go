package watch

import (
	"context"
	"testing"
	"time"
)

// MIK-10965 review: the prefilter on the raw record never lets one id read as another: w1 is not
// w10, and an id inside a longer field does not match.
func TestCoverageGaps_OneWatchIDIsNotAnother(t *testing.T) {
	s := NewStore(t.TempDir())
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if err := s.RecordAttempt(Attempt{WatchID: "w10", At: t0.Add(time.Duration(i) * 30 * time.Minute), GotPrice: true}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.CoverageGaps("w1", t0, t0.Add(time.Hour), 2*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].State != Unknown {
		t.Fatalf("w1 spans = %+v, want one unknown span: w10's attempts are not w1's", got)
	}
	own, _ := s.CoverageGaps("w10", t0, t0.Add(time.Hour), 2*time.Hour)
	if len(own) != 1 || own[0].State != Covered {
		t.Fatalf("w10 spans = %+v, want one covered span", own)
	}
}

// A cut-short round still answers once per watch, as the old
// loop and the bounded path do; the unreached ones carry the context error and
// leave no attempt.
func TestCheckAll_ACutShortRoundStillAnswersOncePerWatch(t *testing.T) {
	s, ids := attemptStore(t, 3)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results := CheckAll(ctx, s, &mockChecker{price: 90, currency: "EUR"})
	if len(results) != 3 {
		t.Fatalf("results = %d for a cancelled round, want 3", len(results))
	}
	for i, r := range results {
		if r.Watch.ID != ids[i] {
			t.Errorf("result %d is for %q, want %q", i, r.Watch.ID, ids[i])
		}
		if r.Error == nil {
			t.Errorf("result %d has no error, want the context error", i)
		}
	}

	// Cut short after the first watch: one real result, two unreached.
	ctx2, cancel2 := context.WithCancel(context.Background())
	first := checkerFunc(func(context.Context, Watch) (float64, string, string, error) {
		cancel2()
		return 90, "EUR", "", nil
	})
	results = CheckAll(ctx2, s, first)
	if len(results) != 3 || results[0].Error != nil || results[1].Error == nil || results[2].Error == nil {
		t.Fatalf("results = %+v, want one answered and two carrying the context error", results)
	}
	all, _ := s.Attempts()
	if len(all) != 1 {
		t.Fatalf("attempts = %+v, want only the watch that was checked", all)
	}
}
