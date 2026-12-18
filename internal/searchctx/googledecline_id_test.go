package searchctx

import (
	"context"
	"testing"
)

func TestMemoryIdentifiesTheCommand(t *testing.T) {
	first := WithGoogleDeclineMemory(context.Background())
	second := WithGoogleDeclineMemory(context.Background())
	derived, cancel := context.WithCancel(first)
	defer cancel()

	if GoogleDeclineMemoryID(first) == "" {
		t.Fatal("a command has no id")
	}
	if GoogleDeclineMemoryID(first) == GoogleDeclineMemoryID(second) {
		t.Fatal("two commands share an id")
	}
	if GoogleDeclineMemoryID(first) != GoogleDeclineMemoryID(derived) {
		t.Fatal("a context derived from the command has another id")
	}
	if got := GoogleDeclineMemoryID(context.Background()); got != "" {
		t.Fatalf("a context with no memory has the id %q", got)
	}
}
