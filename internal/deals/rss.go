package deals

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/MikkoParkkola/trvl/internal/models"
	"golang.org/x/time/rate"
)

// rssChannel represents the top-level RSS channel.
type rssChannel struct {
	XMLName xml.Name `xml:"rss"`
	Channel rssInner `xml:"channel"`
}

type rssInner struct {
	Items []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string   `xml:"title"`
	Link        string   `xml:"link"`
	PubDate     string   `xml:"pubDate"`
	Description string   `xml:"description"`
	Categories  []string `xml:"category"`
}

// shared rate limiter: 10 requests per minute across all feeds.
var limiter = rate.NewLimiter(rate.Every(6*time.Second), 4)

// httpClient is the shared HTTP client for RSS fetches.
var httpClient = &http.Client{Timeout: 15 * time.Second}

// FetchDeals fetches deals from the given sources in parallel, applies the filter,
// and returns the aggregated result sorted by published date (newest first).
func FetchDeals(ctx context.Context, sources []string, filter DealFilter) (*DealsResult, error) {
	if len(sources) == 0 {
		sources = AllSources
	}

	type feedResult struct {
		deals []Deal
		err   error
	}

	results := make([]feedResult, len(sources))
	var wg sync.WaitGroup

	for i, src := range sources {
		feedURL, ok := SourceFeeds[src]
		if !ok {
			results[i] = feedResult{err: fmt.Errorf("unknown source: %s", src)}
			continue
		}
		wg.Add(1)
		go func(idx int, source, url string) {
			defer wg.Done()
			deals, err := fetchFeed(ctx, source, url)
			results[idx] = feedResult{deals: deals, err: err}
		}(i, src, feedURL)
	}

	wg.Wait()

	var allDeals []Deal
	var errs []string
	answered := false
	for _, r := range results {
		if r.err != nil {
			errs = append(errs, r.err.Error())
			continue
		}
		answered = true
		allDeals = append(allDeals, r.deals...)
	}

	// Apply filters.
	filtered := FilterDeals(allDeals, filter)

	// Sort by published date descending.
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Published.After(filtered[j].Published)
	})

	result := &DealsResult{
		Success: true,
		Count:   len(filtered),
		Deals:   filtered,
	}
	if len(errs) > 0 {
		result.Error = strings.Join(errs, "; ")
		// Only fail the whole command when no source answered. A healthy feed
		// without a matching offer must not promote a single dead feed into
		// a failed search.
		if !answered {
			result.Success = false
		}
	}
	return result, nil
}

// fetchFeed fetches and parses a single RSS feed.
func fetchFeed(ctx context.Context, source, url string) ([]Deal, error) {
	if err := limiter.Wait(ctx); err != nil {
		return nil, fmt.Errorf("%s: rate limit: %w", source, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	req.Header.Set("User-Agent", "trvl/0.3.0 (+https://github.com/MikkoParkkola/trvl)")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: fetch: %w", source, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", source, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024)) // 2MB limit
	if err != nil {
		return nil, fmt.Errorf("%s: read: %w", source, err)
	}

	return ParseRSS(body, source)
}

