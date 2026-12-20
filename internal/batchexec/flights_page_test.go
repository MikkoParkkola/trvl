package batchexec

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"golang.org/x/net/http2"
)

// Hand-made pages for each answer shape (MIK-11488). Pages captured from the
// feasibility run are added beside these once a real fetch is allowed.
const (
	pageWithRows = `<html><script>AF_initDataCallback({key: 'ds:0', hash: '1', data:[1], sideChannel: {}});</script>` +
		`<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[null,null,[[["row-a"],["row-b"]]],[[["row-c"]]],"a });" ], sideChannel: {}});</script></html>`
	pageEmptyResults = `<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[null,null,null,null], sideChannel: {}});</script>`
	pageErrorResp    = `<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[13,[["type.googleapis.com/travel.frontend.flights.ErrorResponse",[1]]]], sideChannel: {}});</script>`
	pageConsentForm  = `<html><form action="https://consent.google.com/save" method="POST"><input id="SOCS"></form></html>`
	pageOtherBlocks  = `<script>AF_initDataCallback({key: 'ds:0', hash: '1', data:[1], sideChannel: {}});</script>`
)

func TestClassifyFlightsPage(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		location string
		body     string
		want     FlightsPageShape
	}{
		{"rows", http.StatusOK, "", pageWithRows, PageResults},
		{"valid empty search", http.StatusOK, "", pageEmptyResults, PageResults},
		{"error response in ds:1", http.StatusOK, "", pageErrorResp, PageErrorResponse},
		{"consent served in place", http.StatusOK, "", pageConsentForm, PageConsent},
		{"page without ds:1", http.StatusOK, "", pageOtherBlocks, PageNoData},
		{"empty body", http.StatusOK, "", "", PageNoData},
		{"bot check redirect", http.StatusFound, "https://www.google.com/sgsync?continue=x", "", PageBotCheck},
		{"consent redirect", http.StatusFound, "https://consent.google.com/ml?continue=x", "", PageConsent},
		{"unsupported redirect", http.StatusFound, "https://www.google.com/travel/flights/unsupported", "", PageUnsupported},
		{"other redirect", http.StatusFound, "https://www.google.com/somewhere", "", PageHTTPStatus},
		{"server error", http.StatusInternalServerError, "", "", PageHTTPStatus},
		{"ds:1 key mentioned inside another block's data", http.StatusOK, "", `<script>AF_initDataCallback({key: 'ds:0', hash: '1', data:["key: 'ds:1', hash: '2', data:[null,null,null,null]"], sideChannel: {}});</script>`, PageNoData},
		{"results page with a consent.google.com link", http.StatusOK, "", pageWithRows + `<a href="https://consent.google.com/ml">privacy</a>`, PageResults},
		{"the word ErrorResponse inside a row", http.StatusOK, "", `<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[null,null,[[["ErrorResponse Airways"]]],null], sideChannel: {}});</script>`, PageResults},
		{"data value not ending the property", http.StatusOK, "", `<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[null,null,null,null] trailing});</script>`, PageNoData},
		{"consent heading served in place", http.StatusOK, "", `<html><div id="consentheading">x</div><input name="SOCS"></html>`, PageConsent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyFlightsPage(tc.status, tc.location, []byte(tc.body))
			if got.Shape != tc.want {
				t.Fatalf("shape = %d, want %d", got.Shape, tc.want)
			}
			if (got.Shape == PageResults) != (got.Data != nil) {
				t.Fatalf("Data set = %v for shape %d; only a results page carries data", got.Data != nil, got.Shape)
			}
		})
	}
}

// testdata/google_flights_page_ams_bcn.html is a real results page: one-way
// AMS-BCN on 2027-04-08 in EUR, fetched 2026-12-20 12:27:39Z through trvl's own
// client with the consent cookie (MIK-11488 feasibility check), then trimmed by
// a one-off script to its five AF_initDataCallback script blocks. It holds no
// cookie value and no personal token (searched after writing).
func TestRealResultsPageDecodes(t *testing.T) {
	body, err := os.ReadFile("testdata/google_flights_page_ams_bcn.html")
	if err != nil {
		t.Fatal(err)
	}
	page := classifyFlightsPage(http.StatusOK, "", body)
	if page.Shape != PageResults {
		t.Fatalf("shape = %d, want results", page.Shape)
	}
	rows, err := ExtractFlightData(page.Data)
	if err != nil || len(rows) < 12 {
		t.Fatalf("rows = %d, err = %v; want at least 12", len(rows), err)
	}
}

