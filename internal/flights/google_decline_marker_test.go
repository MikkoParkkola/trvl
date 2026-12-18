package flights

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	bx "github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	sctx "github.com/MikkoParkkola/trvl/internal/searchctx"
)

// MIK-11488: searchGoogleFlightsWithClient has several callers (the one-way
// search, the native round-trip request, the cross-shop segment pricer). The
// decline memory must change nothing for a context that carries none, and must
// stop only the searches of the command whose memory was marked.

type googleStub struct {
	arrived atomic.Int32
	server  *httptest.Server
}

func newGoogleStub(t *testing.T, answer []byte) *googleStub {
	t.Helper()
	g := &googleStub{}
	g.server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		g.arrived.Add(1)
		_, _ = rw.Write(answer)
	}))
	t.Cleanup(g.server.Close)
	return g
}

func askGoogle(ctx context.Context, g *googleStub, date string) error {
	_, err := searchGoogleFlightsWithClient(ctx, bx.NewTestClient(g.server.URL), "AMS", "HEL", date, SearchOptions{Adults: 1})
	return err
}

// A context with no memory sends its request, every time (passes today and must
// keep passing).
func TestGoogleSearchWithoutAMemoryMakesItsRequest(t *testing.T) {
	g := newGoogleStub(t, makeTestFlightBody(t))
	for _, date := range []string{"2026-10-09", "2026-10-10"} {
		if err := askGoogle(context.Background(), g, date); err != nil {
			t.Fatalf("search %s: %v", date, err)
		}
	}
	if got := g.arrived.Load(); got != 2 {
		t.Fatalf("requests = %d, want 2", got)
	}
}

// A declined answer in a context with no memory marks nothing and breaks nothing
// (passes today and must keep passing).
func TestDeclineInAContextWithoutAMemoryMarksNothing(t *testing.T) {
	g := newGoogleStub(t, []byte(declinedStatusNineBody))
	ctx := context.Background()
	if err := askGoogle(ctx, g, "2026-10-09"); !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("err = %v, want rate limited", err)
	}
	if sctx.GoogleDeclined(ctx) {
		t.Fatal("a context with no memory reads as declined")
	}
}

// The first declined answer marks the command; the next search of the same
// command is not sent.
func TestDeclinedAnswerStopsTheNextSearchOfTheSameCommand(t *testing.T) {
	g := newGoogleStub(t, []byte(declinedStatusNineBody))
	command := sctx.WithGoogleDeclineMemory(context.Background())

	if err := askGoogle(command, g, "2026-10-09"); !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("first err = %v, want rate limited", err)
	}
	if !sctx.GoogleDeclined(command) {
		t.Fatal("the declined answer did not mark the command")
	}
	err := askGoogle(command, g, "2026-10-10")
	if !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("second err = %v, want rate limited without a request", err)
	}
	if got := g.arrived.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

// A command whose memory is marked sends nothing, and says why.
func TestMarkedCommandSendsNoGoogleRequest(t *testing.T) {
	g := newGoogleStub(t, makeTestFlightBody(t))
	command := sctx.WithGoogleDeclineMemory(context.Background())
	sctx.MarkGoogleDeclined(command)

	err := askGoogle(command, g, "2026-10-09")
	if !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("err = %v, want rate limited", err)
	}
	if got := g.arrived.Load(); got != 0 {
		t.Fatalf("requests = %d, want 0", got)
	}
}

// Another command is not affected by this one's decline (passes today).
func TestAnotherCommandStillAsksGoogle(t *testing.T) {
	g := newGoogleStub(t, makeTestFlightBody(t))
	declined := sctx.WithGoogleDeclineMemory(context.Background())
	sctx.MarkGoogleDeclined(declined)

	fresh := sctx.WithGoogleDeclineMemory(context.Background())
	if err := askGoogle(fresh, g, "2026-10-09"); err != nil {
		t.Fatalf("search: %v", err)
	}
	if got := g.arrived.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}
