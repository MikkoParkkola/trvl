package batchexec

// Google Flights results page (MIK-11488). Since about 2026-08 the
// GetShoppingResults RPC answers only requests carrying a header that Google's
// own page script makes. The public results page still carries the same flight
// rows inline, in the AF_initDataCallback block named ds:1, so trvl reads the
// page. Every answer that is not a results page stops the search: no retry, no
// cookie reset, no second route.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// FlightsPageURL is the public Google Flights results page.
const FlightsPageURL = "https://www.google.com/travel/flights"

// flightsPagePath is the page's path; its answers share the Flights cooldown.
const flightsPagePath = "/travel/flights"

// GoogleConsentCookie is trvl's single consent answer for Google pages: the
// fixed SOCS/CONSENT pair Google Hotels has long sent. It is a constant in
// trvl, never read from anyone's browser. Google Hotels sends it on the retry
// after a consent page; the Flights results page sends it on every request,
// because from EU connections the page otherwise redirects to
// consent.google.com (MIK-11488).
const GoogleConsentCookie = "SOCS=CAESNQgDEitib3FfdW5kZWZpbmVkX2NvbnNlbnRfYm9keV9lbl9nYl92M18xNzI2NjI4MDgQlYoBGgYIgJCLsgY; CONSENT=YES+srp.gws-20230810-0-RC1.en+FX"

// FlightsPageShape names what one results-page fetch came back as.
type FlightsPageShape int

const (
	// PageResults: a page whose ds:1 block decoded. Data holds it; it may
	// still hold no rows (a valid empty search).
	PageResults FlightsPageShape = iota + 1
	// PageBotCheck: a redirect to Google's "Verifying..." check (/sgsync).
	PageBotCheck
	// PageConsent: Google's consent interstitial, in place or as a redirect
	// to consent.google.com, even though the consent cookie was sent.
	PageConsent
	// PageUnsupported: a redirect to /travel/flights/unsupported.
	PageUnsupported
	// PageErrorResponse: ds:1 holds Google's ErrorResponse instead of rows.
	PageErrorResponse
	// PageFront: Google's Flights front page, or its empty shell, in place of
	// the results. Google sends it to some networks, cloud servers among
	// them, for the same address it answers elsewhere (MIK-11488).
	PageFront
	// PageNoData: an HTTP 200 page with no decodable ds:1 block; the markup
	// changed or the page is something trvl does not know.
	PageNoData
	// PageHTTPStatus: any other status (a 403 or 429 has already armed the
	// cooldown in the shared Google refusal check).
	PageHTTPStatus
)

// FlightsPage is the outcome of one results-page fetch.
type FlightsPage struct {
	Shape    FlightsPageShape
	Status   int
	Location string // redirect target when Status is 3xx; empty otherwise
	Data     any    // the decoded ds:1 data when Shape is PageResults
	Query    any    // the decoded ds:0 block: Google's echo of the search it answered; nil if absent
	Body     []byte // the raw answer, kept so a captured page can become a test page
}

// ErrFlightsPageRefused wraps every page answer that stops the search.
var ErrFlightsPageRefused = errors.New("google flights did not serve its results page")

// pageFetchedHook is a test seam: when set, it runs once the page answer is
// back and the Google lock has been let go, before the answer is acted on.
// Always nil outside tests.
var pageFetchedHook func()

// FetchFlightsPage GETs one results page without following redirects, so a
// redirect to the bot check or the consent page is seen as itself and never
// reaches a parser as an ordinary page. It shares the rate limiter, the
// in-flight Google lock and the Flights cooldown with the RPC calls.
//
// A bot check, a consent page or an ErrorResponse arms the Flights cooldown
// inside the shared retry loop, while the Google lock is held, and returns
// ErrFlightsPageRefused. Nothing is retried.
func (c *Client) FetchFlightsPage(ctx context.Context, pageURL string) (FlightsPage, error) {
	return c.FetchFlightsPageStealth(ctx, pageURL, false)
}

