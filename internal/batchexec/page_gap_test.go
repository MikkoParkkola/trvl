package batchexec

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// MIK-11547: results pages leave trvl at least GooglePageGap apart, across
// every process on the machine. Each test runs on a fake clock.

// sentPages answers every request in memory and records when it was sent.
type sentPages struct {
	mu   sync.Mutex
	at   []time.Time
	body string
	err  error
}

func (s *sentPages) RoundTrip(req *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.at = append(s.at, time.Now())
	s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(s.body)), Request: req}, nil
}

func (s *sentPages) times() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Time(nil), s.at...)
}

// process is one trvl process on the machine whose shared folder is dir.
func process(dir string, wire http.RoundTripper) *Client {
	c := NewTestClientIn("http://unused", dir)
	c.http = &http.Client{Transport: wire}
	c.pageGap = GooglePageGap
	return c
}

const gapPage = FlightsPageURL + "?tfs=x"

func TestPagesOfSeparateProcessesAreSpaced(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		wire := &sentPages{body: pageWithRows}
		var waits []time.Duration
		ctx := WithPageWaitNotice(t.Context(), func(d time.Duration) { waits = append(waits, d) })
		if _, err := process(dir, wire).FetchFlightsPage(ctx, gapPage); err != nil {
			t.Fatal(err)
		}
		if len(waits) != 0 {
			t.Fatalf("the first page announced a wait: %v", waits)
		}
		time.Sleep(7 * time.Second)
		if _, err := process(dir, wire).FetchFlightsPage(ctx, gapPage); err != nil {
			t.Fatal(err)
		}
		at := wire.times()
		if len(at) != 2 || at[1].Sub(at[0]) != GooglePageGap {
			t.Fatalf("pages sent at %v, want two exactly %v apart", at, GooglePageGap)
		}
		if len(waits) != 1 || waits[0] != 18*time.Second {
			t.Fatalf("announced waits %v, want one of 18 s", waits)
		}
		time.Sleep(time.Minute)
		before := time.Now()
		if _, err := process(dir, wire).FetchFlightsPage(ctx, gapPage); err != nil || time.Since(before) != 0 {
			t.Fatalf("a page after the gap waited %v (err %v), want none", time.Since(before), err)
		}
	})
}

// Several searches waiting at once still go out one gap apart.
func TestSearchesWaitingTogetherGoOutOneByOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wire := &sentPages{body: pageWithRows}
		c := process("", wire)
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if _, err := c.FetchFlightsPage(t.Context(), gapPage); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		at := wire.times()
		if len(at) != 4 {
			t.Fatalf("%d pages sent, want 4", len(at))
		}
		for i := 1; i < len(at); i++ {
			if gap := at[i].Sub(at[i-1]); gap < GooglePageGap {
				t.Errorf("page %d went out %v after the one before, want at least %v", i+1, gap, GooglePageGap)
			}
		}
	})
}

// A search that cannot wait long enough sends nothing, returns at once, and
// leaves the turn to the next search.
func TestAWaitPastTheLimitIsNotAsked(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		wire := &sentPages{body: pageWithRows}
		start := time.Now()
		if _, err := process(dir, wire).FetchFlightsPage(t.Context(), gapPage); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		short, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		for name, ctx := range map[string]context.Context{
			"wait limit": WithPageWaitLimit(t.Context(), time.Now().Add(10*time.Second)),
			"deadline":   short,
		} {
			before := time.Now()
			_, err := process(dir, wire).FetchFlightsPage(ctx, gapPage)
			var soon *PageTooSoonError
			if !errors.As(err, &soon) {
				t.Fatalf("%s: err = %v, want PageTooSoonError", name, err)
			}
			if !soon.Next.Equal(start.Add(GooglePageGap)) || !strings.Contains(err.Error(), "5 s ago") {
				t.Errorf("%s: next %v, text %q; want %v and the age 5 s", name, soon.Next, err, start.Add(GooglePageGap))
			}
			if d := time.Since(before); d != 0 {
				t.Errorf("%s: returned after %v, want at once", name, d)
			}
		}
		if _, err := process(dir, wire).FetchFlightsPage(t.Context(), gapPage); err != nil {
			t.Fatal(err)
		}
		if at := wire.times(); len(at) != 2 || at[1].Sub(at[0]) != GooglePageGap {
			t.Fatalf("pages sent at %v; a search that was not asked must not push the next one back", at)
		}
	})
}

