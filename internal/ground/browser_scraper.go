package ground

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/MikkoParkkola/trvl/internal/logredact"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/providers"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	cdppage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// browserScraperTimeout is the maximum time allowed for a single browser scrape.
const browserScraperTimeout = 45 * time.Second

var errBrowserScraperUnsupportedProvider = errors.New("browser scraper: unsupported provider")

var (
	browserScraperNavigateText  = chromedpNavigateText
	browserScraperSNCFResponses = chromedpSNCFResponses
	browserScraperCaptureHeader = chromedpCaptureHeader
)

var (
	browserPriceRE = regexp.MustCompile(`[£€$]\s*\d+(?:[\.,]\d+)?`)
	browserTimeRE  = regexp.MustCompile(`\b\d{2}:\d{2}\b`)
)

const browserStealthScript = `
Object.defineProperty(navigator, 'webdriver', {get: () => undefined});
Object.defineProperty(navigator, 'plugins', {get: () => [1, 2, 3, 4, 5]});
Object.defineProperty(navigator, 'languages', {get: () => ['en-GB', 'en']});
window.chrome = window.chrome || {runtime: {}};
`

// BrowserScrapeRoutes fetches browser-assisted ground routes using the repo's
// existing Go CDP stack. It intentionally does not spawn an external language
// runtime; callers already treat non-nil errors as provider-unavailable.
//
// It runs by default and returns providers.ErrTier2Disabled when the user has
// declined the headless browser. Its doc comment used to say "opt-in", which was
// stale: nothing gated it, and both callers (trainline.go, sncf.go) invoke it
// unconditionally after the challenge path fails.
func BrowserScrapeRoutes(ctx context.Context, provider, from, to, date, currency string) ([]models.GroundRoute, error) {
	// Tier-2 only, and deliberately not the cookie decline as well. This browser
	// starts from an empty profile and never opens the user's own, so the control
	// that governs it is TRVL_NO_TIER2_CDP. A cookie gate here would refuse an
	// access the user never objected to, and collapse two opt-outs the consent
	// package keeps separate on purpose (internal/consent/consent.go:35-39). The
	// escape hatch in providers.ResolveChallenge does drive the user's real
	// profile, which is why the cookie gate belongs there and not here.
	if providers.Tier2Declined() {
		return nil, providers.ErrTier2Disabled
	}

	provider = strings.ToLower(strings.TrimSpace(provider))
	if currency == "" {
		currency = "EUR"
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, browserScraperTimeout)
	defer cancel()

	switch provider {
	case "trainline":
		return browserScrapeTrainline(timeoutCtx, from, to, date, currency)
	case "sncf":
		return browserScrapeSNCF(timeoutCtx, from, to, date, currency)
	default:
		return nil, fmt.Errorf("%w: %s", errBrowserScraperUnsupportedProvider, provider)
	}
}

func browserScrapeTrainline(ctx context.Context, from, to, date, currency string) ([]models.GroundRoute, error) {
	fromID, ok := LookupTrainlineStation(from)
	if !ok {
		return nil, fmt.Errorf("browser scraper trainline: no station ID for %q: %w", from, models.ErrNotApplicable)
	}
	toID, ok := LookupTrainlineStation(to)
	if !ok {
		return nil, fmt.Errorf("browser scraper trainline: no station ID for %q: %w", to, models.ErrNotApplicable)
	}

	targetURL := buildTrainlineBrowserResultsURL(fromID, toID, date)
	bodyText, err := browserScraperNavigateText(ctx, targetURL, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("browser scraper trainline: %w", err)
	}

	routes := parseTrainlineBrowserText(bodyText, from, to, date, currency)
	if len(routes) == 0 {
		return nil, errors.New("browser scraper trainline: no routes parsed")
	}
	return routes, nil
}

