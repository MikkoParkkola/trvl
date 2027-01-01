package flights

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// MIK-11547: a search that comes too soon after another Google page waits,
// and one that cannot wait says so.

// spacedGoogle is a Google stand-in whose client keeps pages a set time apart.
type spacedGoogle struct {
	client *batchexec.Client
	pages  chan string // one entry per page asked
}

func newHourApart(t *testing.T) *spacedGoogle { return newSpaced(t, time.Hour) }

func newSpaced(t *testing.T, gap time.Duration) *spacedGoogle {
	t.Helper()
	g, page := &spacedGoogle{pages: make(chan string, 16)}, oneWayPage(t)
	stand := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/flights") {
			g.pages <- r.URL.RawQuery
		}
		_, _ = w.Write(page)
	}))
	t.Cleanup(stand.Close)
	g.client = batchexec.NewTestClientSpaced(stand.URL, t.TempDir(), gap)
	return g
}

// ask runs one user action's search for day.
func (g *spacedGoogle) ask(t *testing.T, day, back string) *models.FlightSearchResult {
	t.Helper()
	action := WithGoogleGrant(t.Context())
	res, _ := SearchFlightsWithClient(action, g.client, "HEL", "NRT", day, SearchOptions{ReturnDate: back, NoHacks: true})
	return res
}

func TestASearchTooSoonSaysWhenGoogleCanBeAsked(t *testing.T) {
	for back, row := range map[string]string{
		"":           "google_flights",
		"2026-06-22": "native_roundtrip:google_flights",
	} {
		t.Run(row, func(t *testing.T) {
			g := newHourApart(t)
			g.ask(t, "2026-06-15", back)
			began := time.Now()
			res := g.ask(t, "2026-06-16", back)
			if took := time.Since(began); took > 5*time.Second {
				t.Errorf("the second search took %v; it could not wait an hour, so it should not wait at all", took)
			}
			if n := len(g.pages); n != 1 {
				t.Fatalf("%d Google pages sent, want 1", n)
			}
			var st models.ProviderStatus
			for _, s := range res.ProviderStatuses {
				if s.ID == row {
					st = s
				}
			}
			if st.Status != models.StatusSkipped || !strings.Contains(st.Error, "not asked: another Google Flights search ran") {
				t.Errorf("row %+v; want skipped, naming the other search", st)
			}
			if at, err := time.Parse(time.RFC3339, st.RetryAfter); err != nil || time.Until(at) < 55*time.Minute {
				t.Errorf("retry_after %q (%v), want the end of the gap", st.RetryAfter, err)
			}
			if !strings.Contains(st.FixHint, "/travel/flights?") {
				t.Errorf("fix hint %q lacks the page link", st.FixHint)
			}
		})
	}
}

// When Google comes too soon and no other source can serve the search, the
// error keeps the reason, and a live probe reads it as a pause, not a fault.
func TestNoSourceAskedKeepsTheReason(t *testing.T) {
	g := newHourApart(t)
	g.ask(t, "2026-06-15", "")
	res, err := SearchFlightsWithClient(WithGoogleGrant(t.Context()), g.client, "HEL", "NRT", "2026-06-16", SearchOptions{NoHacks: true})
	if !errors.Is(err, errNoSourceAsked) || !strings.Contains(err.Error(), "another Google Flights search ran") {
		t.Fatalf("err = %v, want no source asked, naming the other search", err)
	}
	if res == nil || res.Error != err.Error() {
		t.Errorf("result %+v does not carry the error %q", res, err)
	}
	if !testutil.IsTransientProbeErr(err) {
		t.Errorf("a live probe reads %q as a provider fault", err)
	}
}

func TestAnAirportListTooSoonSaysSo(t *testing.T) {
	g := newHourApart(t)
	t.Cleanup(SetListPageClientForTest(g.client))
	g.ask(t, "2026-06-15", "")
	notes := make(chan string, 8)
	pair := func(ctx context.Context, from, to, day string, _ SearchOptions) (*models.FlightSearchResult, error) {
		if _, onList, err := listPageFor(ctx, from, to, day, ""); onList && pageNotSent(err) {
			notes <- googleSkipNote(ctx, err)
		}
		return &models.FlightSearchResult{Success: true}, nil
	}
	_, _ = SearchAirportList(WithGoogleGrant(t.Context()), []string{"HEL", "TKU"}, []string{"NRT"}, "2026-06-16", SearchOptions{SearchOverride: pair})
	if len(g.pages) != 1 || len(notes) != 2 {
		t.Fatalf("%d pages and %d notes, want 1 page and a note for each pair", len(g.pages), len(notes))
	}
	if said := <-notes; !strings.Contains(said, "another Google Flights search ran") {
		t.Fatalf("note %q does not name the other search", said)
	}
}

