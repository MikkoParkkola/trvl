package batchexec

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MIK-11488 part 1 and the part 3 measurement: what Google says when it
// refuses the Flights results page, and one log line per page.

// googleNamedWaitMax bounds a wait Google names on a refused results page.
// The wait is honoured in full; this bound only stops a value so large it
// would overflow, or a damaged file, from pausing Google pages for good.
const googleNamedWaitMax = 7 * 24 * time.Hour

// The Flights pause file keeps only its deadline, so an older trvl on the
// same machine still reads it. When Google named that deadline, the same
// deadline is written to this file beside it; it counts only while the two
// are equal, so a stale file can never claim a wait Google did not name.
const googleFlightsPauseSourceFilename = googleFlightsRefusalFilename + "-named"

// googleFlightsLastPageFilename holds the time of the last results page sent
// from this machine, for the gap in the page log line.
const googleFlightsLastPageFilename = "google-flights-last-page"

// googleLogger is the logger of the Google page lines; tests replace it.
var googleLogger = slog.Default

// namedRetryAfter reads a Retry-After value as the wait Google named:
// delta-seconds (digits only) or an HTTP date. ok means the value was valid;
// a valid 0 or a date already past is a named wait of 0, after which trvl's
// own default pause still applies. A value too large saturates at
// googleNamedWaitMax. Empty or malformed means no named wait.
func namedRetryAfter(value string, now time.Time) (time.Duration, bool) {
	v := strings.TrimSpace(value)
	if v == "" {
		return 0, false
	}
	if strings.IndexFunc(v, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
		secs, err := strconv.ParseInt(v, 10, 64)
		if err != nil || secs >= int64(googleNamedWaitMax/time.Second) {
			return googleNamedWaitMax, true // only an all-digits value overflows
		}
		return time.Duration(secs) * time.Second, true
	}
	when, err := http.ParseTime(v)
	if err != nil {
		return 0, false
	}
	if !when.After(now) {
		return 0, true
	}
	return min(when.Sub(now), googleNamedWaitMax), true
}

// FlightsPause reports until when the Google Flights results page is paused
// on this machine, and whether Google named that time (false: trvl's own
// default). The zero time means no pause.
func (c *Client) FlightsPause(now time.Time) (time.Time, bool) {
	c.googleMu.Lock()
	defer c.googleMu.Unlock()
	// Read-only: the page gate reads the shared Google pause and the Flights
	// one, so the later of the two is when a page can go out.
	until := c.peekDeadline(keyGoogle, now)
	if f := c.peekDeadline(keyFlights, now); f.After(until) {
		until = f
	}
	named := !until.IsZero() && until.Equal(c.namedFlightsDeadline(now))
	return until, named
}

// namedFlightsDeadline is the end of the wait Google named for the Flights
// page, while it is still ahead (zero otherwise): this process's own record
// first, then the file beside the pause. The file holds only a deadline
// Google named, so it binds even when an older trvl shortened the pause file;
// one implausibly far ahead (a damaged file) is ignored.
func (c *Client) namedFlightsDeadline(now time.Time) time.Time {
	valid := func(t time.Time) bool {
		return now.Before(t) && !t.After(now.Add(googleNamedWaitMax+time.Minute))
	}
	if valid(c.flightsNamedUntil) {
		return c.flightsNamedUntil
	}
	if c.refusalDir == "" {
		return time.Time{}
	}
	b, err := os.ReadFile(filepath.Join(c.refusalDir, googleFlightsPauseSourceFilename))
	if err != nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
	if err != nil || !valid(t) {
		return time.Time{}
	}
	return t
}

// peekDeadline is activeDeadline without writing anything: the deadline in
// force for key, bounded as activeDeadline bounds it, for display.
func (c *Client) peekDeadline(key refusalKey, now time.Time) time.Time {
	d := *c.deadlineField(key)
	if !now.Before(d) {
		d = time.Time{}
		if disk, ok := c.readRefusalDeadline(key); ok && now.Before(disk) {
			d = disk
			if limit := now.Add(googleRefusalCap); d.After(limit) {
				d = limit
			}
		}
	}
	if key == keyFlights {
		if n := c.namedFlightsDeadline(now); n.After(d) {
			d = n
		}
	}
	return d
}