func browserScrapeSNCF(ctx context.Context, from, to, date, currency string) ([]models.GroundRoute, error) {
	fromStation, ok := LookupSNCFStation(from)
	if !ok {
		return nil, fmt.Errorf("browser scraper sncf: no station code for %q: %w", from, models.ErrNotApplicable)
	}
	toStation, ok := LookupSNCFStation(to)
	if !ok {
		return nil, fmt.Errorf("browser scraper sncf: no station code for %q: %w", to, models.ErrNotApplicable)
	}

	bookingURL := buildSNCFBookingURL(fromStation.Code, toStation.Code, date)
	responses, bffKey, err := browserScraperSNCFResponses(ctx, bookingURL, fromStation, toStation, date)
	if err != nil {
		return nil, fmt.Errorf("browser scraper sncf: %w", err)
	}

	for _, data := range responses {
		routes := parseSNCFBFFResponse(data, bookingURL, date, currency)
		if len(routes) == 0 {
			continue
		}
		for i := range routes {
			routes[i].Departure.City = fromStation.City
			routes[i].Departure.Station = fromStation.Name
			routes[i].Arrival.City = toStation.City
			routes[i].Arrival.Station = toStation.Name
		}
		return routes, nil
	}

	keyState := "missing"
	if bffKey != "" {
		keyState = "present"
	}
	return nil, fmt.Errorf("browser scraper sncf: no routes parsed (x-bff-key %s)", keyState)
}

func buildTrainlineBrowserResultsURL(fromID, toID, date string) string {
	return "https://www.thetrainline.com/book/results?" +
		"journeySearchType=single" +
		"&origin=urn%3Atrainline%3Ageneric%3Aloc%3A" + fromID +
		"&destination=urn%3Atrainline%3Ageneric%3Aloc%3A" + toID +
		"&outwardDate=" + date + "T08%3A00%3A00" +
		"&outwardDateType=departAfter" +
		"&passengers%5B%5D=1996-01-01" +
		"&lang=en&transportModes%5B%5D=mixed"
}

func parseTrainlineBrowserText(text, from, to, date, currency string) []models.GroundRoute {
	if strings.Contains(text, "No tickets") {
		return nil
	}

	minPrice := 0.0
	minCurrency := strings.ToUpper(currency)
	for _, raw := range browserPriceRE.FindAllString(text, 15) {
		price, cur, ok := parseBrowserPrice(raw, minCurrency)
		if !ok {
			continue
		}
		if minPrice == 0 || price < minPrice {
			minPrice = price
			minCurrency = cur
		}
	}
	if minPrice <= 0 {
		return nil
	}

	times := browserTimeRE.FindAllString(text, 20)
	bookingURL := buildTrainlineBrowserBookingURL(from, to, date)
	if len(times) < 2 {
		return []models.GroundRoute{{
			Provider:   "trainline",
			Type:       "train",
			Price:      minPrice,
			Currency:   minCurrency,
			Departure:  models.GroundStop{City: from, Time: date},
			Arrival:    models.GroundStop{City: to, Time: date},
			BookingURL: bookingURL,
		}}
	}

	limit := min(len(times), 10)
	routes := make([]models.GroundRoute, 0, limit/2)
	for i := 0; i+1 < limit; i += 2 {
		routes = append(routes, models.GroundRoute{
			Provider:   "trainline",
			Type:       "train",
			Price:      minPrice,
			Currency:   minCurrency,
			Departure:  models.GroundStop{City: from, Time: date + "T" + times[i] + ":00"},
			Arrival:    models.GroundStop{City: to, Time: date + "T" + times[i+1] + ":00"},
			BookingURL: bookingURL,
		})
	}
	return routes
}

func parseBrowserPrice(raw, fallbackCurrency string) (float64, string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, "", false
	}

	currency := strings.ToUpper(fallbackCurrency)
	symbol := []rune(raw)[0]
	switch symbol {
	case '£':
		currency = "GBP"
	case '€':
		currency = "EUR"
	case '$':
		currency = "USD"
	}

	amount := strings.TrimSpace(string([]rune(raw)[1:]))
	amount = strings.ReplaceAll(amount, ",", ".")
	price, err := strconv.ParseFloat(amount, 64)
	if err != nil || price <= 0 {
		return 0, "", false
	}
	return price, currency, true
}

func buildTrainlineBrowserBookingURL(from, to, date string) string {
	return "https://www.thetrainline.com/book/trains/" +
		trainlineSlug(from) + "/" +
		trainlineSlug(to) + "/" +
		date
}

