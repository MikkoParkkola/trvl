package hotels

// Blueground mid-term furnished-apartment provider.
//
// Blueground (https://www.theblueground.com) lists professionally-managed
// furnished apartments for monthly stays across Europe / US / MENA.
//
// Unauthenticated feasibility (recon-verified live 2026-06-18, Tier-B):
//   - Plain Go HTTP with a desktop Chrome UA; no cookie/CAPTCHA. MUST route
//     through providers.Tier1Client: a non-browser TLS fingerprint is 301'd to
//     the homepage, so the standard library client cannot read listing pages.
//
// CONTRACT SURPRISES vs the original spec (verified against captured fixtures):
//   - List URL is /furnished-apartments-{city}-{country} (e.g.
//     "furnished-apartments-athens-greece"), NOT /m/furnished-apartments/{city}-{ISO3};
//     the /m/ path 301s to the homepage.
//   - Per-listing data is in window.__INITIAL_STATE__
//     (.properties.allProperties.main[]), NOT a JSON-LD ItemList. The JSON-LD
//     Apartment blocks carry lat/lon but no price.
//   - Price is NOT on the list page (baseRent/rent amount are 0 there). It lives
//     on the detail page (/p/furnished-apartments/{id}) as "lowestRent":{amount,
//     currency}, alongside "minStayMonths". So a 2nd hop is required for PRICE
//     (and minStay), while lat/lon/sqm/beds/address come from the list page.
//
// To bound cost, only the top-N (blueGroundDetailLimit) list properties get the
// detail hop; the rest are dropped (logged) since a result without a price is
// not comparable.
//
// Property -> models.HotelResult:
//   code/path        -> HotelID + url (https://www.theblueground.com/{path})
//   name             -> Name
//   address.lat/lng  -> Lat / Lon
//   address fields   -> Address / Neighborhood
//   lotSize          -> sqm (folded into Description)
//   bedrooms         -> bed count (folded into Description)
//   lowestRent       -> Price / Currency      (detail hop)
//   minStayMonths    -> Description note       (detail hop)

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/providers"
	"golang.org/x/text/unicode/norm"
	"golang.org/x/time/rate"
)

var bluegroundEnabled = true

var bluegroundBaseURL = "https://www.theblueground.com"

const bluegroundUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " +
	"AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

// bluegroundDetailLimit caps the number of per-listing detail hops per search.
var bluegroundDetailLimit = 8

var bluegroundLimiter = rate.NewLimiter(rate.Every(500*time.Millisecond), 2)

var bluegroundClient providers.Fetcher
var bluegroundClientOnce sync.Once

func bluegroundFetcher() providers.Fetcher {
	if bluegroundClient != nil {
		return bluegroundClient
	}
	bluegroundClientOnce.Do(func() {
		if c, err := providers.NewTier1Client(); err == nil {
			bluegroundClient = c
		}
	})
	return bluegroundClient
}

var bluegroundStateRe = regexp.MustCompile(
	`(?s)window\.__INITIAL_STATE__\s*=\s*(\{.*?\})\s*;?\s*</script>`)
var bluegroundLowestRentRe = regexp.MustCompile(
	`"lowestRent"\s*:\s*\{\s*"amount"\s*:\s*([0-9]+(?:\.[0-9]+)?)\s*,\s*"currency"\s*:\s*"([A-Z]{3})"`)
var bluegroundMinStayRe = regexp.MustCompile(`"minStayMonths"\s*:\s*([0-9]+)`)

// ---- list-page state types (only the fields we consume) ----

type bluegroundState struct {
	Properties struct {
		AllProperties struct {
			Main []bluegroundProperty `json:"main"`
		} `json:"allProperties"`
	} `json:"properties"`
}

type bluegroundProperty struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Bedrooms int     `json:"bedrooms"`
	LotSize  float64 `json:"lotSize"`
	Address  struct {
		Building string  `json:"building"`
		Lng      float64 `json:"lng"`
		Lat      float64 `json:"lat"`
		City     string  `json:"city"`
		Area     string  `json:"area"`
	} `json:"address"`
}

