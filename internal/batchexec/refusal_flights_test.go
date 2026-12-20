package batchexec

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// MIK-11488 PR 2: a Google Flights refusal (wrb.fr 9 or 13 on HTTP 200, or
// HTTP 403) stops only Google Flights. Hotels and the city lookup keep going.
// A rate limit (HTTP 429 or a rate-limit object) still stops every Google call.

const wrbCode9 = ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[9]],[\"di\",39]]"

// splitGoogle answers Flights paths with the given status, header and body,
// and every other path with 200 "ok". It counts requests per side.
type splitGoogle struct {
	flights, other atomic.Int32
	status         int
	retryAfter     string
	body           string
}

func (s *splitGoogle) start(t *testing.T) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "FlightsFrontendService") {
			s.flights.Add(1)
			if s.retryAfter != "" {
				w.Header().Set("Retry-After", s.retryAfter)
			}
			w.WriteHeader(s.status)
			_, _ = w.Write([]byte(s.body))
			return
		}
		s.other.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(ts.Close)
	return ts
}

func flightsCall(c *Client) error {
	_, _, err := c.PostForm(context.Background(), FlightsURL, "f.req=x")
	return err
}

func hotelsCall(c *Client) error {
	_, _, err := c.PostForm(context.Background(), HotelsURL, "f.req=h")
	return err
}

// T1-T3: each observed Flights refusal stops the next Flights call without a
// dial, and a Hotels call on the same client still goes out.
func TestFlightsRefusalStopsFlightsOnly(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"status 13", http.StatusOK, wrbCode13},
		{"status 9", http.StatusOK, wrbCode9},
		{"HTTP 403", http.StatusForbidden, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &splitGoogle{status: tc.status, body: tc.body}
			c := NewTestClient(g.start(t).URL)
			c.refusalDir = t.TempDir()
			if err := flightsCall(c); err != nil {
				t.Fatalf("first Flights call: %v", err)
			}
			if err := flightsCall(c); !errors.Is(err, ErrRefused) {
				t.Fatalf("second Flights call err = %v, want ErrRefused", err)
			}
			if got := g.flights.Load(); got != 1 {
				t.Fatalf("Flights requests = %d, want 1", got)
			}
			if err := hotelsCall(c); err != nil {
				t.Fatalf("Hotels call after a Flights refusal: %v, want it sent", err)
			}
			if got := g.other.Load(); got != 1 {
				t.Fatalf("Hotels requests = %d, want 1", got)
			}
		})
	}
}

// T4: across processes (two clients, one directory) a Flights refusal stops the
// other client's Flights call and leaves its Hotels call alone.
func TestFlightsRefusalSharedAcrossClientsHotelsUnaffected(t *testing.T) {
	g := &splitGoogle{status: http.StatusOK, body: wrbCode13}
	url := g.start(t).URL
	dir := t.TempDir()
	a, b := NewTestClient(url), NewTestClient(url)
	a.refusalDir, b.refusalDir = dir, dir
	if err := flightsCall(a); err != nil {
		t.Fatalf("client A: %v", err)
	}
	if err := flightsCall(b); !errors.Is(err, ErrRefused) {
		t.Fatalf("client B Flights err = %v, want ErrRefused", err)
	}
	if err := hotelsCall(b); err != nil {
		t.Fatalf("client B Hotels: %v, want it sent", err)
	}
	if g.flights.Load() != 1 || g.other.Load() != 1 {
		t.Fatalf("requests: Flights %d, other %d; want 1 and 1", g.flights.Load(), g.other.Load())
	}
	// An RPC refusal is kept in the RPC key's own file (MIK-11488), so the
	// results page, which reads only the page key, is not paused by it.
	if _, err := os.Stat(filepath.Join(dir, "google-flights-rpc-refusal")); err != nil {
		t.Fatalf("Flights RPC deadline file: %v", err)
	}
}

