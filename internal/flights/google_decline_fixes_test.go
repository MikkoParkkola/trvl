package flights

import (
	"context"
	"strings"
	"testing"

	bx "github.com/MikkoParkkola/trvl/internal/batchexec"
	sctx "github.com/MikkoParkkola/trvl/internal/searchctx"
)

// Code-seat fixes for MIK-11488 (gpt-20261218T222321Z-57790 and the delta seat
// gpt-20261218T223030Z-24525): what must NOT mark a command, what a skipped
// search says, and why a search is shared only within one command.

// A request that fails because the caller's context ended is not a decline.
func TestCancelledSearchDoesNotMarkTheCommand(t *testing.T) {
	g := newGoogleStub(t, makeTestFlightBody(t))
	command, cancel := context.WithCancel(sctx.WithGoogleDeclineMemory(context.Background()))
	cancel()

	_ = askGoogle(command, g, "2026-10-09")

	if sctx.GoogleDeclined(command) {
		t.Fatal("a cancelled search marked the command as declined")
	}
}

// An answer with flights is not a decline.
func TestAnswerWithFlightsDoesNotMarkTheCommand(t *testing.T) {
	g := newGoogleStub(t, makeTestFlightBody(t))
	command := sctx.WithGoogleDeclineMemory(context.Background())

	if err := askGoogle(command, g, "2026-10-09"); err != nil {
		t.Fatalf("search: %v", err)
	}
	if sctx.GoogleDeclined(command) {
		t.Fatal("an answer with flights marked the command as declined")
	}
}

// A skipped search says it was not sent, repeats the recorded cause as it was
// first stated, and does not claim that Google answered anything itself.
func TestSkippedSearchNamesTheFirstCause(t *testing.T) {
	g := newGoogleStub(t, makeTestFlightBody(t))
	command := sctx.WithGoogleDeclineMemory(context.Background())
	sctx.MarkGoogleDeclined(command, "google flights cooling down: retry after 05:00:00 UTC")

	err := askGoogle(command, g, "2026-10-09")
	if err == nil {
		t.Fatal("a skipped search returned no error")
	}
	for _, want := range []string{"not sent", "cooling down", "retry after 05:00:00 UTC"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
	for _, not := range []string{"quota", "Google declined"} {
		if strings.Contains(err.Error(), not) {
			t.Errorf("error %q claims %q", err, not)
		}
	}
	if got := g.arrived.Load(); got != 0 {
		t.Errorf("requests = %d, want 0", got)
	}
}

// Callers of different commands share a search again, as before this ticket: the
// search key does not name the command, and a decline does not change it. A
// declined command stays out of the shared call by running on its own, not by
// a different key (see google_decline_share_test.go).
func TestSearchKeyIsTheSameAcrossCommands(t *testing.T) {
	client := bx.NewTestClient("http://127.0.0.1:1")
	opts := SearchOptions{Adults: 1}
	first := sctx.WithGoogleDeclineMemory(context.Background())
	second := sctx.WithGoogleDeclineMemory(context.Background())

	keyOf := func(ctx context.Context) string {
		return flightQueryKey(ctx, client, "AMS", "HEL", "2026-10-09", opts)
	}
	if keyOf(first) != keyOf(second) {
		t.Fatal("two commands with the same query have different search keys")
	}
	before := keyOf(first)
	sctx.MarkGoogleDeclined(first)
	if keyOf(first) != before {
		t.Fatal("marking a decline changed the search key")
	}
}