// The ds:1 rows land where ExtractFlightData reads the RPC's rows, so the
// existing row decoding applies unchanged. A "});" inside a string in the
// data must not cut the block short.
func TestResultsPageFeedsExtractFlightData(t *testing.T) {
	page := classifyFlightsPage(http.StatusOK, "", []byte(pageWithRows))
	rows, err := ExtractFlightData(page.Data)
	if err != nil {
		t.Fatalf("ExtractFlightData: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3 (two from [2], one from [3])", len(rows))
	}
}

// pageServer answers /travel/flights with the given status, Location and body,
// and every other path with 200 "ok". It counts page requests.
func pageServer(t *testing.T, status int, location, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var pages atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != flightsPagePath {
			_, _ = w.Write([]byte("ok"))
			return
		}
		pages.Add(1)
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts, &pages
}

// A bot check, a consent page or an ErrorResponse stops the search, arms the
// Flights cooldown, and the next page fetch goes nowhere. Hotels keep going.
func TestFetchFlightsPageRefusalStopsWithoutRetry(t *testing.T) {
	for _, tc := range []struct {
		name, location, body string
		status               int
		allGoogle            bool // a rate limit pauses every Google call, not only Flights
	}{
		{"bot check", "/sgsync?continue=x", "", http.StatusFound, false},
		{"consent redirect", "https://consent.google.com/ml", "", http.StatusFound, false},
		{"error response", "", pageErrorResp, http.StatusOK, false},
		{"HTTP 403", "", "", http.StatusForbidden, false},
		{"HTTP 429", "", "", http.StatusTooManyRequests, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, pages := pageServer(t, tc.status, tc.location, tc.body)
			c := NewTestClient(ts.URL)
			c.refusalDir = t.TempDir()
			ctx := context.Background()
			if _, err := c.FetchFlightsPage(ctx, FlightsPageURL+"?tfs=x"); err == nil {
				t.Fatal("first fetch succeeded, want a refusal")
			}
			if _, err := c.FetchFlightsPage(ctx, FlightsPageURL+"?tfs=x"); !errors.Is(err, ErrRefused) {
				t.Fatalf("second fetch err = %v, want ErrRefused (cooldown)", err)
			}
			if got := pages.Load(); got != 1 {
				t.Fatalf("page requests = %d, want 1: a refusal is never retried", got)
			}
			err := hotelsCall(c)
			if tc.allGoogle && !errors.Is(err, ErrRefused) {
				t.Fatalf("Hotels call after a 429: %v, want ErrRefused (all-Google pause)", err)
			}
			if !tc.allGoogle && err != nil {
				t.Fatalf("Hotels call after a page refusal: %v, want it sent", err)
			}
		})
	}
}

// Seat HIGH (MIK-11488): a refused page arms the Flights pause before the
// Google lock is let go. The seam holds the first fetch just after the lock
// is released; a second fetch, on its own goroutine, runs in that gap while
// the first waits on a channel. It must find the pause and send nothing.
// With the pause armed after the lock (the bug), the second sends a request.
func TestRefusedPageArmsThePauseBeforeTheLockIsLetGo(t *testing.T) {
	ts, pages := pageServer(t, http.StatusOK, "", pageErrorResp)
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	ctx := context.Background()
	var secondErr error
	pageFetchedHook = func() {
		pageFetchedHook = nil // the second fetch must not re-enter the seam
		done := make(chan error)
		go func() {
			_, err := c.FetchFlightsPage(ctx, FlightsPageURL+"?tfs=second")
			done <- err
		}()
		secondErr = <-done // the first fetch is held here until the second ends
	}
	t.Cleanup(func() { pageFetchedHook = nil })
	if _, err := c.FetchFlightsPage(ctx, FlightsPageURL+"?tfs=first"); !errors.Is(err, ErrFlightsPageRefused) {
		t.Fatalf("first fetch err = %v, want the refusal", err)
	}
	if !errors.Is(secondErr, ErrRefused) {
		t.Fatalf("second fetch err = %v, want ErrRefused: the pause must already be armed", secondErr)
	}
	if got := pages.Load(); got != 1 {
		t.Fatalf("page requests = %d, want 1: the second fetch went out in the gap", got)
	}
}

