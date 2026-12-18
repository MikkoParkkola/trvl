package flights

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	bx "github.com/MikkoParkkola/trvl/internal/batchexec"
	sctx "github.com/MikkoParkkola/trvl/internal/searchctx"
)

// MIK-11488 concurrency checks. Each one fails if the line it guards is removed:
//   - the first: the turn held in searchGoogleFlightsWithClient
//   - the second: the joiner marking in searchFlightsWithClient

// slowGoogle answers every flights request with answer after pause, and counts
// the requests that reached it.
func slowGoogle(t *testing.T, answer []byte, pause time.Duration) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var arrived atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		arrived.Add(1)
		time.Sleep(pause)
		_, _ = rw.Write(answer)
	}))
	t.Cleanup(server.Close)
	return server, &arrived
}

// Several searches of one command start together (prefetches do). Each runs on
// its own client, so no client-level lock orders them. Google declines the
// first; the others must find the mark and send nothing. Without the command's
// turn, all of them pass the check before the first answer is in.
func TestConcurrentSearchesOfOneCommandSendOneRequestAfterADecline(t *testing.T) {
	server, arrived := slowGoogle(t, []byte(declinedStatusNineBody), 200*time.Millisecond)
	command := sctx.WithGoogleDeclineMemory(context.Background())

	var wg sync.WaitGroup
	for _, date := range []string{"2026-10-09", "2026-10-10", "2026-10-11", "2026-10-12"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = searchGoogleFlightsWithClient(command, bx.NewTestClient(server.URL), "AMS", "HEL", date, SearchOptions{Adults: 1})
		}()
	}
	wg.Wait()

	if got := arrived.Load(); got != 1 {
		t.Fatalf("requests from four concurrent searches of one command = %d, want 1", got)
	}
}

// Two commands run the same one-way search at the same time on one client, so
// the second joins the first's in-flight search instead of sending its own
// request. Google declines it. The command that only joined must be marked
// too, or its own later searches would ask Google again.
func TestCommandThatJoinedASharedSearchLearnsOfTheDecline(t *testing.T) {
	server, arrived := slowGoogle(t, []byte(declinedStatusNineBody), 300*time.Millisecond)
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
	time.Sleep(60 * time.Millisecond)
	go func() {
		defer wg.Done()
		_, _ = SearchFlightsWithClient(second, client, "AMS", "HEL", "2026-10-09", opts)
	}()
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
