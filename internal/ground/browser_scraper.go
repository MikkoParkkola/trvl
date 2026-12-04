package ground

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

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
	browserScraperNavigateText = chromedpNavigateText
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
// declined the headless browser. Only Trainline is served; SNCF's routes are
// retired or behind a DataDome block (#884), so its case is gone.
func BrowserScrapeRoutes(ctx context.Context, provider, from, to, date, currency string) ([]models.GroundRoute, error) {
	// An unsupported provider is refused before any consent check, so the
	// answer does not depend on the user's browser settings.
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider != "trainline" {
		return nil, fmt.Errorf("%w: %s", errBrowserScraperUnsupportedProvider, provider)
	}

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

	if currency == "" {
		currency = "EUR"
	}

	timeoutCtx, cancel := context.WithTimeout(ctx, browserScraperTimeout)
	defer cancel()

	return browserScrapeTrainline(timeoutCtx, from, to, date, currency)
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