// SearchBlueground searches Blueground for monthly furnished apartments. It is
// non-fatal by contract. Returns nil, nil when disabled (test mode).
func SearchBlueground(ctx context.Context, location string, opts HotelSearchOptions) ([]models.HotelResult, error) {
	if !bluegroundEnabled {
		return nil, nil
	}
	if strings.TrimSpace(location) == "" {
		return nil, fmt.Errorf("blueground: location is required")
	}
	slug, ok := bluegroundSlug(location)
	if !ok {
		return nil, fmt.Errorf("blueground: %q is not a Blueground market: %w", location, models.ErrNotApplicable)
	}

	slog.Debug("blueground search", "location", location, "slug", slug)
	body, err := bluegroundGet(ctx, bluegroundBaseURL+"/"+slug)
	if err != nil {
		return nil, fmt.Errorf("blueground fetch: %w", err)
	}
	props, err := parseBluegroundList(body)
	if err != nil {
		return nil, fmt.Errorf("blueground parse: %w", err)
	}

	results := make([]models.HotelResult, 0, len(props))
	for i, p := range props {
		if i >= bluegroundDetailLimit {
			slog.Debug("blueground detail-hop limit reached", "limit", bluegroundDetailLimit, "dropped", len(props)-i)
			break
		}
		h := bluegroundBaseResult(p)
		// Detail hop for price + minStay.
		if dbody, derr := bluegroundGet(ctx, bluegroundDetailURL(p.Path)); derr == nil {
			price, currency, minStay := parseBluegroundDetail(dbody)
			if price > 0 {
				h.Price = price
				h.PriceBasis = models.PriceBasisMonthly // lowestRent is a monthly rent
				if currency != "" {
					h.Currency = currency
				}
				h.Sources = []models.PriceSource{{
					Provider:   "blueground",
					Price:      price,
					Currency:   h.Currency,
					BookingURL: h.BookingURL,
					PriceBasis: models.PriceBasisMonthly,
				}}
			}
			if minStay > 0 {
				h.Description = h.Description + fmt.Sprintf(" · %d-month min", minStay)
			}
		} else {
			slog.Debug("blueground detail hop failed", "path", logredact.Path(p.Path), "error", logredact.Err(derr))
		}
		if h.Price <= 0 {
			continue // not comparable without a price
		}
		results = append(results, h)
	}
	slog.Debug("blueground results", "location", location, "count", len(results))
	return results, nil
}

// bluegroundCountryISO2 maps full country names (the trailing token of a
// "City, Country" location) to the ISO 3166-1 alpha-2 code Blueground now uses
// in its requested listing slugs. Blueground may canonicalize that URL to a
// full-country path (for example, athens-gr to athens-greece); the response URL
// validator accepts only aliases that preserve both the exact city and country.
// Covers Blueground's served markets; unmapped countries fall through to the
// verbatim token.
var bluegroundCountryISO2 = map[string]string{
	"usa": "us", "united states": "us", "united states of america": "us",
	"uk": "gb", "united kingdom": "gb", "england": "gb",
	"france": "fr", "germany": "de", "austria": "at", "luxembourg": "lu",
	"switzerland": "ch", "belgium": "be", "italy": "it", "netherlands": "nl",
	"norway": "no", "sweden": "se", "croatia": "hr", "poland": "pl",
	"denmark": "dk", "cyprus": "cy", "malta": "mt", "romania": "ro",
	"hungary": "hu", "iceland": "is", "ireland": "ie", "latvia": "lv",
	"algeria": "dz", "greece": "gr", "portugal": "pt", "spain": "es",
	"turkey": "tr", "türkiye": "tr", "mexico": "mx", "czechia": "cz",
	"czech republic": "cz", "uae": "ae", "united arab emirates": "ae",
	"saudi arabia": "sa", "egypt": "eg", "japan": "jp", "israel": "il",
}