// ParseRSS parses RSS XML bytes into Deal structs for the given source.
func ParseRSS(data []byte, source string) ([]Deal, error) {
	var rss rssChannel
	if err := xml.Unmarshal(data, &rss); err != nil {
		return nil, fmt.Errorf("parse RSS (%s): %w", source, err)
	}

	var deals []Deal
	for _, item := range rss.Channel.Items {
		if slices.ContainsFunc(item.Categories, func(c string) bool { return strings.EqualFold(strings.TrimSpace(c), "news") }) {
			continue
		}
		d := Deal{
			Title:  html.UnescapeString(strings.TrimSpace(item.Title)),
			Source: source,
			URL:    strings.TrimSpace(item.Link),
		}

		// Parse published date (RFC 1123/RFC 2822 variants).
		d.Published = parseRSSDate(item.PubDate)

		// Extract summary from description (strip HTML).
		text := stripHTML(item.Description)
		d.Summary = text
		if len(d.Summary) > 200 {
			d.Summary = d.Summary[:200] + "..."
		}

		// Extract price and route from title. Some feeds give the price only
		// in the text; an entry without any price is an article, not an offer.
		extractPriceAndRoute(&d)
		if d.Price <= 0 {
			if m := textPrice.FindStringSubmatch(text); m != nil {
				d.Price, d.Currency = extractPrice(m[1])
			}
		}
		if d.Price <= 0 {
			continue
		}

		// Extract additional metadata from categories.
		extractFromCategories(&d, item.Categories)

		// Extract date range from description.
		extractDateRange(&d, item.Description)

		// Classify deal type (uses title + categories).
		classifyDeal(&d)

		deals = append(deals, d)
	}

	return deals, nil
}

// --- Price and route extraction ---

// Regex patterns for extracting price, origin, destination from RSS titles.
var (
	// amount is plain or grouped by comma or dot, with optional decimals.
	amount = `((?:\d{1,3}(?:[.,]\d{3})+|\d+)(?:[.,]\d{1,2})?)`
	// "$299", "US$199" or "CA$450"
	dollarPrice = regexp.MustCompile(`(US|CA|AU|NZ|HK|SG)?\$\s*` + amount)
	// "EUR 595" or "EUR595"
	codePrice = regexp.MustCompile(`(?i)(EUR|GBP|CHF|SEK|NOK|DKK|PLN|CZK)\s*` + amount)
	// "595 EUR"
	priceCode  = regexp.MustCompile(amount + `\s*(EUR|GBP|CHF|SEK|NOK|DKK|PLN|CZK)`)
	poundPrice = regexp.MustCompile(`£\s*` + amount)
	// textPrice finds the price an offer's text names: "from £193",
	// "starting at just 99€".
	textPrice = regexp.MustCompile(`(?i)\b(?:from|starting at|starts? at|only|just)\s+(?:only\s+|just\s+|around\s+)?((?:[A-Z]{2})?[£€$]\s?\d[\d.,]*|\d[\d.,]*\s?[£€$])`)

	// euroAmountPart is a euro amount: plain, or grouped by space, no-break
	// space, narrow no-break space, dot or comma, with optional decimals.
	euroAmountPart = `((?:\d{1,3}(?:[ \x{00a0}\x{202f}.,]\d{3})+|\d+)(?:[.,]\d{1,2})?)`
	// euroAfterSign reads the amount right after a "€"; group 1 is the gap.
	euroAfterSign = regexp.MustCompile(`^([\s\x{00a0}\x{202f}]*)` + euroAmountPart)
	// euroBeforeSign reads the amount right before a "€"; group 2 is the gap.
	euroBeforeSign = regexp.MustCompile(euroAmountPart + `([\s\x{00a0}\x{202f}]*)$`)

	// placeName is up to four capitalised words: "Rome", "Ho Chi Minh City",
	// "Rio de Janeiro".
	placeName = `(\p{Lu}[\p{L}'’-]*(?:\s+(?:(?:de|del|da|do|di|la|las|los)\s+)?\p{Lu}[\p{L}'’-]*){0,3})`
	routeTo   = regexp.MustCompile(placeName + `\s+(?i:to)\s+(?:the\s+)?` + placeName)

	// "HEL-NRT"
	routeDash = regexp.MustCompile(`\b([A-Z]{3})\s*[-–]\s*([A-Z]{3})\b`)

	// Airlines in titles
	airlinePattern = regexp.MustCompile(`(?i)\b(Finnair|Lufthansa|Ryanair|easyJet|Norwegian|SAS|KLM|British Airways|Air France|Swiss|TAP|Wizz Air|Vueling|Eurowings|Iberia|Turkish Airlines|Emirates|Qatar Airways|Singapore Airlines|ANA|JAL|Delta|United|American Airlines|JetBlue|Southwest|Spirit|Frontier|Alaska Airlines|Air Canada|WestJet)\b`)

	// Category route pattern: "City, Country → City, Country"
	categoryRoutePattern = regexp.MustCompile(`^(.+?)\s*→\s*(.+)$`)

	// Date range pattern in descriptions: "April 2026 to January 2027" or "from May to September 2026"
	dateRangePatterns = []*regexp.Regexp{
		// "April 2026 to January 2027" or "April 2026 – January 2027"
		regexp.MustCompile(`(?i)((?:January|February|March|April|May|June|July|August|September|October|November|December)\s+\d{4})\s+(?:to|–|-|through)\s+((?:January|February|March|April|May|June|July|August|September|October|November|December)\s+\d{4})`),
		// "from May to September 2026"
		regexp.MustCompile(`(?i)from\s+((?:January|February|March|April|May|June|July|August|September|October|November|December))\s+(?:to|–|-|through)\s+((?:January|February|March|April|May|June|July|August|September|October|November|December)\s+\d{4})`),
	}

	// Stop patterns in titles or categories.
	stopPattern = regexp.MustCompile(`(?i)\b(non-?stop|nonstop|direct|1\s*stop|2\s*stops?)\b`)

	// Cabin class patterns in titles or categories.
	cabinPattern = regexp.MustCompile(`(?i)\b(economy|premium economy|business class|business|first class|first)\b`)
)

