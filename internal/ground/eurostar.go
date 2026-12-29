package ground

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/cookies"
	"github.com/MikkoParkkola/trvl/internal/models"
	trvlnab "github.com/MikkoParkkola/trvl/internal/nab"
	"golang.org/x/time/rate"
)

const eurostarGateway = "https://site-api.eurostar.com/gateway"

// eurostarLimiter keeps to three requests a minute in the long run. The burst of
// two lets one search ask for ordinary and Snap fares at once: with a burst of
// one, the second question of every search waited 20 seconds.
var eurostarLimiter = rate.NewLimiter(rate.Every(20*time.Second), 2)

// eurostarClient is a dedicated HTTP client for Eurostar API calls.
// Uses Chrome TLS fingerprint via utls to bypass Datadome bot detection.
var eurostarClient = batchexec.ChromeHTTPClient()

var (
	eurostarDo             = func(req *http.Request) (*http.Response, error) { return eurostarClient.Do(req) }
	eurostarFetchViaNab    = fetchEurostarViaNab
	eurostarBrowserCookies = cookies.BrowserCookiesContext
)

type eurostarHeader struct {
	name  string
	value string
}

// EurostarStation holds metadata for a Eurostar station.
type EurostarStation struct {
	UIC     string
	Name    string
	City    string
	Country string
}

// eurostarStations maps lowercase city name to station info.
var eurostarStations = map[string]EurostarStation{
	"london": {
		UIC: "7015400", Name: "London St Pancras", City: "London", Country: "GB",
	},
	"paris": {
		UIC: "8727100", Name: "Paris Gare du Nord", City: "Paris", Country: "FR",
	},
	"brussels": {
		UIC: "8814001", Name: "Brussels Midi", City: "Brussels", Country: "BE",
	},
	"amsterdam": {
		UIC: "8400058", Name: "Amsterdam Centraal", City: "Amsterdam", Country: "NL",
	},
	"rotterdam": {
		UIC: "8400530", Name: "Rotterdam Centraal", City: "Rotterdam", Country: "NL",
	},
	"cologne": {
		UIC: "8015458", Name: "Cologne Hbf", City: "Cologne", Country: "DE",
	},
	"lille": {
		UIC: "8722326", Name: "Lille Europe", City: "Lille", Country: "FR",
	},
	"antwerp": {
		UIC: "8821006", Name: "Antwerpen-Centraal", City: "Antwerp", Country: "BE",
	},
	"antwerpen": {
		UIC: "8821006", Name: "Antwerpen-Centraal", City: "Antwerp", Country: "BE",
	},
}

// LookupEurostarStation resolves a city name to a Eurostar station (case-insensitive).
func LookupEurostarStation(city string) (EurostarStation, bool) {
	s, ok := eurostarStations[strings.ToLower(strings.TrimSpace(city))]
	return s, ok
}

// eurostarSnapRoutes lists the city pairs where Eurostar Snap fares are
// available (up to 14 days before travel).
// Source: https://snap.eurostar.com/uk-en
var eurostarSnapRoutes = map[[2]string]bool{
	{"paris", "brussels"}:   true,
	{"paris", "amsterdam"}:  true,
	{"paris", "rotterdam"}:  true,
	{"paris", "cologne"}:    true,
	{"london", "brussels"}:  true,
	{"london", "paris"}:     true,
	{"london", "lille"}:     true,
	{"london", "amsterdam"}: true,
	{"london", "rotterdam"}: true,
}

// HasEurostarSnapRoute returns true if the city pair is a Snap route
// (checked in both directions).
func HasEurostarSnapRoute(from, to string) bool {
	a := strings.ToLower(strings.TrimSpace(from))
	b := strings.ToLower(strings.TrimSpace(to))
	return eurostarSnapRoutes[[2]string{a, b}] || eurostarSnapRoutes[[2]string{b, a}]
}

