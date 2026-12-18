package flights

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	bx "github.com/MikkoParkkola/trvl/internal/batchexec"
	sctx "github.com/MikkoParkkola/trvl/internal/searchctx"
)

// The code seat (gpt-20261218T230425Z-39309) on the shared-call design.

// The leader's command is declined after the shared search was joined but before
// its Google request: the shared run skips Google and the follower, whose command
// is healthy, is handed that skip. It must search again on its own and get the
// real answer.
func TestFollowerHandedASkipSearchesAgainAndGetsTheRealResult(t *testing.T) {
	closed := make(chan struct{})
	close(closed)
	server, arrived := heldGoogle(t, makeTestFlightBody(t), closed)
	client := bx.NewTestClient(server.URL)
	leader := sctx.WithGoogleDeclineMemory(context.Background())
	follower := sctx.WithGoogleDeclineMemory(context.Background())
	opts := SearchOptions{Adults: 1}

	// The leader's shared run waits for its command's Google turn, which the test holds.
	giveBack, err := sctx.AwaitGoogleTurn(leader)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = SearchFlightsWithClient(leader, client, "AMS", "HEL", "2026-10-09", opts)
	}()
	time.Sleep(200 * time.Millisecond)
	var got bool
	go func() {
		defer wg.Done()
		res, serr := SearchFlightsWithClient(follower, client, "AMS", "HEL", "2026-10-09", opts)
		got = serr == nil && res != nil && len(res.Flights) > 0
	}()
	time.Sleep(300 * time.Millisecond)
	sctx.MarkGoogleDeclined(leader, "declined while the shared run waited")
	giveBack()
	wg.Wait()

	if !got {
		t.Error("the follower did not get the real result after being handed a skip")
	}
	if sctx.GoogleDeclined(follower) {
		t.Error("the follower's command was marked although Google answered it")
	}
	if n := arrived.Load(); n != 1 {
		t.Errorf("Google requests = %d, want 1 (the follower's own search)", n)
	}
}

// A declined command whose caller has already gone searches no further: the
// caller's cancellation comes back, and no Google request is sent.
func TestDeclinedCommandWithACancelledCallerReturnsTheCancellation(t *testing.T) {
	closed := make(chan struct{})
	close(closed)
	server, arrived := heldGoogle(t, makeTestFlightBody(t), closed)
	client := bx.NewTestClient(server.URL)
	command, cancel := context.WithCancel(sctx.WithGoogleDeclineMemory(context.Background()))
	sctx.MarkGoogleDeclined(command, "declined earlier")
	cancel()

	_, err := SearchFlightsWithClient(command, client, "AMS", "HEL", "2026-10-09", SearchOptions{Adults: 1})

	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the caller's cancellation", err)
	}
	if n := arrived.Load(); n != 0 {
		t.Errorf("Google requests = %d, want 0", n)
	}
}
