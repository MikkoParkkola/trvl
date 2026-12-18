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
// searchGoogleFlightsWithClient is removed (proof ref red/11488-e).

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
