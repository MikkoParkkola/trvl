package searchctx

import (
	"context"
	"testing"
	"time"
)

type contextKey string

func TestDetachedWithin_PreservesValuesAndDetachesParentCancellation(t *testing.T) {
	parent, parentCancel := context.WithCancel(context.WithValue(context.Background(), contextKey("trace_id"), "abc123"))
	defer parentCancel()

	shared, sharedCancel := DetachedWithin(parent, time.Second)
	defer sharedCancel()

	if got := shared.Value(contextKey("trace_id")); got != "abc123" {
		t.Fatalf("shared context value = %v, want %q", got, "abc123")
	}

	parentCancel()

	select {
	case <-shared.Done():
		t.Fatal("shared context was cancelled by parent cancellation")
	case <-time.After(25 * time.Millisecond):
	}

	sharedCancel()

	select {
	case <-shared.Done():
	case <-time.After(time.Second):
		t.Fatal("shared context did not observe its own cancellation")
	}
}

func TestDetachedWithin_UsesOwnTimeoutInsteadOfParentDeadline(t *testing.T) {
	parent, parentCancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer parentCancel()

	parentDeadline, ok := parent.Deadline()
	if !ok {
		t.Fatal("parent context unexpectedly has no deadline")
	}

	shared, sharedCancel := DetachedWithin(parent, 120*time.Millisecond)
	defer sharedCancel()

	sharedDeadline, ok := shared.Deadline()
	if !ok {
		t.Fatal("shared context unexpectedly has no deadline")
	}
	if !sharedDeadline.After(parentDeadline.Add(50 * time.Millisecond)) {
		t.Fatalf("shared deadline %v unexpectedly tracked parent deadline %v", sharedDeadline, parentDeadline)
	}

	<-parent.Done()

	select {
	case <-shared.Done():
		t.Fatal("shared context ended when parent deadline expired")
	case <-time.After(25 * time.Millisecond):
	}

	select {
	case <-shared.Done():
		if err := shared.Err(); err != context.DeadlineExceeded {
			t.Fatalf("shared context err = %v, want %v", err, context.DeadlineExceeded)
		}
	case <-time.After(250 * time.Millisecond):
		t.Fatal("shared context did not time out with its own deadline")
	}
}

// A caller with less time than a run gets one of its own that ends with it;
// callers of one command, which end together, still share it.
func TestForCaller(t *testing.T) {
	short, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	long, cancelLong := context.WithTimeout(t.Context(), time.Hour)
	defer cancelLong()
	for name, ctx := range map[string]context.Context{"no deadline": t.Context(), "enough time": long} {
		if key, limit := ForCaller(ctx, "k", time.Minute); key != "k" || limit != time.Minute {
			t.Errorf("%s: %q for %v, want the shared run", name, key, limit)
		}
	}
	key, limit := ForCaller(short, "k", time.Minute)
	again, _ := ForCaller(context.WithValue(short, contextKey("x"), 1), "k", time.Minute)
	if key == "k" || key != again || limit > time.Second {
		t.Errorf("short on time: %q and %q for %v, want one run of its own of at most a second", key, again, limit)
	}
}

func TestUntilAnswerEndsShortlyBefore(t *testing.T) {
	for left, before := range map[time.Duration]time.Duration{time.Minute: 2 * time.Second, 10 * time.Second: time.Second} {
		ctx, cancel := context.WithTimeout(t.Context(), left)
		waiting, stop := UntilAnswer(ctx)
		end, _ := ctx.Deadline()
		got, _ := waiting.Deadline()
		if d := end.Sub(got) - before; d > 0 || d < -100*time.Millisecond {
			t.Errorf("%v left: stops %v early, want %v", left, end.Sub(got), before)
		}
		stop()
		cancel()
	}
	if waiting, stop := UntilAnswer(t.Context()); waiting.Err() == nil {
		if _, ok := waiting.Deadline(); ok {
			t.Error("a search without a deadline got one")
		}
		stop()
	}
}