// Nobody holds the machine-wide lock while waiting: another Google call goes
// straight through.
func TestTheWaitDoesNotHoldTheLock(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		wire := &sentPages{body: pageWithRows}
		c := process(dir, wire)
		if _, err := c.FetchFlightsPage(t.Context(), gapPage); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = c.FetchFlightsPage(t.Context(), gapPage)
		}()
		time.Sleep(time.Second) // the second page is waiting now
		before := time.Now()
		if _, _, err := process(dir, wire).Get(t.Context(), "https://www.google.com/travel/hotels"); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(before); d > time.Second {
			t.Errorf("a hotel call waited %v behind a waiting page", d)
		}
		<-done
	})
}

// After the wait the pause and the kept answers are checked again.
func TestTheWaitEndsWithAFreshCheck(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		wire := &sentPages{body: pageWithRows}
		if _, err := process(dir, wire).FetchFlightsPage(t.Context(), gapPage); err != nil {
			t.Fatal(err)
		}
		keptAt := time.Now().Add(3 * time.Second)
		ctx := WithPageAdmission(t.Context(), PageAdmission{Held: func() bool { return time.Now().After(keptAt) }})
		if _, err := process(dir, wire).FetchFlightsPage(ctx, gapPage); !errors.Is(err, ErrPageHeld) {
			t.Fatalf("err = %v, want ErrPageHeld for an answer kept during the wait", err)
		}
		// That took no turn, so the next page goes out at once; the one after
		// it waits, and Google's refusal during the wait stops it.
		if _, err := process(dir, wire).FetchFlightsPage(t.Context(), gapPage); err != nil {
			t.Fatal(err)
		}
		go func() { time.Sleep(3 * time.Second); process(dir, wire).armRefusal(keyFlights, time.Hour) }()
		if _, err := process(dir, wire).FetchFlightsPage(t.Context(), gapPage); !errors.Is(err, ErrRefused) {
			t.Fatalf("err = %v, want ErrRefused for a pause armed during the wait", err)
		}
		if n := len(wire.times()); n != 2 {
			t.Fatalf("%d pages sent, want 2", n)
		}
	})
}

// A request that failed may have reached Google, so it counts as sent.
func TestAFailedPageCountsForTheGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wire := &sentPages{err: errors.New("connection reset")}
		c := process("", wire)
		_, _ = c.FetchFlightsPage(t.Context(), gapPage)
		_, _ = c.FetchFlightsPage(t.Context(), gapPage)
		if at := wire.times(); len(at) != 2 || at[1].Sub(at[0]) < GooglePageGap {
			t.Fatalf("pages sent at %v, want two at least %v apart", at, GooglePageGap)
		}
	})
}

// slowToConnect takes eight seconds to get a connection, then answers.
type slowToConnect struct{ sentPages }

func (s *slowToConnect) RoundTrip(req *http.Request) (*http.Response, error) {
	time.Sleep(8 * time.Second)
	near, far := net.Pipe()
	defer func() { _, _ = near.Close(), far.Close() }()
	httptrace.ContextClientTrace(req.Context()).GotConn(httptrace.GotConnInfo{Conn: near})
	return s.sentPages.RoundTrip(req)
}

// The gap runs from the send, so a slow connection does not shorten it.
func TestTheGapRunsFromTheSend(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		wire := &slowToConnect{sentPages{body: pageWithRows}}
		if _, err := process(dir, wire).FetchFlightsPage(t.Context(), gapPage); err != nil {
			t.Fatal(err)
		}
		if got := process(dir, wire).PageWait(time.Now()); got != GooglePageGap {
			t.Fatalf("right after the send the next page waits %v, want the whole %v", got, GooglePageGap)
		}
	})
}

func TestTheWaitEndsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		wire := &sentPages{body: pageWithRows}
		c := process("", wire)
		_, _ = c.FetchFlightsPage(t.Context(), gapPage)
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(2*time.Second, cancel)
		before := time.Now()
		if _, err := c.FetchFlightsPage(ctx, gapPage); !errors.Is(err, context.Canceled) || time.Since(before) != 2*time.Second {
			t.Fatalf("err %v after %v, want context canceled after 2 s", err, time.Since(before))
		}
	})
}

// A damaged record, or one ahead of the clock, never holds a search up.
func TestAnUnusableLastPageTimeDoesNotWait(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		for _, text := range []string{"garbage", time.Now().Add(time.Hour).Format(time.RFC3339Nano)} {
			if err := os.WriteFile(filepath.Join(dir, googleFlightsLastPageFilename), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			before := time.Now()
			if _, err := process(dir, &sentPages{body: pageWithRows}).FetchFlightsPage(t.Context(), gapPage); err != nil || time.Since(before) != 0 {
				t.Errorf("record %q: waited %v, err %v; want no wait", text, time.Since(before), err)
			}
		}
	})
}

func TestTheRealClientSpacesItsPages(t *testing.T) {
	if got := NewClient().pageGap; got != GooglePageGap {
		t.Fatalf("NewClient's page gap is %v, want %v", got, GooglePageGap)
	}
}