func trainlineSlug(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case !lastDash:
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func chromedpNavigateText(ctx context.Context, targetURL string, dwell time.Duration) (string, error) {
	taskCtx, cancel, err := newBrowserScraperContext(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()

	actions := browserBaseActions()
	actions = append(actions,
		chromedp.Navigate(targetURL),
		dismissCookieBanners(),
		chromedp.Sleep(dwell),
	)
	if err := chromedp.Do(taskCtx, actions...); err != nil {
		return "", err
	}
	return chromedp.Run(taskCtx, chromedp.Text(chromedp.CSS("body")))
}

func chromedpCaptureHeader(ctx context.Context, targetURLs []string, headerName string, dwell time.Duration) (string, error) {
	taskCtx, cancel, err := newBrowserScraperContext(ctx)
	if err != nil {
		return "", err
	}
	defer cancel()

	var (
		mu    sync.Mutex
		value string
	)
	stopWatch := watchRequestHeader(taskCtx, headerName, func(got string) {
		mu.Lock()
		if value == "" {
			value = got
		}
		mu.Unlock()
	})

	actions := browserBaseActions()
	for _, targetURL := range targetURLs {
		if strings.TrimSpace(targetURL) == "" {
			continue
		}
		actions = append(actions,
			chromedp.Navigate(targetURL),
			chromedp.Sleep(dwell),
		)
	}
	err = chromedp.Do(taskCtx, actions...)
	stopWatch()
	if err != nil {
		return "", err
	}

	mu.Lock()
	defer mu.Unlock()
	return value, nil
}

func chromedpSNCFResponses(ctx context.Context, bookingURL string, fromStation, toStation SNCFStation, date string) ([]map[string]any, string, error) {
	taskCtx, cancel, err := newBrowserScraperContext(ctx)
	if err != nil {
		return nil, "", err
	}
	defer cancel()

	var (
		mu     sync.Mutex
		bffKey string
		raws   []string
	)
	stopWatch := watchRequestHeader(taskCtx, "x-bff-key", func(got string) {
		mu.Lock()
		if bffKey == "" {
			bffKey = got
		}
		mu.Unlock()
	})

	actions := browserBaseActions()
	actions = append(actions,
		chromedp.Navigate(sncfHomeURL),
		chromedp.Sleep(3*time.Second),
		dismissCookieBanners(),
		chromedp.Navigate(bookingURL),
		chromedp.Sleep(4*time.Second),
		chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			mu.Lock()
			key := bffKey
			mu.Unlock()
			var outcomes []string
			for _, bffPath := range sncfBFFPaths {
				raw, err := evaluateSNCFFetch(ctx, t, bffPath.path, bffPath.bodyFn(fromStation.Code, toStation.Code, date), key)
				if err != nil {
					outcomes = append(outcomes, bffPath.path+": "+logredact.Err(err))
					continue
				}
				if len(decodeBrowserJSONBodies([]string{raw})) == 0 {
					outcomes = append(outcomes, bffPath.path+": "+sncfFetchFailure(raw))
				}
				mu.Lock()
				raws = append(raws, raw)
				mu.Unlock()
			}
			if len(outcomes) == len(sncfBFFPaths) {
				slog.Warn("browser scraper sncf: every BFF fetch failed", "paths", strings.Join(outcomes, "; "))
			}
			return nil
		}),
	)

	err = chromedp.Do(taskCtx, actions...)
	stopWatch()
	if err != nil {
		return nil, "", err
	}

	mu.Lock()
	defer mu.Unlock()
	return decodeBrowserJSONBodies(raws), bffKey, nil
}

func evaluateSNCFFetch(ctx context.Context, t *chromedp.Target, endpoint, body, bffKey string) (string, error) {
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}
	if bffKey != "" {
		headers["x-bff-key"] = bffKey
	}
	headersJSON, err := json.Marshal(headers)
	if err != nil {
		return "", err
	}

	js := fmt.Sprintf(`(async () => {
const response = await fetch(%s, {method: "POST", headers: %s, body: %s});
const text = await response.text();
if (response.status !== 200) {
  return JSON.stringify({_httpError: response.status, _body: text.slice(0, 100)});
}
return text;
})()`, jsString(endpoint), string(headersJSON), jsString(body))

	// The IIFE is async: without EvalAwaitPromise the result is the Promise
	// itself and never the response text (#739).
	return chromedp.Evaluate[string](js, chromedp.EvalAwaitPromise)(ctx, t)
}