// euroAmount returns the first positive amount bound to a "€" in title. At
// each sign the amount after it ("€299") and the one before it ("299 €")
// compete: the one with less space between it and the sign wins, the amount
// before the sign on a tie (European style writes "299 €"). So "Paris 2027
// €299" is 299 and "299 € 3 nights" is 299. A sign whose bound amount is zero
// ("0 € deposit") is skipped for the next sign.
func euroAmount(title string) float64 {
	for i := 0; i < len(title); {
		j := strings.Index(title[i:], "€")
		if j < 0 {
			return 0
		}
		at := i + j
		next := at + len("€")
		after := euroAfterSign.FindStringSubmatch(title[next:])
		// Only a short window before the sign can hold its amount; scanning
		// the whole prefix at every sign would be quadratic. The window never
		// starts inside a number, which would cut it short.
		from := max(0, at-40)
		for from > 0 && from < at && strings.ContainsRune("0123456789.,", rune(title[from-1])) {
			from++
		}
		before := euroBeforeSign.FindStringSubmatch(title[from:at])
		// Spacing is compared in characters: a no-break space is one gap
		// like a plain space, though it takes two bytes.
		var amount string
		switch {
		case after != nil && (before == nil || utf8.RuneCountInString(after[1]) < utf8.RuneCountInString(before[2])):
			amount = after[2]
		case before != nil:
			amount = before[1]
		}
		if v := parseGroupedAmount(amount); v > 0 {
			return v
		}
		i = next
	}
	return 0
}

// parseGroupedAmount reads "1,299", "1.299", "9,50" or "57". A final separator
// followed by exactly three digits groups thousands; otherwise it is the
// decimal point.
func parseGroupedAmount(s string) float64 {
	s = strings.NewReplacer(" ", "", "\u00a0", "", "\u202f", "").Replace(s)
	last := strings.LastIndexAny(s, ".,")
	if last == -1 {
		return parseFloat(s)
	}
	digits := strings.NewReplacer(".", "", ",", "")
	if len(s)-last-1 == 3 {
		return parseFloat(digits.Replace(s))
	}
	return parseFloat(digits.Replace(s[:last]) + "." + s[last+1:])
}

