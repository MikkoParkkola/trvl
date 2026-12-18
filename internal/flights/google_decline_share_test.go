package flights

import (
	"context"
	"sync"
	"testing"
	"time"

	bx "github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	sctx "github.com/MikkoParkkola/trvl/internal/searchctx"
)

// MIK-11488, second design: searches are shared across commands again (two
// callers of one query cause one upstream request, as on main), a skipped
// result is never a shared result, and a caller that gets a real decline from a
// shared search marks its own command.

// A command that already met a decline searches on its own: it must not join an
// in-flight search of another command, whose result it would then wait for and
// share. The other command's search is held open by the test; the declined
// command's search must return without waiting for it.
func TestSearchOfADeclinedCommandDoesNotJoinAnotherCommandsSearch(t *testing.T) {
	server, arrived := heldGoogle(t, makeTestFlightBody(t), make(chan struct{}))
	client := bx.NewTestClient(server.URL)
	opts := SearchOptions{Adults: 1}

	other := sctx.WithGoogleDeclineMemory(context.Background())
	key := flightQueryKey(other, client, "AMS", "HEL", "2026-10-09", opts)
	hold := make(chan struct{})
	entered := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = doFlightSearchSingleflight(other, key, func(context.Context) (*models.FlightSearchResult, error) {
			close(entered)
			<-hold
			return &models.FlightSearchResult{Success: true}, nil
		})
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the held search never started")
	}

	declined := sctx.WithGoogleDeclineMemory(context.Background())
	sctx.MarkGoogleDeclined(declined, "an earlier decline")
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = SearchFlightsWithClient(declined, client, "AMS", "HEL", "2026-10-09", opts)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the declined command's search waited for another command's in-flight search")
	}
	close(hold)
	wg.Wait()

	if got := arrived.Load(); got != 0 {
		t.Errorf("Google requests = %d, want 0 (the declined command sends none)", got)
	}
}

// The leader's command is declined while the shared search is already in
// flight (another search of that command met a decline): the follower, whose
// command is healthy, must still get the real answer, not a skip. The shared
// execution runs under a memory of its own, so the leader's later mark cannot
// reach it.
func TestFollowerGetsTheRealResultWhenTheLeadersCommandIsDeclinedMidFlight(t *testing.T) {
	release := make(chan struct{})
	server, arrived := heldGoogle(t, makeTestFlightBody(t), release)
	client := bx.NewTestClient(server.URL)
	leader := sctx.WithGoogleDeclineMemory(context.Background())
	follower := sctx.WithGoogleDeclineMemory(context.Background())
	opts := SearchOptions{Adults: 1}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = SearchFlightsWithClient(leader, client, "AMS", "HEL", "2026-10-09", opts)
	}()
	for arrived.Load() < 1 {
		time.Sleep(5 * time.Millisecond)
	}
	var got *models.FlightSearchResult
	var gotErr error
	go func() {
		defer wg.Done()
		got, gotErr = SearchFlightsWithClient(follower, client, "AMS", "HEL", "2026-10-09", opts)
	}()
	time.Sleep(300 * time.Millisecond)
	sctx.MarkGoogleDeclined(leader, "another search of the leader's command was declined")
	close(release)
	wg.Wait()

	if n := arrived.Load(); n != 1 {
		t.Fatalf("precondition: Google requests = %d, want 1 (the follower must have joined the leader)", n)
	}
	if gotErr != nil || got == nil || len(got.Flights) == 0 {
		t.Fatalf("the follower did not get the real result: err %v, result %+v", gotErr, got)
	}
	if sctx.GoogleDeclined(follower) {
		t.Error("the follower's command was marked although Google answered it")
	}
}

// Two commands run the same one-way search at the same time on one client, so
// the second joins the first's in-flight search: one upstream request. Google
// declines it. The command that only joined must be marked too, or its own later
// searches would ask Google again.
func TestCommandThatJoinedASharedSearchLearnsOfTheDecline(t *testing.T) {
	release := make(chan struct{})
	server, arrived := heldGoogle(t, []byte(declinedStatusNineBody), release)
	client := bx.NewTestClient(server.URL)
	first := sctx.WithGoogleDeclineMemory(context.Background())
	second := sctx.WithGoogleDeclineMemory(context.Background())
	opts := SearchOptions{Adults: 1}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = SearchFlightsWithClient(first, client, "AMS", "HEL", "2026-10-09", opts)
	}()
	for arrived.Load() < 1 {
		time.Sleep(5 * time.Millisecond)
	}
	go func() {
		defer wg.Done()
		_, _ = SearchFlightsWithClient(second, client, "AMS", "HEL", "2026-10-09", opts)
	}()
	// The second search is only a moment from the shared call; let it get there
	// before Google's answer is released. A slow runner can only make the
	// precondition below fail, never pass wrongly.
	time.Sleep(300 * time.Millisecond)
	close(release)
	wg.Wait()

	if got := arrived.Load(); got != 1 {
		t.Fatalf("precondition: Google requests = %d, want 1 (the second search must have joined the first)", got)
	}
	if !sctx.GoogleDeclined(first) {
		t.Error("the command that ran the search is not marked")
	}
	if !sctx.GoogleDeclined(second) {
		t.Error("the command that joined the shared search is not marked")
	}
}