// sncfFetchFailure names why an in-page BFF answer is unusable: the HTTP
// status the script reported, or that the body was not JSON.
func sncfFetchFailure(raw string) string {
	// The body is not logged: a provider can echo request data in it.
	var e struct {
		HTTPError int `json:"_httpError"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &e) == nil && e.HTTPError != 0 {
		return fmt.Sprintf("HTTP %d", e.HTTPError)
	}
	// The script returns raw text only for HTTP 200.
	return "HTTP 200, not a BFF answer"
}

func decodeBrowserJSONBodies(raws []string) []map[string]any {
	responses := make([]map[string]any, 0, len(raws))
	for _, raw := range raws {
		raw = strings.TrimSpace(raw)
		if raw == "" || (!strings.HasPrefix(raw, "{") && !strings.HasPrefix(raw, "[")) {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			continue
		}
		if data["_httpError"] != nil {
			continue
		}
		responses = append(responses, data)
	}
	return responses
}

func newBrowserScraperContext(ctx context.Context) (context.Context, context.CancelFunc, error) {
	// An explicit decline is absolute and is checked HERE, on the function that
	// builds the allocator, for the same reason internal/providers checks it on
	// runCDPCollect rather than on its entrypoints: this is the third place in
	// the repo that can start a browser, and gating only the two in
	// internal/providers left this one spawning Chrome after the user said no
	// (#521). A caller that reaches past BrowserScrapeRoutes still cannot.
	//
	// Tier-2 is the only decline that applies. The allocator below sets no
	// user-data-dir, so this is chromedp's throwaway profile rather than the
	// user's; see the note on BrowserScrapeRoutes for why the cookie decline is
	// not a second gate here.
	if providers.Tier2Declined() {
		return nil, nil, providers.ErrTier2Disabled
	}

	allocOpts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	allocOpts = append(allocOpts,
		chromedp.UserAgent(trainlineChromeUA),
		chromedp.Headless,
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.Flag("disable-background-networking", true),
		chromedp.Flag("disable-blink-features", "AutomationControlled"),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-extensions", true),
		chromedp.Flag("no-sandbox", true),
	)
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, allocOpts...)
	taskCtx, cancelTask := chromedp.NewContext(allocCtx)
	return taskCtx, func() {
		cancelTask()
		cancelAlloc()
	}, nil
}

func browserBaseActions() []chromedp.Action[chromedp.Void] {
	return []chromedp.Action[chromedp.Void]{
		chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(ctx, t, network.Enable, network.EnableParams{})
			return err
		}),
		chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(ctx, t, network.SetExtraHTTPHeaders, network.SetExtraHTTPHeadersParams{
				Headers: network.Headers{
					"Accept-Language":    "en-GB,en;q=0.9",
					"sec-ch-ua":          trainlineChromeSecCHUA,
					"sec-ch-ua-mobile":   "?0",
					"sec-ch-ua-platform": `"macOS"`,
				},
			})
			return err
		}),
		chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(ctx, t, cdppage.AddScriptToEvaluateOnNewDocument,
				cdppage.AddScriptToEvaluateOnNewDocumentParams{Source: browserStealthScript})
			return err
		}),
		chromedp.EmulateViewport(1280, 800),
	}
}

func dismissCookieBanners() chromedp.Action[chromedp.Void] {
	const script = `(function () {
const selectors = [
  '#onetrust-accept-btn-handler',
  'button[aria-label="Accept all"]',
  'button:has-text("Accept all")'
];
for (const selector of selectors) {
  try {
    const button = document.querySelector(selector);
    if (button) { button.click(); return true; }
  } catch (_) {}
}
return false;
})()`
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, _ = chromedp.Evaluate[bool](script)(ctx, t)
		return nil
	})
}

// watchRequestHeader reports the first non-empty value of the named request
// header seen on the target. The returned stop ends the subscription and waits
// for the reader goroutine, so no event handler runs after it returns.
func watchRequestHeader(ctx context.Context, name string, set func(string)) (stop func()) {
	// The first chromedp call on a context ties the browser's lifetime to that
	// call's context. Start it on ctx here, so cancelling evCtx in stop ends
	// only the subscription and never the browser.
	_ = chromedp.Do(ctx)
	evCtx, cancel := context.WithCancel(ctx)
	events := chromedp.Events(evCtx, network.RequestWillBeSent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev, err := range events {
			if err != nil {
				return
			}
			if got := networkHeaderValue(ev.Request.Headers, name); got != "" {
				set(got)
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func networkHeaderValue(headers network.Headers, name string) string {
	for k, v := range headers {
		if !strings.EqualFold(k, name) {
			continue
		}
		switch typed := v.(type) {
		case string:
			return typed
		case []string:
			return strings.Join(typed, ",")
		default:
			return fmt.Sprint(typed)
		}
	}
	return ""
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