// extractPrice returns the first price in text and its currency code, or zero.
func extractPrice(text string) (float64, string) {
	if m := dollarPrice.FindStringSubmatch(text); m != nil {
		country := m[1]
		if country == "" {
			country = "US"
		}
		return parseGroupedAmount(m[2]), country + "D"
	}
	if m := codePrice.FindStringSubmatch(text); m != nil {
		return parseGroupedAmount(m[2]), strings.ToUpper(m[1])
	}
	if m := priceCode.FindStringSubmatch(text); m != nil {
		return parseGroupedAmount(m[1]), m[2]
	}
	if m := poundPrice.FindStringSubmatch(text); m != nil {
		return parseGroupedAmount(m[1]), "GBP"
	}
	if v := euroAmount(text); v > 0 {
		return v, "EUR"
	}
	return 0, ""
}

// regions are holiday places that are neither a country nor a city with an
// airport of that name.
var regions = []string{
	"algarve", "bali", "balearic islands", "canary islands", "caribbean", "corsica", "crete", "cyclades",
	"england", "hawaii", "lapland", "sardinia", "scotland", "sicily", "tuscany", "uae", "uk", "usa", "wales",
}

// countryNames holds the country names in lower case.
var countryNames = sync.OnceValue(func() map[string]bool {
	names := make(map[string]bool, len(models.CountryNames))
	for _, n := range models.CountryNames {
		names[strings.ToLower(n)] = true
	}
	return names
})

func isPlace(name string) bool {
	low := strings.ToLower(name)
	return len(models.ResolveCityToAirports(name)) > 0 || countryNames()[low] || slices.Contains(regions, low)
}

func isAirport(code string) bool {
	_, ok := models.LookupAirport(code)
	return ok
}

// placeAtStart returns the longest known place that words begin with, or "".
func placeAtStart(words string) string {
	w := strings.Fields(words)
	for n := len(w); n > 0; n-- {
		if name := strings.Join(w[:n], " "); isPlace(name) {
			return name
		}
	}
	return ""
}

// placeAtEnd returns the longest known place that words end with, or "".
func placeAtEnd(words string) string {
	w := strings.Fields(words)
	for i := range w {
		if name := strings.Join(w[i:], " "); isPlace(name) {
			return name
		}
	}
	return ""
}

// extractPriceAndRoute parses the deal title to extract price, currency, origin, and destination.
func extractPriceAndRoute(d *Deal) {
	title := d.Title

	d.Price, d.Currency = extractPrice(title)

	if m := routeDash.FindStringSubmatch(title); m != nil && isAirport(m[1]) && isAirport(m[2]) {
		d.Origin, d.Destination = m[1], m[2]
	} else {
		for _, m := range routeTo.FindAllStringSubmatch(title, -1) {
			if from, to := placeAtEnd(m[1]), placeAtStart(m[2]); from != "" && to != "" {
				d.Origin, d.Destination = from, to
				break
			}
		}
	}

	// Extract airline.
	if m := airlinePattern.FindStringSubmatch(title); m != nil {
		d.Airline = m[1]
	}
}