// FetchFlightsPageStealth is FetchFlightsPage with the operator-authorized
// stealth toggle, as GetStealth is to Get: honoured only for an allowlisted
// host, otherwise the normal transport with one refusal log line.
func (c *Client) FetchFlightsPageStealth(ctx context.Context, pageURL string, stealthRequested bool) (FlightsPage, error) {
	var page FlightsPage
	base, stealthy := c.transportForStealth(stealthRequested, pageURL)
	noFollow := &http.Client{
		Transport: base.Transport,
		Timeout:   base.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	// The loop classifies the answer while it still holds the Google lock and
	// arms the cooldown itself for a refusal; the Location header is read for
	// every 3xx, whether or not Go would have followed it.
	classify := func(status int, location string, body []byte) bool {
		page = classifyFlightsPage(status, location, body)
		return refusedPage(page.Shape)
	}
	// The gap runs from the send, not from the admission: connecting can take
	// seconds.
	trace := pageTrace{onSent: c.recordPageSent}
	if adm, ok := ctx.Value(admissionKey{}).(PageAdmission); ok && adm.Kept != nil {
		// The last classification is of this whole answer, never a cut-off
		// one: the loop reaches this hook only after a full read.
		ctx = context.WithValue(ctx, answeredKey{}, func() {
			if page.Shape == PageResults {
				adm.Kept(page)
			}
		})
	}
	turn := &pageTurn{}
	ctx = context.WithValue(ctx, pageTurnKey{}, turn)
	build := func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(withPageTrace(withSingleAttempt(ctx), &trace), http.MethodGet, pageURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", chromeUA)
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		req.Header.Set("Cookie", GoogleConsentCookie)
		if !stealthy {
			// net/http resends a replayable request (an idempotent GET with no
			// body) on a reused connection that broke after the request was
			// written. An empty body it cannot rewind makes the page request
			// non-replayable; the probe sees EOF at once, so the wire request
			// is unchanged. The stealth path speaks HTTP/2 only for a page
			// (single attempt), whose own retries cover only unsent streams.
			req.Body = io.NopCloser(http.NoBody)
		}
		return req, nil
	}
	status, body, err := c.doWithRetriesVia(ctx, noFollow, 0, classify, build)
	for soon := (*PageTooSoonError)(nil); errors.As(err, &soon); {
		if waitErr := waitPageTurn(ctx, soon); waitErr != nil {
			return FlightsPage{}, waitErr
		}
		status, body, err = c.doWithRetriesVia(ctx, noFollow, 0, classify, build)
	}
	if err != nil {
		// No page line: a failed request may never have reached Google, and
		// a skipped one (a pause holds) sent nothing. Only answers are logged.
		return FlightsPage{}, err
	}
	if pageFetchedHook != nil {
		pageFetchedHook()
	}
	if page.Shape == 0 {
		// The loop stopped before asking (a 429, or a 403, already armed by
		// the shared Google refusal check).
		page = classifyFlightsPage(status, "", body)
	}
	// One google_page line per page that went out (MIK-11488 measurement). An
	// answer came back, so the page was sent even when the transport reported
	// no connection (a custom transport may not call GotConn).
	if trace.sent.IsZero() {
		trace.sent = time.Now()
	}
	logPage(trace, turn.previous, pageOutcome(page.Shape))
	if page.Shape == PageNoData || page.Shape == PageFront {
		googleLogger().Info("google_page_no_data", "facts", pageFacts(body))
	}
	page.Body = body
	if page.Shape == PageResults {
		return page, nil
	}
	return page, ErrFlightsPageRefused
}

// refusedPage names the shapes that are Google saying no to this machine:
// they arm the Flights cooldown. Unsupported, no-data and other statuses fail
// the search without a pause.
func refusedPage(shape FlightsPageShape) bool {
	return shape == PageBotCheck || shape == PageConsent || shape == PageErrorResponse
}

// classifyFlightsPage names one answer's shape. It is pure, so every shape is
// tested from a saved page with no network.
func classifyFlightsPage(status int, location string, body []byte) FlightsPage {
	page := FlightsPage{Status: status, Location: location}
	if status >= 300 && status < 400 {
		page.Shape = redirectShape(location)
		return page
	}
	if status != http.StatusOK {
		page.Shape = PageHTTPStatus
		return page
	}
	// The data block decides first: a page carrying a decodable ds:1 is the
	// results page even if it mentions consent.google.com somewhere. Only a
	// page without it is checked for the consent interstitial.
	data, ok := extractCallbackData(body, "ds:1")
	switch {
	case !ok && GoogleConsentPage(body):
		page.Shape = PageConsent
	case ok && errorResponseData(data):
		page.Shape = PageErrorResponse
	case frontPage(body, data):
		page.Shape = PageFront
	case !ok:
		page.Shape = PageNoData
	default:
		page.Shape = PageResults
		page.Data = data
		page.Query, _ = extractCallbackData(body, "ds:0")
	}
	return page
}

func redirectShape(location string) FlightsPageShape {
	u, err := url.Parse(location)
	if err != nil {
		return PageHTTPStatus
	}
	switch {
	case strings.HasPrefix(u.Path, "/sgsync"):
		return PageBotCheck
	case strings.HasPrefix(u.Host, "consent."):
		return PageConsent
	case strings.HasPrefix(u.Path, flightsPagePath+"/unsupported"):
		return PageUnsupported
	}
	return PageHTTPStatus
}

// GoogleConsentPage reports Google's EU consent interstitial served in place
// of a page. It is the one check for Google Hotels and the Flights results
// page; none of its markers occurs on a captured results page.
func GoogleConsentPage(body []byte) bool {
	return bytes.Contains(body, []byte("consent.google.com")) ||
		bytes.Contains(body, []byte(`action="https://consent.google.`)) ||
		bytes.Contains(body, []byte(`id="SOCS"`)) ||
		(bytes.Contains(body, []byte("SOCS")) && bytes.Contains(body, []byte("consentheading")))
}

// errorResponseData reports a ds:1 block that holds Google's typed
// ErrorResponse rather than flight rows: its full type identifier, not just
// the word, so text inside ordinary rows cannot match.
func errorResponseData(data any) bool {
	raw, err := json.Marshal(data)
	return err == nil && bytes.Contains(raw, []byte("travel.frontend.flights.ErrorResponse"))
}

// extractCallbackData returns the decoded data array of the
// AF_initDataCallback block whose key is name, for example
// AF_initDataCallback({key: 'ds:1', hash: '1', data:[...], sideChannel: {}});
//
// It decodes from "data:" with a streaming JSON decoder over the rest of the
// page, so a "});" inside a string in the data cannot cut the block short.
func extractCallbackData(page []byte, name string) (any, bool) {
	const prefix = "AF_initDataCallback({"
	// The callback must open exactly as Google writes it: key first, then
	// hash, then data. The data value starts right after the match, so a
	// "data:" from anywhere else cannot be borrowed.
	opening := regexp.MustCompile(`^\s*key:\s?'` + regexp.QuoteMeta(name) + `',\s*hash:\s?'[^']*',\s*data:\s*`)
	rest := page
	for {
		i := bytes.Index(rest, []byte(prefix))
		if i < 0 {
			return nil, false
		}
		// A real call starts a statement: right after a tag, a semicolon or
		// a brace. The same text inside a string literal does not.
		before := bytes.TrimRight(rest[:i], " \n\t")
		startsStatement := len(before) == 0 || bytes.ContainsAny(before[len(before)-1:], ">;}")
		rest = rest[i+len(prefix):]
		m := opening.FindIndex(rest)
		if m == nil || !startsStatement {
			continue
		}
		var data any
		raw := rest[m[1]:]
		dec := json.NewDecoder(bytes.NewReader(raw))
		if err := dec.Decode(&data); err != nil {
			return nil, false
		}
		if _, isArray := data.([]any); !isArray {
			return nil, false
		}
		// The value must end where the callback's next property or its close
		// begins; anything else means "data:" was not this block's property.
		after := bytes.TrimLeft(raw[dec.InputOffset():], " \n\t")
		if len(after) == 0 || (after[0] != ',' && after[0] != '}') {
			return nil, false
		}
		return data, true
	}
}