// T5, T6, T15 (controls): a rate limit stops every Google call, a Hotels
// refusal stops Flights too, and a Flights 429 carrying a 13 row is a rate
// limit, not a Flights-only refusal.
func TestRateLimitAndHotelsRefusalStillStopEveryGoogleCall(t *testing.T) {
	t.Run("Flights 429 with a 13 row", func(t *testing.T) {
		g := &splitGoogle{status: http.StatusTooManyRequests, body: wrbCode13}
		c := NewTestClient(g.start(t).URL)
		c.refusalDir = t.TempDir()
		_ = flightsCall(c)
		if err := hotelsCall(c); !errors.Is(err, ErrRefused) {
			t.Fatalf("Hotels after a Flights 429: err = %v, want ErrRefused", err)
		}
	})
	t.Run("Hotels 13", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(wrbCode13))
		}))
		t.Cleanup(ts.Close)
		c := NewTestClient(ts.URL)
		c.refusalDir = t.TempDir()
		_ = hotelsCall(c)
		if err := hotelsCall(c); !errors.Is(err, ErrRefused) {
			t.Fatalf("second Hotels call: err = %v, want ErrRefused", err)
		}
		if err := flightsCall(c); !errors.Is(err, ErrRefused) {
			t.Fatalf("Flights after a Hotels refusal: err = %v, want ErrRefused", err)
		}
	})
}

// T16 (control): a 503 carrying a 13 row is still retried and arms nothing.
func TestFlights503WithCode13RowStillRetries(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(wrbCode13))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("recovered"))
	}))
	t.Cleanup(ts.Close)
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	if err := flightsCall(c); err != nil {
		t.Fatalf("Flights after one 503: %v", err)
	}
	if err := flightsCall(c); err != nil || hits.Load() != 3 {
		t.Fatalf("next Flights call: err %v, requests %d; want nil and 3", err, hits.Load())
	}
}

// T8 (control): after the window the first Flights call is sent; an answer
// with flights arms nothing, so the call after it is sent too.
func TestFlightsRecoveryAfterTheWindow(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(wrbCode13))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("served"))
	}))
	t.Cleanup(ts.Close)
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	_ = flightsCall(c)
	time.Sleep(1100 * time.Millisecond)
	for i := range 2 {
		if err := flightsCall(c); err != nil {
			t.Fatalf("Flights call %d after the window: %v", i+1, err)
		}
	}
	if got := hits.Load(); got != 3 {
		t.Fatalf("Flights requests = %d, want 3", got)
	}
}

// T12: Flights calls wait for the later of the two deadlines; Hotels calls see
// only the general one. Deadlines are preset in the shared files, so no
// sleeping; the retry clock in the skip error shows which deadline held.
func TestFlightsAndGeneralDeadlinesTakeTheLater(t *testing.T) {
	now := time.Now().UTC()
	short, long := now.Add(5*time.Minute), now.Add(10*time.Minute)
	for _, tc := range []struct {
		name             string
		general, flights time.Time // zero = no file
		hotelsClock      string    // "" = Hotels call is sent
		flightsClock     string
	}{
		{"Flights only", time.Time{}, long, "", clock(long)},
		{"Flights later", short, long, clock(short), clock(long)},
		{"general later", long, short, clock(long), clock(long)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &splitGoogle{status: http.StatusOK, body: "served"}
			c := NewTestClient(g.start(t).URL)
			c.refusalDir = t.TempDir()
			preset(t, c.refusalDir, googleRefusalFilename, tc.general)
			preset(t, c.refusalDir, "google-flights-refusal", tc.flights)
			checkSkip(t, "Hotels", hotelsCall(c), tc.hotelsClock)
			checkSkip(t, "Flights", flightsCall(c), tc.flightsClock)
		})
	}
}

func clock(d time.Time) string { return "retry after " + d.Format("15:04:05 MST") }