// extractFromCategories parses RSS <category> tags for route, airline, stops,
// cabin class, and deal type metadata.
func extractFromCategories(d *Deal, categories []string) {
	for _, cat := range categories {
		cat = strings.TrimSpace(cat)
		if cat == "" {
			continue
		}

		// Route: "Burbank, USA → Vancouver, Canada"
		if m := categoryRoutePattern.FindStringSubmatch(cat); m != nil {
			from, to := extractCityFromRoute(m[1]), extractCityFromRoute(m[2])
			if d.Origin == "" && isPlace(from) {
				d.Origin = from
			}
			if d.Destination == "" && isPlace(to) {
				d.Destination = to
			}
			continue
		}

		// Airline name (reuse the same pattern used for titles).
		if d.Airline == "" {
			if m := airlinePattern.FindStringSubmatch(cat); m != nil {
				d.Airline = m[1]
				continue
			}
		}

		// Stops: "Non-stop", "1 Stop"
		if d.Stops == "" {
			if m := stopPattern.FindStringSubmatch(cat); m != nil {
				d.Stops = normalizeStops(m[1])
				continue
			}
		}

		// Cabin class: "Business Class", "Economy"
		if d.CabinClass == "" {
			if m := cabinPattern.FindStringSubmatch(cat); m != nil {
				d.CabinClass = normalizeCabin(m[1])
				continue
			}
		}

		// Deal type metadata from categories.
		lower := strings.ToLower(cat)
		switch lower {
		case "error fare", "mistake fare":
			if d.Type == "" {
				d.Type = "error_fare"
			}
		case "deal", "flight deal":
			// don't override a more specific type
		}
	}

	// Also extract stops and cabin from the title if not found in categories.
	if d.Stops == "" {
		if m := stopPattern.FindStringSubmatch(d.Title); m != nil {
			d.Stops = normalizeStops(m[1])
		}
	}
	if d.CabinClass == "" {
		if m := cabinPattern.FindStringSubmatch(d.Title); m != nil {
			d.CabinClass = normalizeCabin(m[1])
		}
	}
}

// extractCityFromRoute extracts the city name from a route component like
// "Burbank, USA" -> "Burbank" or "New York, USA" -> "New York".
func extractCityFromRoute(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, ","); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

// normalizeStops normalizes stop descriptions to a consistent format.
func normalizeStops(s string) string {
	lower := strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.Contains(lower, "nonstop") || strings.Contains(lower, "non-stop") || lower == "direct":
		return "nonstop"
	case strings.Contains(lower, "1"):
		return "1 stop"
	case strings.Contains(lower, "2"):
		return "2 stops"
	default:
		return lower
	}
}

// normalizeCabin normalizes cabin class descriptions.
func normalizeCabin(s string) string {
	lower := strings.ToLower(strings.TrimSpace(s))
	switch {
	case strings.HasPrefix(lower, "first"):
		return "first"
	case strings.HasPrefix(lower, "business"):
		return "business"
	case strings.HasPrefix(lower, "premium"):
		return "premium_economy"
	default:
		return "economy"
	}
}

// extractDateRange looks for travel date ranges in the RSS description text.
func extractDateRange(d *Deal, description string) {
	text := stripHTML(description)
	for _, pat := range dateRangePatterns {
		if m := pat.FindStringSubmatch(text); m != nil {
			d.DateRange = m[1] + " to " + m[2]
			return
		}
	}
}

// classifyDeal sets the deal Type based on title keywords.
// Does not overwrite a type already set from categories.
func classifyDeal(d *Deal) {
	lower := strings.ToLower(d.Title)
	titleType := "deal"
	switch {
	case strings.Contains(lower, "error fare") || strings.Contains(lower, "mistake fare"):
		titleType = "error_fare"
	case strings.Contains(lower, "flash sale") || strings.Contains(lower, "flash deal"):
		titleType = "flash_sale"
	case strings.Contains(lower, "package") || strings.Contains(lower, "hotel +") || strings.Contains(lower, "holiday"):
		titleType = "package"
	}

	// Title-derived type wins if it's more specific than "deal", or if no type set yet.
	if d.Type == "" || titleType != "deal" {
		d.Type = titleType
	}
}

// --- Helpers ---

func parseFloat(s string) float64 {
	var f float64
	_, _ = fmt.Sscanf(s, "%f", &f)
	return math.Round(f*100) / 100
}

func parseRSSDate(s string) time.Time {
	s = strings.TrimSpace(s)
	formats := []string{
		time.RFC1123Z,
		time.RFC1123,
		"Mon, 02 Jan 2006 15:04:05 -0700",
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"Mon, 02 Jan 2006 15:04:05 MST",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02T15:04:05Z",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

func stripHTML(s string) string {
	s = htmlTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	// Collapse whitespace.
	parts := strings.Fields(s)
	return strings.Join(parts, " ")
}
