package searchctx

import (
	"context"
	"sync"
	"testing"
)

func TestDeclineMemoryStartsUnset(t *testing.T) {
	ctx := WithGoogleDeclineMemory(context.Background())
	if GoogleDeclined(ctx) {
		t.Fatal("a fresh command reads as declined")
	}
}

func TestDeclineIsSharedByEverySearchDerivedFromTheCommandContext(t *testing.T) {
	command := WithGoogleDeclineMemory(context.Background())
	leg := context.WithValue(command, struct{}{}, "leg")
	timed, cancel := context.WithCancel(command)
	defer cancel()
	detached := context.WithoutCancel(command)

	MarkGoogleDeclined(leg)

	for name, c := range map[string]context.Context{"command": command, "leg": leg, "timed": timed, "detached": detached} {
		if !GoogleDeclined(c) {
			t.Errorf("%s context does not see the decline", name)
		}
	}
}

func TestDeclineMemoryIsCreatedOncePerCommand(t *testing.T) {
	outer := WithGoogleDeclineMemory(context.Background())
	inner := WithGoogleDeclineMemory(outer)

	MarkGoogleDeclined(inner)

	if !GoogleDeclined(outer) {
		t.Fatal("an inner search that asks for a memory must reuse the command's, not start its own")
	}
}

func TestSeparateCommandsDoNotShareADecline(t *testing.T) {
	first := WithGoogleDeclineMemory(context.Background())
	second := WithGoogleDeclineMemory(context.Background())

	MarkGoogleDeclined(first)

	if GoogleDeclined(second) {
		t.Fatal("a decline in one command leaked into another")
	}
}

func TestMarkingWithoutAMemoryChangesNothing(t *testing.T) {
	bare := context.Background()
	MarkGoogleDeclined(bare)
	if GoogleDeclined(bare) {
		t.Fatal("a context with no memory reads as declined")
	}
}

func TestDeclineMemoryHoldsUnderConcurrentUse(t *testing.T) {
	ctx := WithGoogleDeclineMemory(context.Background())
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			MarkGoogleDeclined(ctx)
		}()
		go func() {
			defer wg.Done()
			_ = GoogleDeclined(ctx)
		}()
	}
	wg.Wait()
	if !GoogleDeclined(ctx) {
		t.Fatal("decline lost under concurrent marking")
	}
}