// A per-provider timeout bounds Google's page, not the wait for its turn; a
// wait the search has no time for adds nothing.
func TestAProviderTimeoutDoesNotCountTheWait(t *testing.T) {
	g := newHourApart(t)
	left := func(ctx context.Context, client *batchexec.Client) time.Duration {
		paged, cancel := googlePageCtx(ctx, client, 10*time.Second)
		defer cancel()
		end, _ := paged.Deadline()
		// The last moment the page may go out leaves it the 10 s asked for.
		if after := end.Sub(pageWaitUntil(paged)); after < 10*time.Second {
			t.Errorf("a page may go out %v before its search gives up, want 10 s", after)
		}
		return time.Until(end).Round(time.Second)
	}
	soon := newSpaced(t, 20*time.Second)
	if got := left(t.Context(), soon.client); got != 10*time.Second {
		t.Errorf("no page before this one: %v, want the 10 s asked for", got)
	}
	soon.ask(t, "2026-06-15", "")
	if got := left(t.Context(), soon.client); got < 28*time.Second || got > 30*time.Second {
		t.Errorf("a turn 20 s away: %v, want the wait and then 10 s", got)
	}
	g.ask(t, "2026-06-15", "")
	if got := left(t.Context(), g.client); got != 10*time.Second {
		t.Errorf("a turn an hour away: %v, want 10 s and no wait", got)
	}
}

// MIK-11661: the other sources are asked after Google, so a page that hangs
// leaves them time, and its turn may still be waited for as long as before.
func TestAHangingGooglePageLeavesTimeForTheOthers(t *testing.T) {
	for has, google := range map[time.Duration]time.Duration{
		15 * time.Second: 10 * time.Second,
		55 * time.Second: 45 * time.Second,
	} {
		ctx, cancel := context.WithTimeout(t.Context(), has)
		paged, stop := googlePageCtx(ctx, nil, 0)
		end, _ := paged.Deadline()
		if got := time.Until(end); (got - google).Abs() > time.Second {
			t.Errorf("a search of %v gives Google %v, want about %v", has, got, google)
		}
		if d := pageWaitUntil(paged).Sub(pageWaitUntil(ctx)).Abs(); d > time.Second {
			t.Errorf("a search of %v: the wait for a turn moved by %v", has, d)
		}
		stop()
		cancel()
	}
}

// Two callers with 40 s that ask Google at about the same time share one run,
// though the wait they allow uses up all the time they have.
func TestCallersWithAboutTheSameTimeShareOneRun(t *testing.T) {
	began, finish := make(chan struct{}, 2), make(chan struct{})
	ask := func() {
		ctx, cancel := context.WithTimeout(WithGoogleGrant(t.Context()), 40*time.Second)
		defer cancel()
		_, _ = doFlightSearchSingleflight(ctx, "about the same time", func(context.Context) (*models.FlightSearchResult, error) {
			began <- struct{}{}
			<-finish
			return &models.FlightSearchResult{}, nil
		})
	}
	var both sync.WaitGroup
	both.Go(ask)
	<-began
	both.Go(ask)
	select {
	case <-began:
		t.Error("the second caller started a run of its own")
	case <-time.After(200 * time.Millisecond):
	}
	close(finish)
	both.Wait()
}

// The wait is added to the search's time, never taken from the other sources,
// and never outlasts the caller.
func TestTheWaitIsAddedToTheSearchTime(t *testing.T) {
	const base, gap = sharedFlightSearchTimeout, batchexec.GooglePageGap
	for name, tc := range map[string]struct {
		granted bool
		caller  time.Duration // 0: no deadline
		want    time.Duration
	}{
		"asks Google":           {true, 0, base + gap},
		"does not ask Google":   {false, 0, base},
		"an MCP call of 60 s":   {true, time.Minute, base + gap},
		"a caller with 40 s":    {true, 40 * time.Second, 40 * time.Second},
		"a caller with 15 s":    {true, 15 * time.Second, 15 * time.Second},
		"short, not for Google": {false, 40 * time.Second, base},
	} {
		ctx, cancel := t.Context(), context.CancelFunc(func() {})
		if tc.granted {
			ctx = WithGoogleGrant(ctx)
		}
		if tc.caller > 0 {
			ctx, cancel = context.WithTimeout(ctx, tc.caller)
		}
		var got time.Duration
		_, _ = doFlightSearchSingleflight(ctx, "gap test "+name, func(shared context.Context) (*models.FlightSearchResult, error) {
			end, _ := shared.Deadline()
			got = time.Until(end)
			return &models.FlightSearchResult{}, nil
		})
		cancel()
		if (tc.want - got).Abs() > time.Second {
			t.Errorf("%s: the search has %v, want about %v", name, got, tc.want)
		}
	}
}
