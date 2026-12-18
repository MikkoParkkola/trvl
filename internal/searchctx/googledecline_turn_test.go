package searchctx

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOneSearchOfACommandHoldsTheTurnAtATime(t *testing.T) {
	command := WithGoogleDeclineMemory(context.Background())
	release, err := AwaitGoogleTurn(command)
	if err != nil {
		t.Fatal(err)
	}

	got := make(chan struct{})
	go func() {
		next, err := AwaitGoogleTurn(command)
		if err == nil {
			defer next()
		}
		close(got)
	}()

	select {
	case <-got:
		t.Fatal("a second search got the turn while the first still held it")
	case <-time.After(100 * time.Millisecond):
	}

	release()
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("the second search never got the turn after the first gave it back")
	}
}

func TestWaitingForTheTurnEndsWithTheContext(t *testing.T) {
	command := WithGoogleDeclineMemory(context.Background())
	release, err := AwaitGoogleTurn(command)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	waiting, cancel := context.WithTimeout(command, 50*time.Millisecond)
	defer cancel()
	if _, err := AwaitGoogleTurn(waiting); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the context's deadline", err)
	}
}

func TestNoMemoryMeansNoQueue(t *testing.T) {
	bare := context.Background()
	first, err := AwaitGoogleTurn(bare)
	if err != nil {
		t.Fatal(err)
	}
	second, err := AwaitGoogleTurn(bare)
	if err != nil {
		t.Fatalf("a context with no memory queued a second search: %v", err)
	}
	first()
	second()
}

func TestTheFirstDeclineKeepsItsCause(t *testing.T) {
	command := WithGoogleDeclineMemory(context.Background())
	MarkGoogleDeclined(command, "first cause")
	MarkGoogleDeclined(command, "second cause")
	if got := GoogleDeclineCause(command); got != "first cause" {
		t.Fatalf("cause = %q, want the first", got)
	}
	if got := GoogleDeclineCause(context.Background()); got != "" {
		t.Fatalf("a context with no memory has the cause %q", got)
	}
}
