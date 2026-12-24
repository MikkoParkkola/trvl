package batchexec

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// MIK-11488 part 1: what Google says on a refused page, and when to ask again.

func TestNamedRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Duration{
		"0":    0,
		"120":  2 * time.Minute,
		"2400": 40 * time.Minute,
		now.Add(50 * time.Minute).Format(http.TimeFormat): 50 * time.Minute,
		now.Add(-time.Minute).Format(http.TimeFormat):     0,
		"999999999999999":      googleNamedWaitMax, // saturates, never wraps small
		"99999999999999999999": googleNamedWaitMax,
	} {
		got, ok := namedRetryAfter(in, now)
		if !ok || got != want {
			t.Errorf("namedRetryAfter(%q) = %v, %v; want %v, true", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "-5", "soon", "99999999999999999999x", "12 s"} {
		if got, ok := namedRetryAfter(in, now); ok {
			t.Errorf("namedRetryAfter(%q) = %v, true; want no named wait", in, got)
		}
	}
}

// googleWaitServer answers the results page with a bot check carrying the
// given headers, and counts the pages.
func googleWaitServer(t *testing.T, headers map[string]string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != flightsPagePath {
			_, _ = w.Write([]byte("ok"))
			return
		}
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.Header().Set("Location", "/sgsync?continue=SECRET-QUERY")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func captureGoogleLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := googleLogger
	googleLogger = func() *slog.Logger {
		return slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	t.Cleanup(func() { googleLogger = prev })
	return &buf
}

// A wait Google names is honoured in full, past the old 15-minute cap, also
// by another client that reads the pause from disk; with no named wait the
// pause is trvl's default and says so.
func TestRefusedPageHonoursANamedWaitInFull(t *testing.T) {
	dir := t.TempDir()
	ts := googleWaitServer(t, map[string]string{"Retry-After": "2400"})
	c := NewTestClient(ts.URL)
	c.refusalDir = dir
	before := time.Now()
	_, _ = c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	until, named := c.FlightsPause(time.Now())
	if !named || until.Before(before.Add(39*time.Minute)) {
		t.Fatalf("pause until %v named %v; want Google's 40 minutes, named", until, named)
	}
	other := NewTestClient(ts.URL)
	other.refusalDir = dir
	if u, n := other.FlightsPause(time.Now()); !n || u.Before(before.Add(39*time.Minute)) {
		t.Fatalf("another client reads %v named %v; a named wait is not cut to 15 minutes", u, n)
	}

	plain := googleWaitServer(t, nil)
	d := NewTestClient(plain.URL)
	d.refusalDir = t.TempDir()
	_, _ = d.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	if u, n := d.FlightsPause(time.Now()); n || u.After(time.Now().Add(googleRefusalLong+time.Minute)) || u.IsZero() {
		t.Fatalf("no named wait: pause %v named %v; want trvl's default, not named", u, n)
	}
}

// The refusal log line names the wait and the response header names, never a
// header value or the redirect's query.
func TestRefusalLogNamesTheWaitAndHeaderNamesOnly(t *testing.T) {
	buf := captureGoogleLog(t)
	ts := googleWaitServer(t, map[string]string{"Retry-After": "120", "Set-Cookie": "NID=SECRET-COOKIE"})
	c := NewTestClient(ts.URL)
	c.refusalDir = t.TempDir()
	_, _ = c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	out := buf.String()
	for _, want := range []string{"google_refused", "named_wait=120", "Retry-After", "Set-Cookie", "Location"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	for _, secret := range []string{"SECRET-COOKIE", "SECRET-QUERY"} {
		if strings.Contains(out, secret) {
			t.Errorf("log holds a header value or query (%s):\n%s", secret, out)
		}
	}

	buf.Reset()
	plain := googleWaitServer(t, nil)
	d := NewTestClient(plain.URL)
	d.refusalDir = t.TempDir()
	_, _ = d.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	if !strings.Contains(buf.String(), "named_wait=none") {
		t.Errorf("a refusal with no wait must log named_wait=none:\n%s", buf.String())
	}
}

// A 429 on the results page pauses every Google call with its bounded wait,
// and the wait Google named still binds the Flights page in full.
func TestPage429NamedWaitBindsFlightsInFull(t *testing.T) {
	c := NewTestClient("http://127.0.0.1:1")
	c.refusalDir = t.TempDir()
	h := http.Header{}
	h.Set("Retry-After", "2400")
	before := time.Now()
	c.googleMu.Lock()
	c.armPageStop(keyGoogle, &http.Response{StatusCode: http.StatusTooManyRequests, Header: h}, nil)
	shared := c.refuseUntil
	c.googleMu.Unlock()
	if shared.After(before.Add(googleRefusalCap + time.Minute)) {
		t.Errorf("shared pause %v beyond its bound", shared)
	}
	if until, named := c.FlightsPause(time.Now()); !named || until.Before(before.Add(39*time.Minute)) {
		t.Fatalf("Flights pause %v named %v; want Google's 40 minutes, named", until, named)
	}
}

// A later refusal that names no wait (or a shorter one) never erases a longer
// wait Google named that is still in force.
func TestLaterRefusalKeepsALongerNamedWait(t *testing.T) {
	dir := t.TempDir()
	c := NewTestClient("http://127.0.0.1:1")
	c.refusalDir = dir
	refusal := func(retryAfter string) *http.Response {
		h := http.Header{}
		if retryAfter != "" {
			h.Set("Retry-After", retryAfter)
		}
		return &http.Response{StatusCode: http.StatusFound, Header: h}
	}
	before := time.Now()
	c.googleMu.Lock()
	c.armPageStop(keyFlights, refusal("2400"), nil)
	c.armPageStop(keyFlights, refusal(""), nil)
	c.armPageStop(keyFlights, refusal("60"), nil)
	c.googleMu.Unlock()
	other := NewTestClient("http://127.0.0.1:1")
	other.refusalDir = dir
	until, named := other.FlightsPause(time.Now())
	if !named || until.Before(before.Add(39*time.Minute)) {
		t.Fatalf("second client: pause %v named %v; want Google's 40 minutes, named", until, named)
	}
}

// An expired "named" note claims nothing: the pause on disk then counts as
// trvl's default and keeps the 15-minute bound.
func TestStaleNamedFileClaimsNothing(t *testing.T) {
	dir := t.TempDir()
	c := NewTestClient("http://127.0.0.1:1")
	c.refusalDir = dir
	long := time.Now().Add(3 * time.Hour)
	if err := c.writeRefusalDeadline(keyFlights, long); err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Minute)
	if err := os.WriteFile(filepath.Join(dir, googleFlightsPauseSourceFilename), []byte(expired.Format(time.RFC3339Nano)), 0o600); err != nil {
		t.Fatal(err)
	}
	until, named := c.FlightsPause(time.Now())
	if named || until.After(time.Now().Add(googleRefusalCap+time.Minute)) {
		t.Fatalf("pause %v named %v; an expired note must neither name the pause nor lift the cap", until, named)
	}
}

// An older trvl bounds the pause file to 15 minutes and writes the bound back;
// the wait Google named, kept beside it, still binds the new version's gate.
func TestNamedWaitSurvivesAnOlderVersionShorteningThePauseFile(t *testing.T) {
	dir := t.TempDir()
	c := NewTestClient("http://127.0.0.1:1")
	c.refusalDir = dir
	named := time.Now().Add(40 * time.Minute)
	if err := c.writeRefusalDeadline(keyFlights, time.Now().Add(15*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, googleFlightsPauseSourceFilename), []byte(named.Format(time.RFC3339Nano)), 0o600); err != nil {
		t.Fatal(err)
	}
	c.googleMu.Lock()
	gate := c.activeDeadline(keyFlights, time.Now())
	c.googleMu.Unlock()
	if !gate.Equal(named) {
		t.Fatalf("gate deadline %v, want Google's %v", gate, named)
	}
	if until, isNamed := c.FlightsPause(time.Now()); !isNamed || !until.Equal(named) {
		t.Fatalf("pause %v named %v; want Google's deadline, named", until, isNamed)
	}
}

// Every page logs the gap since the last page on this machine, the address
// family and the outcome; the first page has no gap.
func TestPageLogLineHasGapFamilyAndOutcome(t *testing.T) {
	buf := captureGoogleLog(t)
	ts, _ := pageServer(t, http.StatusOK, "", pageWithRows)
	dir := t.TempDir()
	c := NewTestClient(ts.URL)
	c.refusalDir = dir
	_, _ = c.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	first := buf.String()
	if !strings.Contains(first, "google_page") || !strings.Contains(first, "gap_s=none") || !strings.Contains(first, "ip=v4") || !strings.Contains(first, "outcome=results") {
		t.Fatalf("first page log:\n%s", first)
	}
	buf.Reset()
	other := NewTestClient(ts.URL)
	other.refusalDir = dir
	_, _ = other.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=x")
	if !strings.Contains(buf.String(), "gap_s=0") {
		t.Fatalf("a second page from another client must log its gap from the first:\n%s", buf.String())
	}
}
