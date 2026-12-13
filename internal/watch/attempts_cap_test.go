package watch

import (
	"slices"
	"testing"
	"time"
)

// MIK-10965: the cap, and what coverage can and cannot claim.

func TestAttempts_TheCapKeepsTheNewestAndHoldsAfterAReopen(t *testing.T) {
	old := maxAttemptRecords
	t.Cleanup(func() { maxAttemptRecords = old })
	maxAttemptRecords = 3
	dir := t.TempDir()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	rec := func(s *Store, from, to int) {
		for i := from; i < to; i++ {
			if err := s.RecordAttempt(Attempt{WatchID: "w", At: base.Add(time.Duration(i) * time.Hour), GotPrice: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	rec(NewStore(dir), 0, 5)
	got, _ := NewStore(dir).Attempts()
	if len(got) != 3 || !got[0].At.Equal(base.Add(2*time.Hour)) || !got[2].At.Equal(base.Add(4*time.Hour)) {
		t.Fatalf("attempts = %+v, want the newest three in order", got)
	}
	rec(NewStore(dir), 5, 7) // a new process after the reopen still holds the cap
	got, _ = NewStore(dir).Attempts()
	if len(got) != 3 || !got[0].At.Equal(base.Add(4*time.Hour)) || !got[2].At.Equal(base.Add(6*time.Hour)) {
		t.Fatalf("attempts after reopen = %+v, want hours 4 to 6", got)
	}
}

func spans(t *testing.T, s *Store, id string, from, to time.Time, gap time.Duration) []Span {
	t.Helper()
	got, err := s.CoverageGaps(id, from, to, gap)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAttempts_CoverageTellsSleepFromAThinMarket(t *testing.T) {
	s := NewStore(t.TempDir())
	t0 := time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)
	for _, a := range []Attempt{
		{WatchID: "w", At: t0, GotPrice: true},
		{WatchID: "w", At: t0.Add(30 * time.Minute)}, // ran, no usable price: still covered
		{WatchID: "w", At: t0.Add(60 * time.Minute)},
		{WatchID: "w", At: t0.Add(9 * time.Hour), GotPrice: true}, // the machine slept 8 hours
		{WatchID: "other", At: t0.Add(5 * time.Hour)},             // another watch's attempt proves nothing for w
	} {
		if err := s.RecordAttempt(a); err != nil {
			t.Fatal(err)
		}
	}
	got := spans(t, s, "w", t0, t0.Add(9*time.Hour), 2*time.Hour)
	want := []Span{
		{From: t0, To: t0.Add(60 * time.Minute), State: Covered},
		{From: t0.Add(60 * time.Minute), To: t0.Add(9 * time.Hour), State: Gap},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("spans = %+v, want %+v", got, want)
	}
}

func TestAttempts_BeforeTheOldestRetainedAttemptIsUnknownNotDowntime(t *testing.T) {
	s := NewStore(t.TempDir())
	t0 := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	if err := s.RecordAttempt(Attempt{WatchID: "w", At: t0, GotPrice: true}); err != nil {
		t.Fatal(err)
	}
	got := spans(t, s, "w", t0.Add(-48*time.Hour), t0, 2*time.Hour)
	want := []Span{{From: t0.Add(-48 * time.Hour), To: t0, State: Unknown}}
	if !slices.Equal(got, want) {
		t.Fatalf("spans = %+v, want %+v", got, want)
	}
	// A watch with no attempt at all is unknown everywhere, never a gap.
	none := spans(t, s, "never-checked", t0, t0.Add(10*time.Hour), time.Hour)
	if len(none) != 1 || none[0].State != Unknown {
		t.Fatalf("a watch with no attempts = %+v, want one unknown span", none)
	}
	// After the last attempt, silence longer than maxGap is a gap.
	tail := spans(t, s, "w", t0, t0.Add(10*time.Hour), 2*time.Hour)
	if len(tail) != 1 || tail[0].State != Gap {
		t.Fatalf("silence after the last attempt = %+v, want one gap", tail)
	}
}

func TestAttempts_AgedOutRecordsReadAsUnknown(t *testing.T) {
	old := maxAttemptRecords
	t.Cleanup(func() { maxAttemptRecords = old })
	maxAttemptRecords = 2
	s := NewStore(t.TempDir())
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		if err := s.RecordAttempt(Attempt{WatchID: "w", At: t0.Add(time.Duration(i) * 30 * time.Minute), GotPrice: true}); err != nil {
			t.Fatal(err)
		}
	}
	got := spans(t, s, "w", t0, t0.Add(90*time.Minute), time.Hour)
	if len(got) < 1 || got[0].State != Unknown || !got[0].To.Equal(t0.Add(time.Hour)) {
		t.Fatalf("spans = %+v, want the aged-out first hour unknown", got)
	}
}

// A store written by the build before attempts existed goes through a check, a
// history rewrite and a reopen with its history and watches intact.
func TestAttempts_APreChangeStoreSurvivesCheckRewriteAndReopen(t *testing.T) {
	s, ids := attemptStore(t, 2)
	record(t, s, ids[0], 300, 280)
	want := len(s.History(ids[0]))
	CheckAll(t.Context(), s, &mockChecker{price: 270, currency: "EUR"})
	if _, err := s.Remove(ids[1]); err != nil { // rewrites the watches and history
		t.Fatal(err)
	}
	again := NewStore(s.dir)
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	if got := len(again.History(ids[0])); got != want+1 {
		t.Fatalf("history = %d points, want %d", got, want+1)
	}
	if got := readSchema(t, again); got != "3" {
		t.Fatalf("schema = %q, want 3", got)
	}
	if a, _ := again.Attempts(); len(a) == 0 {
		t.Fatal("attempts lost across the rewrite and reopen")
	}
}