// A bot-check redirect whose body cannot be read still arms the pause: the
// redirect is told by its status and Location, not its body.
func TestBotCheckWithUnreadableBodyStillPauses(t *testing.T) {
	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		_, _ = buf.WriteString("HTTP/1.1 302 Found\r\nLocation: /sgsync?continue=x\r\nContent-Length: 100\r\n\r\nshort")
		_ = buf.Flush()
		_ = conn.Close()
	}))
	t.Cleanup(ts.Close)
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	ctx := context.Background()
	_, _ = c.FetchFlightsPage(ctx, FlightsPageURL+"?tfs=x")
	if _, err := c.FetchFlightsPage(ctx, FlightsPageURL+"?tfs=x"); !errors.Is(err, ErrRefused) {
		t.Fatalf("second fetch err = %v, want ErrRefused: the redirect must arm the pause", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("page requests = %d, want 1", got)
	}
}

// The stealth transport sends a single-attempt request at most once: when the
// HTTP/2 try fails after its bytes reached the server, there is no HTTP/1.1
// resend. A plain request keeps the fallback (lead ruling, MIK-11488).
func TestSingleAttemptRequestIsNotResentOverHTTP1(t *testing.T) {
	var h2Sends, h1Hits atomic.Int32
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 4096)
			if n, _ := conn.Read(buf); n > 0 {
				h2Sends.Add(1) // the request reached the server, then the line drops
			}
			_ = conn.Close()
		}
	}()
	h1 := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		h1Hits.Add(1)
	}))
	t.Cleanup(h1.Close)
	rt := &chromeRoundTripper{
		//lint:ignore SA1019 the same transport type ChromeHTTPClient builds
		h2: &http2.Transport{ //nolint:staticcheck // see ChromeHTTPClient
			DialTLSContext: func(ctx context.Context, _, _ string, _ *tls.Config) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
			},
		},
		h1: h1.Client().Transport.(*http.Transport),
	}
	send := func(ctx context.Context) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, h1.URL+flightsPagePath, nil)
		if resp, err := rt.RoundTrip(req); err == nil {
			_ = resp.Body.Close()
		}
	}
	send(withSingleAttempt(context.Background()))
	if s, h := h2Sends.Load(), h1Hits.Load(); s+h != 1 || h != 0 {
		t.Fatalf("single-attempt request: %d HTTP/2 sends, %d HTTP/1.1 sends; want exactly one, on HTTP/2", s, h)
	}
	send(context.Background())
	if h := h1Hits.Load(); h != 1 {
		t.Fatalf("plain request: %d HTTP/1.1 sends after the HTTP/2 failure, want the usual 1", h)
	}
}

// A redirect is reported, never followed: the bot check's own page is not
// fetched.
func TestFetchFlightsPageDoesNotFollowRedirect(t *testing.T) {
	ts, _ := pageServer(t, http.StatusFound, "/sgsync?continue=x", "")
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	page, _ := c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	if page.Shape != PageBotCheck || page.Status != http.StatusFound {
		t.Fatalf("page = %+v, want the 302 itself classified as the bot check", page)
	}
}

// The page request carries exactly one cookie header: trvl's fixed consent
// answer, shared with Google Hotels. Nothing from a browser, nothing else.
func TestFetchFlightsPageSendsOnlyTheConsentCookie(t *testing.T) {
	var got []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Values("Cookie")
		_, _ = w.Write([]byte(pageWithRows))
	}))
	t.Cleanup(ts.Close)
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	if _, err := c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x"); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(got) != 1 || got[0] != GoogleConsentCookie {
		t.Fatalf("Cookie headers = %q, want exactly [%q]", got, GoogleConsentCookie)
	}
}

// A page answer of 5xx costs exactly one request: the client's transient
// retry does not apply to the page, so a round trip stays within 3 requests
// (design seat round 2, HIGH). A 5xx is not a refusal, so no pause is armed.
func TestFetchFlightsPageServerErrorIsOneAttempt(t *testing.T) {
	ts, pages := pageServer(t, http.StatusServiceUnavailable, "", "")
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	page, err := c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	if err == nil || page.Shape != PageHTTPStatus {
		t.Fatalf("page = %+v, err = %v; want a failed page with its status", page, err)
	}
	if n := pages.Load(); n != 1 {
		t.Fatalf("page requests = %d, want 1 (no retry on the page)", n)
	}
	if _, err := c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=y"); errors.Is(err, ErrRefused) {
		t.Fatal("a 5xx armed the pause; it is not a refusal")
	}
}

func TestFetchFlightsPageReturnsRows(t *testing.T) {
	ts, _ := pageServer(t, http.StatusOK, "", pageWithRows)
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	page, err := c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	if err != nil || page.Shape != PageResults {
		t.Fatalf("page = %+v, err = %v; want results", page, err)
	}
}