func eurostarRequestHeaders(cookieHeader string) []eurostarHeader {
	headers := []eurostarHeader{
		{name: "Content-Type", value: "application/json"},
		{name: "Accept", value: "*/*"},
		{name: "Accept-Language", value: "en-GB,en;q=0.9"},
		{name: "Origin", value: "https://www.eurostar.com"},
		{name: "Referer", value: "https://www.eurostar.com/"},
		{name: "User-Agent", value: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"},
		{name: "x-platform", value: "web"},
		{name: "x-market-code", value: "uk"},
	}
	if cookieHeader != "" {
		headers = append(headers, eurostarHeader{name: "Cookie", value: cookieHeader})
	}
	return headers
}

func applyEurostarHeaders(req *http.Request, cookieHeader string) {
	for _, header := range eurostarRequestHeaders(cookieHeader) {
		req.Header.Set(header.name, header.value)
	}
}

// HasEurostarRoute returns true if both cities have Eurostar stations.
func HasEurostarRoute(from, to string) bool {
	_, fromOK := LookupEurostarStation(from)
	_, toOK := LookupEurostarStation(to)
	return fromOK && toOK
}

// eurostarGQLBody is the full GraphQL request body sent to the Eurostar gateway.
type eurostarGQLBody struct {
	OperationName string                 `json:"operationName"`
	Variables     map[string]interface{} `json:"variables"`
	Query         string                 `json:"query"`
}

// eurostarBuildBody builds the cheapestFaresSearch GraphQL request body.
// If snapOnly is true, uses productFamiliesSearch: ["SNAP"] to filter for
// Eurostar Snap last-minute deals (released ~1 week before travel).
// Regular fares use ["PUB_STANDARD", "RED_PUB_STANDARD"].
func eurostarBuildBody(originUIC, destUIC, startDate, endDate, currency string, snapOnly bool) ([]byte, error) {
	productFamilies := []string{"PUB_STANDARD", "RED_PUB_STANDARD"}
	if snapOnly {
		productFamilies = []string{"SNAP"}
	}
	variables := map[string]interface{}{
		"cheapestFaresLists": []map[string]string{{
			"origin":      originUIC,
			"destination": destUIC,
			"startDate":   startDate,
			"endDate":     endDate,
			"journeyType": "RETURN",
			"direction":   "OUTBOUND",
		}},
		"currency":              strings.ToUpper(currency),
		"numberOfPassenger":     1,
		"productFamiliesSearch": productFamilies,
	}
	body := eurostarGQLBody{
		OperationName: "cheapestFaresSearch",
		Variables:     variables,
		Query:         `query cheapestFaresSearch($numberOfPassenger: Int, $productFamiliesSearch: [String!], $currency: Currency!, $cheapestFaresLists: [CheapestFaresList!]!) { cheapestFaresSearch(numberOfPassenger: $numberOfPassenger, productFamiliesSearch: $productFamiliesSearch, currency: $currency, cheapestFaresLists: $cheapestFaresLists) { cheapestFares { date price __typename } __typename } }`,
	}
	return json.Marshal(body)
}

// eurostarGQLResponse is the expected GraphQL response structure.
type eurostarGQLResponse struct {
	Data struct {
		CheapestFaresSearch []struct {
			CheapestFares []struct {
				Date  string  `json:"date"`
				Price float64 `json:"price"`
			} `json:"cheapestFares"`
		} `json:"cheapestFaresSearch"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// SearchEurostar searches Eurostar for cheapest fares between two cities.
// from/to are city names (e.g. "London", "Paris"). startDate and endDate are YYYY-MM-DD.
// If snapOnly is true, filters for Eurostar Snap last-minute deals only.
func SearchEurostar(ctx context.Context, from, to, startDate, endDate, currency string, snapOnly bool) ([]models.GroundRoute, error) {
	fromStation, ok := LookupEurostarStation(from)
	if !ok {
		return nil, fmt.Errorf("no Eurostar station for %q: %w", from, models.ErrNotApplicable)
	}
	toStation, ok := LookupEurostarStation(to)
	if !ok {
		return nil, fmt.Errorf("no Eurostar station for %q: %w", to, models.ErrNotApplicable)
	}

	if currency == "" {
		currency = "GBP"
	}

	body, err := eurostarBuildBody(fromStation.UIC, toStation.UIC, startDate, endDate, currency, snapOnly)
	if err != nil {
		return nil, fmt.Errorf("eurostar marshal query: %w", err)
	}

	// Wait for rate limiter.
	if err := eurostarLimiter.Wait(ctx); err != nil {
		return nil, fmt.Errorf("eurostar rate limiter: %w", err)
	}

	// newEurostarRequest builds a POST request with standard Eurostar headers.
	// cookieHeader is optional; pass "" to omit.
	newEurostarRequest := func(cookieHeader string) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, eurostarGateway, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		applyEurostarHeaders(req, cookieHeader)
		return req, nil
	}

	slog.Debug("eurostar search", "from", fromStation.City, "to", toStation.City,
		"start", startDate, "end", endDate, "snap", snapOnly)

	req, err := newEurostarRequest("")
	if err != nil {
		return nil, err
	}

	resp, err := eurostarDo(req)
	if err != nil {
		return nil, fmt.Errorf("eurostar search: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusForbidden {
		firstBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = firstBody // consumed for logging; body closed by defer

		// Attempt retry with browser cookies.
		cookieHeader := cookies.HeaderIfPermitted(eurostarBrowserCookies(ctx, "eurostar.com"))
		if cookieHeader != "" {
			slog.Debug("retrying eurostar with browser cookies")
			req2, err2 := newEurostarRequest(cookieHeader)
			if err2 != nil {
				return nil, fmt.Errorf("eurostar retry build: %w", err2)
			}
			resp2, err2 := eurostarDo(req2)
			if err2 != nil {
				return nil, fmt.Errorf("eurostar retry: %w", err2)
			}
			defer func() { _ = resp2.Body.Close() }()
			if resp2.StatusCode == http.StatusOK {
				body2, err3 := io.ReadAll(io.LimitReader(resp2.Body, 1024*1024))
				if err3 != nil {
					return nil, fmt.Errorf("eurostar read (cookie retry): %w", err3)
				}
				return parseEurostarSearchResponse(body2, fromStation, toStation, currency, snapOnly)
			}
			// Cookie retry did not yield 200; log and fall through to 403 error.
			retryBody, _ := io.ReadAll(io.LimitReader(resp2.Body, 512))
			slog.Debug("eurostar cookie retry non-200", "status", resp2.StatusCode, "body", string(retryBody))
		}

		if nRoutes, nErr := eurostarFetchViaNab(ctx, body, fromStation, toStation, currency, snapOnly); nErr == nil && len(nRoutes) > 0 {
			return nRoutes, nil
		} else if nErr != nil && !errors.Is(nErr, trvlnab.ErrNotAvailable) {
			slog.Debug("eurostar nab fallback failed", "err", logredact.Err(nErr))
		}

		isCaptcha, captchaURL := cookies.IsCaptchaResponse(http.StatusForbidden, firstBody)
		if isCaptcha {
			slog.Warn("eurostar requires browser verification", "captcha_url", logredact.URL(captchaURL))
		}
		return nil, fmt.Errorf("eurostar search: HTTP 403: %s", firstBody)
	}

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("eurostar search: HTTP %d: %s", resp.StatusCode, respBody)
	}

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return nil, fmt.Errorf("eurostar read body: %w", err)
	}
	return parseEurostarSearchResponse(rawBody, fromStation, toStation, currency, snapOnly)
}

func parseEurostarSearchResponse(
	rawBody []byte,
	fromStation, toStation EurostarStation,
	currency string,
	snapOnly bool,
) ([]models.GroundRoute, error) {
	preview := rawBody
	if len(preview) > 500 {
		preview = preview[:500]
	}
	slog.Debug("eurostar response", "body_len", len(rawBody), "body_preview", string(preview))

	var gqlResp eurostarGQLResponse
	if err := json.Unmarshal(rawBody, &gqlResp); err != nil {
		return nil, fmt.Errorf("eurostar decode: %w", err)
	}
	if len(gqlResp.Errors) > 0 {
		return nil, fmt.Errorf("eurostar graphql: %s", gqlResp.Errors[0].Message)
	}

	return buildEurostarRoutes(gqlResp, fromStation, toStation, currency, snapOnly), nil
}

func fetchEurostarViaNab(
	ctx context.Context,
	requestBody []byte,
	fromStation, toStation EurostarStation,
	currency string,
	snapOnly bool,
) ([]models.GroundRoute, error) {
	client, err := trvlnab.New()
	if err != nil {
		return nil, err
	}

	var headers []string
	for _, header := range eurostarRequestHeaders("") {
		headers = append(headers, fmt.Sprintf("%s: %s", header.name, header.value))
	}

	body, err := client.Fetch(ctx, eurostarGateway, trvlnab.FetchOptions{
		Method:  "POST",
		Body:    string(requestBody),
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}
	return parseEurostarSearchResponse(body, fromStation, toStation, currency, snapOnly)
}

// eurostarRouteDuration returns the typical journey duration in minutes for a
// Eurostar city pair. Durations are approximate scheduled times.
func eurostarRouteDuration(fromCity, toCity string) int {
	key := strings.ToLower(fromCity) + "-" + strings.ToLower(toCity)
	switch key {
	case "london-paris", "paris-london":
		return 135 // 2h 15m
	case "london-brussels", "brussels-london":
		return 120 // 2h 00m
	case "london-amsterdam", "amsterdam-london":
		return 195 // 3h 15m
	case "london-rotterdam", "rotterdam-london":
		return 180 // 3h 00m
	case "london-cologne", "cologne-london":
		return 240 // 4h 00m
	default:
		return 135 // default to London–Paris
	}
}

// buildEurostarRoutes gives one route per date: Eurostar answers with the lowest
// fare of each day and does not say which train has it.
func buildEurostarRoutes(gqlResp eurostarGQLResponse, fromStation, toStation EurostarStation, currency string, snapOnly bool) []models.GroundRoute {
	provider := "eurostar"
	if snapOnly {
		provider = "eurostar snap"
	}

	var routes []models.GroundRoute
	for _, search := range gqlResp.Data.CheapestFaresSearch {
		for _, fare := range search.CheapestFares {
			if fare.Price <= 0 {
				continue
			}

			displayDate := fare.Date
			if t, err := models.ParseDate(fare.Date); err == nil {
				displayDate = t.Format("Jan 02")
			}
			routes = append(routes, models.GroundRoute{
				Provider: provider,
				Type:     "train",
				Price:    fare.Price,
				Currency: strings.ToUpper(currency),
				Duration: eurostarRouteDuration(fromStation.City, toStation.City),
				Departure: models.GroundStop{
					City:    fromStation.City,
					Station: fromStation.Name,
					Time:    displayDate,
				},
				Arrival: models.GroundStop{
					City:    toStation.City,
					Station: toStation.Name,
					Time:    displayDate,
				},
				BookingURL: buildEurostarBookingURL(fromStation.UIC, toStation.UIC, fare.Date),
			})
		}
	}
	return routes
}

func buildEurostarBookingURL(originUIC, destUIC, date string) string {
	return fmt.Sprintf("https://www.eurostar.com/en/train-tickets?origin=%s&destination=%s&outbound=%s",
		url.QueryEscape(originUIC), url.QueryEscape(destUIC), url.QueryEscape(date))
}
