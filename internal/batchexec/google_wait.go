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
// same machine still reads it. Whether Google named that deadline is kept in
// this file beside it ("named" or "default").
const googleFlightsPauseSourceFilename = googleFlightsRefusalFilename + "-source"

// googleFlightsLastPageFilename holds the time of the last results page sent
// from this machine, for the gap in the page log line.
const googleFlightsLastPageFilename = "google-flights-last-page"

// googleLogger is the logger of the Google page lines; tests replace it.
var googleLogger = slog.Default

// namedRetryAfter reads a Retry-After value as a wait Google named:
// delta-seconds or an HTTP date in the future. A value too large saturates
// at googleNamedWaitMax; empty, zero, past or unreadable means no named wait.
func namedRetryAfter(value string, now time.Time) (time.Duration, bool) {
	v := strings.TrimSpace(value)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil || isOverflow(err) {
		if err != nil || secs >= int64(googleNamedWaitMax/time.Second) {
			return googleNamedWaitMax, true
		}
		if secs <= 0 {
			return 0, false
		}
		return time.Duration(secs) * time.Second, true
	}
	when, err := http.ParseTime(v)
	if err != nil || !when.After(now) {
		return 0, false
	}
	return min(when.Sub(now), googleNamedWaitMax), true
}

func isOverflow(err error) bool {
	ne, ok := err.(*strconv.NumError)
	return ok && ne.Err == strconv.ErrRange && !strings.HasPrefix(ne.Num, "-")
}

// FlightsPause reports until when the Google Flights results page is paused
// on this machine, and whether Google named that time (false: trvl's own
// default). The zero time means no pause.
func (c *Client) FlightsPause(now time.Time) (time.Time, bool) {
	c.googleMu.Lock()
	until := c.activeDeadline(keyFlights, now)
	named := !until.IsZero() && c.flightsPauseNamed()
	c.googleMu.Unlock()
	return until, named
}

// flightsPauseNamed reads whether the current Flights pause was named by
// Google: this process's own record first, then the file beside the pause.
func (c *Client) flightsPauseNamed() bool {
	if c.flightsNamed {
		return true
	}
	if c.refusalDir == "" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(c.refusalDir, googleFlightsPauseSourceFilename))
	return err == nil && strings.TrimSpace(string(b)) == "named"
}

// recordFlightsPauseSource notes who set the Flights pause. A failed write
// only loses the label; the pause itself is in its own file.
func (c *Client) recordFlightsPauseSource(named bool) {
	c.flightsNamed = named
	if c.refusalDir == "" {
		return
	}
	source := "default"
	if named {
		source = "named"
	}
	if err := os.WriteFile(filepath.Join(c.refusalDir, googleFlightsPauseSourceFilename), []byte(source), 0o600); err != nil {
		slog.Debug("google pause source persist", "error", err)
	}
}

// logPageRefusal writes the google_refused line: the status, the redirect's
// path without its query (which can carry the search), Google's named wait
// or "none", and the response header names, sorted and bounded. Never a
// header value: values can carry cookies.
func logPageRefusal(resp *http.Response, named time.Duration, ok bool, pause time.Duration) {
	wait := "none"
	if ok {
		wait = strconv.FormatInt(int64(named/time.Second), 10)
	}
	path := ""
	if loc := resp.Header.Get("Location"); loc != "" {
		path, _, _ = strings.Cut(loc, "?")
	}
	names := make([]string, 0, len(resp.Header))
	for k := range resp.Header {
		names = append(names, k)
	}
	sort.Strings(names)
	if len(names) > 40 {
		names = names[:40]
	}
	googleLogger().Warn("google_refused", "status", resp.StatusCode, "location_path", path,
		"named_wait", wait, "header_names", strings.Join(names, ","), "cooldown_s", pause.Seconds())
}

// withAddressFamily records the address family of the connection a request
// used into *family: "v4", "v6", or "unknown" when no connection was seen or
// it was not a TCP address. A proxy's address is the proxy's family.
func withAddressFamily(ctx context.Context, family *string) context.Context {
	*family = "unknown"
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if a, ok := info.Conn.RemoteAddr().(*net.TCPAddr); ok {
				*family = "v6"
				if a.IP.To4() != nil {
					*family = "v4"
				}
			}
		},
	})
}

// logPage writes the google_page line for one results page: the seconds since
// the last page from this machine ("none" for the first one seen), the
// address family, and the outcome. It then records this page's time. A
// failed read or write only affects the gap shown, never the search.
func (c *Client) logPage(now time.Time, family, outcome string) {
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
	googleLogger().Info("google_page", "gap_s", gap, "ip", family, "outcome", outcome)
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
