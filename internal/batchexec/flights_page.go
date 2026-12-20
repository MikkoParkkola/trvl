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
	"net/http"
	"net/url"
	"strings"
	"time"
)

// FlightsPageURL is the public Google Flights results page.
const FlightsPageURL = "https://www.google.com/travel/flights"

// flightsPagePath is the page's path; its answers share the Flights cooldown.
const flightsPagePath = "/travel/flights"

// GoogleConsentCookie is trvl's single consent answer for Google pages: a
// fixed SOCS/CONSENT pair that records "reject all" (no ad tracking). It is a
// constant in trvl, never read from anyone's browser. Google Hotels sends it on
// the retry after a consent page; the Flights results page sends it on every
// request, because from EU connections the page otherwise redirects to
// consent.google.com (lead decision 2026-12-20, MIK-11488).
const GoogleConsentCookie = "SOCS=CAESNQgDEitib3FfdW5kZWZpbmVkX2NvbnNlbnRfYm9keV9lbl9nYl92M18xNzI2NjI4MDgQlYoBGgYIgJCLsgY; CONSENT=YES+srp.gws-20230810-0-RC1.en+FX"

// FlightsPageShape names what one results-page fetch came back as.
type FlightsPageShape int

const (
	// PageResults: a page whose ds:1 block decoded. Data holds it; it may
	// still hold no rows (a valid empty search).
	PageResults FlightsPageShape = iota + 1
	// PageBotCheck: a redirect to Google's "Verifying..." check (/sgsync).
	PageBotCheck
	// PageConsent: Google's consent interstitial; trvl sends no consent cookie.
	PageConsent
	// PageUnsupported: a redirect to /travel/flights/unsupported.
	PageUnsupported
	// PageErrorResponse: ds:1 holds Google's ErrorResponse instead of rows.
	PageErrorResponse
	// PageNoData: an HTTP 200 page with no decodable ds:1 block; the markup
	// changed or the page is something trvl does not know.
	PageNoData
	// PageHTTPStatus: any other status (a 403 or 429 has already armed the
	// cooldown in the retry loop).
	PageHTTPStatus
)

// FlightsPage is the outcome of one results-page fetch.
type FlightsPage struct {
	Shape    FlightsPageShape
	Status   int
	Location string // redirect target when Status is 3xx; empty otherwise
	Data     any    // the decoded ds:1 data when Shape is PageResults
	Body     []byte // the raw answer, kept so a captured page can become a test page
}

// ErrFlightsPageRefused wraps every page answer that stops the search.
var ErrFlightsPageRefused = errors.New("google flights did not serve its results page")

// FetchFlightsPage GETs one results page without following redirects, so a
// redirect to the bot check or the consent page is seen as itself and never
// reaches a parser as an ordinary page. It shares the rate limiter, the
// in-flight Google lock and the Flights cooldown with the RPC calls.
//
// A bot check, a consent page or an ErrorResponse arms the Flights cooldown
// and returns ErrFlightsPageRefused. Nothing is retried.
func (c *Client) FetchFlightsPage(ctx context.Context, pageURL string) (FlightsPage, error) {
	return c.FetchFlightsPageStealth(ctx, pageURL, false)
}

// FetchFlightsPageStealth is FetchFlightsPage with the operator-authorized
// stealth toggle, as GetStealth is to Get: honoured only for an allowlisted
// host, otherwise the normal transport with one refusal log line.
func (c *Client) FetchFlightsPageStealth(ctx context.Context, pageURL string, stealthRequested bool) (FlightsPage, error) {
	var location string
	base, _ := c.transportForStealth(stealthRequested, pageURL)
	noFollow := &http.Client{
		Transport: base.Transport,
		Timeout:   base.Timeout,
		CheckRedirect: func(next *http.Request, _ []*http.Request) error {
			location = next.URL.String()
			return http.ErrUseLastResponse
		},
	}
	status, body, err := c.doWithRetriesVia(ctx, noFollow, 0, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", chromeUA)
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		req.Header.Set("Cookie", GoogleConsentCookie)
		return req, nil
	})
	if err != nil {
		return FlightsPage{}, err
	}
	page := classifyFlightsPage(status, location, body)
	page.Body = body
	switch page.Shape {
	case PageBotCheck, PageConsent, PageErrorResponse:
		c.armRefusal(keyFlights, googleRefusalWait(status, "", nil, time.Now()))
		return page, ErrFlightsPageRefused
	case PageResults:
		return page, nil
	default:
		return page, ErrFlightsPageRefused
	}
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
	if consentPage(body) {
		page.Shape = PageConsent
		return page
	}
	data, ok := extractCallbackData(body, "ds:1")
	switch {
	case !ok:
		page.Shape = PageNoData
	case errorResponseData(data):
		page.Shape = PageErrorResponse
	default:
		page.Shape = PageResults
		page.Data = data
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

// consentPage reports Google's consent interstitial served in place (the
// same markers the hotels page check uses).
func consentPage(body []byte) bool {
	return bytes.Contains(body, []byte(`action="https://consent.google.`)) ||
		bytes.Contains(body, []byte(`id="SOCS"`))
}

// errorResponseData reports a ds:1 block that holds Google's typed
// ErrorResponse rather than flight rows.
func errorResponseData(data any) bool {
	raw, err := json.Marshal(data)
	return err == nil && bytes.Contains(raw, []byte("ErrorResponse"))
}

// extractCallbackData returns the decoded data array of the
// AF_initDataCallback block whose key is name, for example
// AF_initDataCallback({key: 'ds:1', hash: '1', data:[...], sideChannel: {}});
//
// It decodes from "data:" with a streaming JSON decoder over the rest of the
// page, so a "});" inside a string in the data cannot cut the block short.
func extractCallbackData(page []byte, name string) (any, bool) {
	const prefix = "AF_initDataCallback({"
	keyMarks := [][]byte{[]byte("key: '" + name + "'"), []byte("key:'" + name + "'")}
	rest := page
	for {
		i := bytes.Index(rest, []byte(prefix))
		if i < 0 {
			return nil, false
		}
		rest = rest[i+len(prefix):]
		head := rest
		if next := bytes.Index(head, []byte(prefix)); next >= 0 {
			head = head[:next]
		}
		if !bytes.Contains(head, keyMarks[0]) && !bytes.Contains(head, keyMarks[1]) {
			continue
		}
		d := bytes.Index(head, []byte("data:"))
		if d < 0 {
			return nil, false
		}
		var data any
		dec := json.NewDecoder(bytes.NewReader(bytes.TrimLeft(rest[d+len("data:"):], " \n\t")))
		if err := dec.Decode(&data); err != nil {
			return nil, false
		}
		if _, isArray := data.([]any); !isArray {
			return nil, false
		}
		return data, true
	}
}