// bluegroundMarket is one city Blueground rents in: its code in Blueground's
// sitemap index, its canonical listing page, its ISO-3166 alpha-2 country, and
// the regions a user or geocoder may put after the city ("Austin, TX",
// "Paris, Île-de-France").
type bluegroundMarket struct {
	code    string
	slug    string
	country string
	regions []string
}

// bluegroundMarkets holds the 22 markets in Blueground's sitemap index
// (https://www.theblueground.com/sitemap.xml, read 2026-12-02), keyed by city
// token, with the page names Blueground itself links to. Refresh it from that
// index when Blueground opens or closes a city (TestLiveBluegroundMarkets-
// MatchSitemap reports the difference): a city missing here is reported as
// not served without any request.
var bluegroundMarkets = map[string]bluegroundMarket{
	"athens":        {"ath", "furnished-apartments-athens-greece", "gr", []string{"attica", "attiki"}},
	"austin":        {"atx", "furnished-apartments-austin-tx", "us", []string{"tx", "texas", "travis-county"}},
	"basel":         {"bsl", "furnished-apartments-basel-ch", "ch", []string{"bs", "basel-stadt", "basel-city"}},
	"berlin":        {"ber", "furnished-apartments-berlin-de", "de", nil},
	"boston":        {"bos", "furnished-apartments-boston-usa", "us", []string{"ma", "massachusetts", "suffolk-county"}},
	"cairo":         {"cai", "furnished-apartments-cairo-egypt", "eg", []string{"cairo-governorate"}},
	"chicago":       {"chi", "furnished-apartments-chicago-usa", "us", []string{"il", "illinois", "cook-county"}},
	"denver":        {"den", "furnished-apartments-denver-usa", "us", []string{"co", "colorado", "denver-county"}},
	"los-angeles":   {"lax", "furnished-apartments-los-angeles-usa", "us", []string{"ca", "california", "los-angeles-county"}},
	"miami":         {"mia", "furnished-apartments-miami-fl", "us", []string{"fl", "florida", "miami-dade-county"}},
	"new-york":      {"nyc", "furnished-apartments-new-york-usa", "us", []string{"ny", "new-york", "manhattan"}},
	"paris":         {"par", "furnished-apartments-paris-fr", "fr", []string{"ile-de-france", "idf"}},
	"prague":        {"prg", "furnished-apartments-prague-cz", "cz", []string{"hlavni-mesto-praha", "praha"}},
	"riyadh":        {"ruh", "furnished-apartments-riyadh-saudi-arabia", "sa", []string{"riyadh-province"}},
	"san-diego":     {"san", "furnished-apartments-san-diego-usa", "us", []string{"ca", "california", "san-diego-county"}},
	"san-francisco": {"sfo", "furnished-apartments-san-francisco-bay-area-usa", "us", []string{"ca", "california", "bay-area"}},
	"seattle":       {"sea", "furnished-apartments-seattle-usa", "us", []string{"wa", "washington", "king-county"}},
	"tel-aviv":      {"tlv", "furnished-apartments-tel-aviv-israel", "il", []string{"tel-aviv-district"}},
	"tokyo":         {"tyo", "furnished-apartments-tokyo", "jp", []string{"tokyo-to"}},
	"vienna":        {"vie", "furnished-apartments-vienna-at", "at", []string{"wien"}},
	"washington":    {"wdc", "furnished-apartments-washington-dc-usa", "us", []string{"dc", "district-of-columbia"}},
	"zurich":        {"zrh", "furnished-apartments-zurich-ch", "ch", []string{"zh"}},
}

// bluegroundCityAliases maps other names users type to a market key. Local
// city names (Wien, Praha) are already turned into English upstream.
var bluegroundCityAliases = map[string]string{
	"new-york-city": "new-york", "nyc": "new-york",
	"san-francisco-bay-area": "san-francisco",
	"washington-dc":          "washington", "dc": "washington",
	"tel-aviv-yafo": "tel-aviv",
}

