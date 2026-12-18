package flights

import (
	"context"
	"strings"
	"testing"

	bx "github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	sctx "github.com/MikkoParkkola/trvl/internal/searchctx"
)

// Code-seat fixes for MIK-11488 (gpt-20261218T222321Z-57790): what must NOT mark
// a command, what a skipped search says, how a joined search learns of a
// decline, and why two commands must not share a search once one is declined.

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

// A skipped search says it was not sent and names what happened first.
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
	if strings.Contains(err.Error(), "quota") {
		t.Errorf("error %q claims a quota", err)
	}
}

// A search that joined another command's in-flight search learns of a decline
// from the shared result.
func TestJoinedSearchLearnsTheDeclineFromTheSharedResult(t *testing.T) {
	declined := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{
		{ID: "kiwi", Status: models.StatusOK},
		{ID: "google_flights", Status: models.StatusRateLimited, Error: "google flights declined the request (code 9)"},
	}}
	cause, ok := googleDeclinedIn(declined)
	if !ok || !strings.Contains(cause, "code 9") {
		t.Fatalf("googleDeclinedIn = %q, %v; want the decline and its text", cause, ok)
	}
	answered := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{
		{ID: "google_flights", Status: models.StatusOK, Results: 3},
	}}
	if _, ok := googleDeclinedIn(answered); ok {
		t.Fatal("an answered search reads as declined")
	}
	if _, ok := googleDeclinedIn(nil); ok {
		t.Fatal("no result reads as declined")
	}
}

// Two commands share a search only while neither is declined: a declined command's
// search will be skipped, and its result must not reach a command that is not.
func TestSearchKeyChangesOnceTheCommandIsDeclined(t *testing.T) {
	command := sctx.WithGoogleDeclineMemory(context.Background())
	client := bx.NewTestClient("http://127.0.0.1:1")
	before := flightQueryKey(command, client, "AMS", "HEL", "2026-10-09", SearchOptions{Adults: 1})

	sctx.MarkGoogleDeclined(command)
	after := flightQueryKey(command, client, "AMS", "HEL", "2026-10-09", SearchOptions{Adults: 1})

	if before == after {
		t.Fatal("the search key did not change when the command was declined")
	}
}