// recordFlightsPauseSource notes that Google named the Flights pause ending
// at deadline, or, for trvl's default, removes any earlier note. A failed
// write only loses the label: the pause itself is in its own file.
func (c *Client) recordFlightsPauseSource(named bool, deadline time.Time) {
	c.flightsNamedUntil = time.Time{}
	if named {
		c.flightsNamedUntil = deadline
	}
	if c.refusalDir == "" {
		return
	}
	path := filepath.Join(c.refusalDir, googleFlightsPauseSourceFilename)
	if !named {
		_ = os.Remove(path)
		return
	}
	if err := os.WriteFile(path, []byte(deadline.Format(time.RFC3339Nano)), 0o600); err != nil {
		slog.Debug("google pause source persist", "error", err)
	}
}

// logPageRefusal writes the google_refused line: the status, Google's named
// wait in seconds ("none" when it named none), the pause armed, and the
// response header names, sorted and bounded. Never a header value, not even
// part of Location: values can carry cookies or the search.
func logPageRefusal(resp *http.Response, named time.Duration, ok bool, pause time.Duration) {
	wait := "none"
	if ok {
		wait = strconv.FormatInt(int64(named/time.Second), 10)
	}
	names := make([]string, 0, len(resp.Header))
	for k := range resp.Header {
		names = append(names, k)
	}
	sort.Strings(names)
	if len(names) > 40 {
		names = names[:40]
	}
	googleLogger().Warn("google_refused", "status", resp.StatusCode,
		"named_wait", wait, "header_names", strings.Join(names, ","), "cooldown_s", pause.Seconds())
}

// pageTrace records, for one results-page request, the address family of the
// connection it used ("v4", "v6", or "unknown" when it was not a TCP address;
// a proxy's address is the proxy's family) and when the request was written.
// A zero sent time means the request never went out.
type pageTrace struct {
	family string
	sent   time.Time
}

func withPageTrace(ctx context.Context, tr *pageTrace) context.Context {
	tr.family = "unknown"
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if a, ok := info.Conn.RemoteAddr().(*net.TCPAddr); ok {
				tr.family = "v6"
				if a.IP.To4() != nil {
					tr.family = "v4"
				}
			}
		},
		WroteRequest: func(httptrace.WroteRequestInfo) { tr.sent = time.Now() },
	})
}

// logPage writes the google_page line for one results page that went out:
// the seconds from the last page sent from this machine to this one ("none"
// for the first seen), the address family, and the outcome; then records
// this page's send time. A page that never went out logs nothing. A failed
// read or write only affects the gap shown, never the search. Two processes
// can race on the shared time; it is a measurement, not a gate.
func (c *Client) logPage(tr pageTrace, outcome string) {
	if tr.sent.IsZero() {
		return
	}
	now := tr.sent
	gap := "none"
	var last time.Time
	path := ""
	if c.refusalDir != "" {
		path = filepath.Join(c.refusalDir, googleFlightsLastPageFilename)
		if b, err := os.ReadFile(path); err == nil {
			if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b))); err == nil {
				last = t
			}
		}
	}
	if last.IsZero() {
		c.googleMu.Lock()
		last = c.lastPage
		c.googleMu.Unlock()
	}
	if !last.IsZero() && !now.Before(last) {
		gap = strconv.FormatInt(int64(now.Sub(last)/time.Second), 10)
	}
	googleLogger().Info("google_page", "gap_s", gap, "ip", tr.family, "outcome", outcome)
	c.googleMu.Lock()
	c.lastPage = now
	c.googleMu.Unlock()
	if path != "" {
		if err := os.MkdirAll(c.refusalDir, 0o700); err == nil {
			_ = os.WriteFile(path, []byte(now.Format(time.RFC3339Nano)), 0o600)
		}
	}
}

// pageOutcome names a page shape for the log line.
func pageOutcome(shape FlightsPageShape, err error) string {
	switch shape {
	case PageResults:
		return "results"
	case PageBotCheck:
		return "bot_check"
	case PageConsent:
		return "consent"
	case PageUnsupported:
		return "unsupported"
	case PageErrorResponse:
		return "error_response"
	case PageNoData:
		return "no_data"
	case PageHTTPStatus:
		return "http_status"
	}
	if err != nil {
		return "not_sent_or_failed"
	}
	return "unknown"
}