// accepts reports whether a qualifier typed after the city fits this market:
// blank, the city's own name ("Tokyo, Tokyo"), its country, or one of its
// listed regions. Anything else ("Paris, Ontario", "Paris, Texas") may be
// another place of the same name, and a wrong-country result is worse than a
// missing one, so it rules the market out.
func (m bluegroundMarket) accepts(city, qualifier string) bool {
	if strings.TrimSpace(qualifier) == "" {
		return true
	}
	q := bluegroundToken(qualifier)
	if q == city || bluegroundCityAliases[q] == city || q == m.country || bluegroundCountries[q] == m.country {
		return q != ""
	}
	return slices.Contains(m.regions, q)
}

// bluegroundCountries maps a country token (an ISO code, trvl's English
// country name, or a common alternative such as "usa" or "uk") to its
// lowercase ISO code.
var bluegroundCountries = func() map[string]string {
	countries := make(map[string]string, 2*len(models.CountryNames)+len(bluegroundCountryISO2))
	for code, name := range models.CountryNames {
		iso := strings.ToLower(code)
		countries[iso] = iso
		countries[bluegroundToken(name)] = iso
	}
	for name, iso := range bluegroundCountryISO2 {
		countries[bluegroundToken(name)] = iso
	}
	return countries
}()

// bluegroundSlug picks the listing page for a location such as "Athens",
// "Athens, Greece" or "Austin, TX". ok is false when the location is not one
// of Blueground's markets; no page is guessed for other cities, so a 404 on a
// market page stays a failure (unexpected status) rather than "not served".
func bluegroundSlug(location string) (slug string, ok bool) {
	parts := strings.Split(location, ",")
	key := bluegroundToken(parts[0])
	if alias, found := bluegroundCityAliases[key]; found {
		key = alias
	}
	m, found := bluegroundMarkets[key]
	if !found {
		return "", false
	}
	for _, q := range parts[1:] {
		if !m.accepts(key, q) {
			return "", false
		}
	}
	return m.slug, true
}

// bluegroundFold covers letters that do not split into a base letter and an
// accent mark; every other accent is stripped by the NFD pass in
// bluegroundToken, so "Zürich" and "Hlavní město" keep all their letters.
var bluegroundFold = strings.NewReplacer("ø", "o", "æ", "ae", "ł", "l", "đ", "d", "ß", "ss")

// bluegroundToken slugifies a single free-text token to lowercase hyphenated
// ASCII (dropping accents/punctuation).
func bluegroundToken(s string) string {
	s = norm.NFD.String(bluegroundFold.Replace(strings.ToLower(strings.TrimSpace(s))))
	var b strings.Builder
	prevHyphen := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevHyphen = false
		case r == ' ' || r == ',' || r == '-' || r == '/':
			if !prevHyphen && b.Len() > 0 {
				b.WriteByte('-')
				prevHyphen = true
			}
		case r == '.':
			// Abbreviation dots vanish, so "D.C." and "U.S.A." read as dc, usa.
		}
	}
	return strings.Trim(b.String(), "-")
}

func bluegroundDetailURL(path string) string {
	return bluegroundBaseURL + "/" + strings.TrimPrefix(strings.TrimSpace(path), "/")
}