func preset(t *testing.T, dir, name string, until time.Time) {
	t.Helper()
	if until.IsZero() {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(until.Format(time.RFC3339Nano)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkSkip(t *testing.T, who string, err error, wantClock string) {
	t.Helper()
	switch {
	case wantClock == "" && err != nil:
		t.Fatalf("%s call: err = %v, want it sent", who, err)
	case wantClock != "" && (!errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), wantClock)):
		t.Fatalf("%s call: err = %v, want ErrRefused with %q", who, err, wantClock)
	}
}

// Caller families on the one dial path. After a Flights refusal: explore
// (a Flights endpoint) is skipped; Google Maps (destinations), the city lookup
// and Hotels are sent. After a rate limit: all of them are skipped, as before.
func TestCallerFamiliesAfterFlightsRefusalAndRateLimit(t *testing.T) {
	const maps = "https://www.google.com/maps/search/cafe+near+HEL"
	const city = "https://www.google.com/_/FlightsFrontendUi/data/batchexecute?rpcids=H028ib"
	get := func(c *Client, u string) error { _, _, err := c.Get(context.Background(), u); return err }

	g := &splitGoogle{status: http.StatusOK, body: wrbCode13}
	c := NewTestClient(g.start(t).URL)
	c.refusalDir = t.TempDir()
	_ = flightsCall(c)
	if _, _, err := c.PostForm(context.Background(), ExploreURL, "f.req=e"); !errors.Is(err, ErrRefused) {
		t.Errorf("explore after a Flights refusal: err = %v, want ErrRefused", err)
	}
	for name, u := range map[string]string{"maps": maps, "city lookup": city} {
		if err := get(c, u); err != nil {
			t.Errorf("%s after a Flights refusal: err = %v, want it sent", name, err)
		}
	}

	r := &splitGoogle{status: http.StatusTooManyRequests}
	rc := NewTestClient(r.start(t).URL)
	rc.refusalDir = t.TempDir()
	_ = flightsCall(rc)
	for name, u := range map[string]string{"maps": maps, "city lookup": city, "explore": ExploreURL} {
		if err := get(rc, u); !errors.Is(err, ErrRefused) {
			t.Errorf("%s after a rate limit: err = %v, want ErrRefused", name, err)
		}
	}
}

// A Flights 403 that carries a rate-limit object is a rate limit: Hotels stop.
func TestFlights403WithRateLimitObjectStopsEveryGoogleCall(t *testing.T) {
	const obj = ")]}'\n\n[[\"wrb.fr\",\"rpc\",\"{\\\"error\\\":{\\\"code\\\":429,\\\"status\\\":\\\"RESOURCE_EXHAUSTED\\\"}}\",null,null,null]]"
	g := &splitGoogle{status: http.StatusForbidden, body: obj}
	c := NewTestClient(g.start(t).URL)
	c.refusalDir = t.TempDir()
	_ = flightsCall(c)
	if err := hotelsCall(c); !errors.Is(err, ErrRefused) {
		t.Fatalf("Hotels after a Flights 403 rate limit: err = %v, want ErrRefused", err)
	}
}

// A Flights 403 whose body cannot be read arms the Flights deadline at once:
// no retry, and Hotels still go out.
func TestFlights403UnreadableBodyArmsWithoutRetry(t *testing.T) {
	var flights atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "FlightsFrontendService") {
			_, _ = w.Write([]byte("ok"))
			return
		}
		flights.Add(1)
		w.Header().Set("Content-Length", "100") // promise more than is sent
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("x"))
	}))
	t.Cleanup(ts.Close)
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	_ = flightsCall(c)
	if err := flightsCall(c); !errors.Is(err, ErrRefused) || flights.Load() != 1 {
		t.Fatalf("after an unreadable 403: err = %v, Flights requests %d; want ErrRefused and 1", err, flights.Load())
	}
	if err := hotelsCall(c); err != nil {
		t.Fatalf("Hotels after an unreadable Flights 403: %v, want it sent", err)
	}
}
