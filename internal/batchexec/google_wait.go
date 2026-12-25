package batchexec

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"
)

// MIK-11488 part 1 and the part 3 measurement: what Google says when it
// refuses the Flights results page, and one log line per page.

// googleNamedWaitMax bounds a wait Google names on a refused results page.
// The wait is honoured in full; this bound only stops a value so large it
// would overflow, or a damaged file, from pausing Google pages for good.
const googleNamedWaitMax = 7 * 24 * time.Hour

// The Flights pause file keeps only its deadline, so an older trvl on the
// same machine still reads it. When Google names a wait, its deadline is also
// written to this file beside it. The note binds the new version's gate on
// its own, even when an older trvl bounded the pause file to 15 minutes, and
// is ignored once its time has passed.
const googleFlightsPauseSourceFilename = googleFlightsRefusalFilename + "-named"

// googleFlightsLastPageFilename holds the time of the last results page sent
// from this machine: the next one waits for the gap (takePageTurn).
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
// on this machine, and whether that time is a wait Google named for the page.
// false covers trvl's own pauses: its default, and a shared pause (a 429)
// whose wait trvl bounded. The zero time means no pause.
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
	if t, ok := c.readTime(c.statePath(googleFlightsPauseSourceFilename)); ok && valid(t) {
		return t
	}
	return time.Time{}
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

// recordNamedFlightsPause keeps the deadline of a wait Google named for the
// Flights page, when that wait is the one in force. It is the only writer of
// the note: a later refusal with no wait, or a shorter one, leaves it alone,
// and an expired note is ignored. A failed write only loses the note's copy
// for other processes; the pause itself is in its own file.
func (c *Client) recordNamedFlightsPause(deadline time.Time) {
	c.flightsNamedUntil = deadline
	if err := c.writeTime(c.statePath(googleFlightsPauseSourceFilename), deadline); err != nil {
		slog.Debug("google pause source persist", "error", logredact.Err(err))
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
// a proxy's address is the proxy's family) and when that connection was ready
// to carry the request. A zero time means no connection was obtained, so the
// request never went out.
//
// Both are taken in GotConn, which net/http's HTTP/1.1 transport and its
// bundled http2 transport call on the goroutine running RoundTrip, before the
// request is written. So the fields are set before Do returns on the same
// goroutine, and reading them afterwards needs no lock. (WroteRequest would be
// closer to the send, but HTTP/1.1 calls it from its write goroutine, which
// races with the caller.)
type pageTrace struct {
	family string
	sent   time.Time
	onSent func(time.Time) // told sent, while the Google lock is held; may be nil
}

func withPageTrace(ctx context.Context, tr *pageTrace) context.Context {
	tr.family = "unknown"
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			tr.sent = time.Now()
			if tr.onSent != nil {
				tr.onSent(tr.sent)
			}
			if a, ok := info.Conn.RemoteAddr().(*net.TCPAddr); ok {
				tr.family = "v6"
				if a.IP.To4() != nil {
					tr.family = "v4"
				}
			}
		},
	})
}

// logPage writes the google_page line for one results page that went out:
// the seconds from the last page sent from this machine to this one ("none"
// for the first seen), the address family, and the outcome.
func logPage(tr pageTrace, previous time.Time, outcome string) {
	gap := "none"
	if !previous.IsZero() && !tr.sent.Before(previous) {
		gap = strconv.FormatInt(int64(tr.sent.Sub(previous)/time.Second), 10)
	}
	googleLogger().Info("google_page", "gap_s", gap, "ip", tr.family, "outcome", outcome)
}

// pageOutcome names a page shape for the log line.
func pageOutcome(shape FlightsPageShape) string {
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
	case PageFront:
		return "front_page"
	case PageNoData:
		return "no_data"
	case PageHTTPStatus:
		return "http_status"
	}
	return "unknown"
}
