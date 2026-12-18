package searchctx

import (
	"context"
	"testing"
)

func TestFreshMemoryReplacesTheCommandsAndDoesNotShareIt(t *testing.T) {
	command := WithGoogleDeclineMemory(context.Background())
	execution := WithFreshGoogleDeclineMemory(command)

	MarkGoogleDeclined(execution, "inside the shared execution")
	if GoogleDeclined(command) {
		t.Fatal("a decline recorded in a shared execution marked the command that started it")
	}

	other := WithFreshGoogleDeclineMemory(command)
	MarkGoogleDeclined(command)
	if GoogleDeclined(other) {
		t.Fatal("an earlier decline of the command reached an execution it did not start")
	}
	if !GoogleDeclined(execution) {
		t.Fatal("the execution lost its own decline")
	}
}

func TestFreshMemoryOnABareContextCarriesOne(t *testing.T) {
	fresh := WithFreshGoogleDeclineMemory(context.Background())
	MarkGoogleDeclined(fresh)
	if !GoogleDeclined(fresh) {
		t.Fatal("a fresh memory does not record a decline")
	}
}