func bluegroundGet(ctx context.Context, url string) ([]byte, error) {
	if err := bluegroundLimiter.Wait(ctx); err != nil {
		return nil, fmt.Errorf("rate limiter: %w", err)
	}
	f := bluegroundFetcher()
	if f == nil {
		return nil, fmt.Errorf("no fetcher available")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", bluegroundUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	resp, err := f.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("unexpected status %d for %s", resp.StatusCode, url)
	}
	if err := validateBluegroundDestinationResponseURL(req.URL, effectiveResponseURL(resp)); err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

func validateBluegroundDestinationResponseURL(requested, effective *url.URL) error {
	if err := validateDestinationResponseURL(requested, effective); err == nil {
		return nil
	} else if requested == nil || effective == nil {
		return err
	}

	requestedCity, requestedCountry, requestedOK := splitBluegroundDestinationPath(requested.Path)
	effectiveCity, effectiveCountry, effectiveOK := splitBluegroundDestinationPath(effective.Path)
	if !requestedOK || !effectiveOK || requestedCity != effectiveCity || requestedCountry != effectiveCountry {
		return validateDestinationResponseURL(requested, effective)
	}

	canonical := *requested
	canonical.Path = effective.Path
	return validateDestinationResponseURL(&canonical, effective)
}

func splitBluegroundDestinationPath(rawPath string) (city, country string, ok bool) {
	const prefix = "/furnished-apartments-"
	slug := strings.TrimSuffix(rawPath, "/")
	slug, found := strings.CutPrefix(slug, prefix)
	if !found || slug == "" {
		return "", "", false
	}

	bestToken := ""
	bestCountry := ""
	for name, iso := range bluegroundCountryISO2 {
		for _, token := range []string{bluegroundToken(name), iso} {
			if len(token) <= len(bestToken) || !strings.HasSuffix(slug, "-"+token) {
				continue
			}
			bestToken = token
			bestCountry = iso
		}
	}
	if bestToken == "" {
		return "", "", false
	}
	city = strings.TrimSuffix(slug, "-"+bestToken)
	if city == "" {
		return "", "", false
	}
	return city, bestCountry, true
}

// parseBluegroundList extracts properties from the list page __INITIAL_STATE__.
func parseBluegroundList(html []byte) ([]bluegroundProperty, error) {
	m := bluegroundStateRe.FindSubmatch(html)
	if m == nil {
		return nil, fmt.Errorf("no __INITIAL_STATE__ found")
	}
	var state bluegroundState
	if err := json.Unmarshal(m[1], &state); err != nil {
		return nil, fmt.Errorf("decode state: %w", err)
	}
	return state.Properties.AllProperties.Main, nil
}

// bluegroundBaseResult maps a list property (sans price) to a HotelResult.
func bluegroundBaseResult(p bluegroundProperty) models.HotelResult {
	id := strings.TrimSpace(p.Code)
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = "Blueground apartment"
	}
	addrParts := make([]string, 0, 3)
	if p.Address.Area != "" {
		addrParts = append(addrParts, p.Address.Area)
	}
	if p.Address.City != "" {
		addrParts = append(addrParts, p.Address.City)
	}

	descParts := []string{"Furnished apartment"}
	if p.Bedrooms > 0 {
		descParts = append(descParts, fmt.Sprintf("%d bed", p.Bedrooms))
	}
	if p.LotSize > 0 {
		descParts = append(descParts, fmt.Sprintf("%.0f m²", p.LotSize))
	}

	return models.HotelResult{
		Name:         name,
		HotelID:      id,
		Currency:     "EUR",
		Address:      strings.Join(addrParts, ", "),
		Neighborhood: strings.TrimSpace(p.Address.Area),
		Lat:          p.Address.Lat,
		Lon:          p.Address.Lng,
		PropertyType: "apartment",
		BookingURL:   bluegroundDetailURL(p.Path),
		Description:  strings.Join(descParts, " · "),
	}
}

// parseBluegroundDetail extracts price, currency and minStay (months) from a
// detail page's embedded JSON.
func parseBluegroundDetail(html []byte) (price float64, currency string, minStayMonths int) {
	if m := bluegroundLowestRentRe.FindSubmatch(html); m != nil {
		price = parseDecimal(string(m[1]))
		currency = strings.ToUpper(string(m[2]))
	}
	if m := bluegroundMinStayRe.FindSubmatch(html); m != nil {
		minStayMonths = int(parseDecimal(string(m[1])))
	}
	return price, currency, minStayMonths
}
