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

// MIK-11488 concurrency check. It fails if the turn held in
// searchGoogleFlightsWithClient is removed (proof ref red/11488-f).
//
// Timing: the test never fails because a goroutine is slow; with the turn in
// place the answer is 1 request however the goroutines are scheduled. The wait
// below only gives the other callers up to a second to show a second request, so
// that without the turn they would all be past the check; a slow runner makes the
// proof weaker (the seat asked for a signal that the callers have reached the
// turn, which only production code could give), not the test flaky.

// heldGoogle answers every flights request with answer once release is closed,
// and counts the requests that reached it.
func heldGoogle(t *testing.T, answer []byte, release <-chan struct{}) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var arrived atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		arrived.Add(1)
		select {
		case <-release:
		case <-time.After(10 * time.Second):
		}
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
	release := make(chan struct{})
	server, arrived := heldGoogle(t, []byte(declinedStatusNineBody), release)
	command := sctx.WithGoogleDeclineMemory(context.Background())

	dates := []string{"2026-10-09", "2026-10-10", "2026-10-11", "2026-10-12"}
	var started, finished sync.WaitGroup
	started.Add(len(dates))
	for _, date := range dates {
		finished.Add(1)
		go func() {
			defer finished.Done()
			started.Done()
			_, _ = searchGoogleFlightsWithClient(command, bx.NewTestClient(server.URL), "AMS", "HEL", date, SearchOptions{Adults: 1})
		}()
	}
	started.Wait()
	// Without the turn the other callers dial at once, so a second request shows
	// up within moments: wait up to a second for one, then let the first answer
	// go. With the turn this waits the whole second and the answer is still 1.
	deadline := time.Now().Add(time.Second)
	for arrived.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	finished.Wait()

	if got := arrived.Load(); got != 1 {
		t.Fatalf("requests from four concurrent searches of one command = %d, want 1", got)
	}
}
