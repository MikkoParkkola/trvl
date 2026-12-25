package ground

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/MikkoParkkola/trvl/internal/atomicjson"
	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Tallink publishes its current discount codes on its offers page (robots.txt
// allows it). A card there pairs a title and the discount wording with a
// booking link whose query carries the code and the route. The page is read at
// most once a day per machine, only after a search returned a Tallink row, and
// any failure shows nothing.

const (
	tallinkOffersURL     = "https://www.tallink.com/offers"
	tallinkOffersTimeout = 3 * time.Second
	tallinkOffersTTL     = 24 * time.Hour
	tallinkOffersFailTTL = 15 * time.Minute
	tallinkOffersMaxBody = 4 << 20
	tallinkCardLookback  = 4000 // bytes of markup read before a booking link
)

// tallinkOffersMu lets one search read the page while others wait for its
// answer; tallinkOffersMem is that answer, for a home that cannot be written.
var (
	tallinkOffersMu  sync.Mutex
	tallinkOffersMem tallinkOffersCache
)

// Test seams.
var (
	tallinkOffersClient = tallinkClient
	tallinkOffersNow    = time.Now
	tallinkOffersDir    = func() string {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		return filepath.Join(home, ".trvl")
	}
)

// tallinkOffer is one parsed code with its linked route as Tallink port codes,
// and the ports its card names in words.
type tallinkOffer struct {
	Code       string   `json:"code"`
	From       string   `json:"from"`
	To         string   `json:"to"`
	Ports      []string `json:"ports,omitempty"`
	Title      string   `json:"title,omitempty"`
	Discount   string   `json:"discount,omitempty"`
	ValidUntil string   `json:"valid_until,omitempty"`
}

// covers reports whether the offer is for the route in either direction: its
// link books it, or its card names both ports ("ferry tickets to Helsinki,
// Stockholm, Tallinn and Turku" links to one route only).
func (o tallinkOffer) covers(from, to string) bool {
	return (o.From == from && o.To == to) || (o.From == to && o.To == from) ||
		(slices.Contains(o.Ports, from) && slices.Contains(o.Ports, to))
}

// tallinkOffersCache is the on-disk record of the last read attempt.
type tallinkOffersCache struct {
	FetchedAt time.Time      `json:"fetched_at"`
	OK        bool           `json:"ok"`
	Offers    []tallinkOffer `json:"offers"`
}

var (
	// Only real markup matches: the script copy of the page escapes its quotes.
	tallinkBookLinkRE = regexp.MustCompile(`href="(https://(?:book|travel)\.tallink\.com/[^"]{0,400})"`)
	tallinkCodeRE     = regexp.MustCompile(`^[A-Z0-9]{3,20}$`)
	tallinkPortRE     = regexp.MustCompile(`^[a-z]{3}$`)
	tallinkTagRE      = regexp.MustCompile(`<[^>]*>`)
	tallinkDiscountRE = regexp.MustCompile(`(?i)\b(?:save )?up to \d{1,3}%(?: discount)?|\b\d{1,3}% (?:discount|off)\b`)
	tallinkUntilRE    = regexp.MustCompile(`(?i)\btravel\b[^.]{0,40}?\b(?:until|to) (\d{1,2})\.(\d{1,2})\.(\d{4})\b`)
	tallinkTitleRE    = regexp.MustCompile(`(?s)<h3[^>]*>(.*?)</h3>`)
)

func tallinkText(markup string) string {
	visible := strings.Map(func(r rune) rune {
		if baolauHiddenRune(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, html.UnescapeString(tallinkTagRE.ReplaceAllString(markup, " ")))
	return strings.Join(strings.Fields(visible), " ")
}

// parseTallinkOffers reads every card whose booking link carries a voucher
// code and a readable route. Links without either, on other hosts, or with a
// malformed code are skipped.
func parseTallinkOffers(page []byte) []tallinkOffer {
	doc := string(page)
	var out []tallinkOffer
	seen := map[string]bool{}
	prevEnd := 0
	for _, m := range tallinkBookLinkRE.FindAllStringSubmatchIndex(doc, -1) {
		start, end := m[0], m[1]
		cardFrom := max(prevEnd, start-tallinkCardLookback, 0)
		prevEnd = end
		u, err := url.Parse(html.UnescapeString(doc[m[2]:m[3]]))
		if err != nil || (u.Host != "book.tallink.com" && u.Host != "travel.tallink.com") {
			continue
		}
		q := u.Query()
		code, from, to := q.Get("voucherId"), strings.ToLower(q.Get("from")), strings.ToLower(q.Get("to"))
		if !tallinkCodeRE.MatchString(code) || !tallinkPortRE.MatchString(from) || !tallinkPortRE.MatchString(to) {
			continue
		}
		key := code + from + to
		if seen[key] {
			continue
		}
		seen[key] = true

		// The card is the text since the previous booking link; its title is
		// the last heading in it.
		card := doc[cardFrom:start]
		o := tallinkOffer{Code: code, From: strings.ToUpper(from), To: strings.ToUpper(to)}
		if h := tallinkTitleRE.FindAllStringSubmatchIndex(card, -1); len(h) > 0 {
			last := h[len(h)-1]
			o.Title = tallinkText(card[last[2]:last[3]])
			card = card[last[1]:]
		}
		text := tallinkText(card)
		for _, p := range tallinkPorts {
			if strings.Contains(o.Title+" "+text, p.City) && !slices.Contains(o.Ports, p.Code) {
				o.Ports = append(o.Ports, p.Code)
			}
		}
		slices.Sort(o.Ports)
		o.Discount = tallinkDiscountRE.FindString(text)
		if d := tallinkUntilRE.FindAllStringSubmatch(text, -1); len(d) > 0 {
			l := d[len(d)-1]
			day, _ := strconv.Atoi(l[1])
			mon, _ := strconv.Atoi(l[2])
			yr, _ := strconv.Atoi(l[3])
			if t := time.Date(yr, time.Month(mon), day, 0, 0, 0, 0, time.UTC); t.Day() == day && int(t.Month()) == mon {
				o.ValidUntil = t.Format("2006-01-02")
			}
		}
		out = append(out, o)
	}
	return out
}

func fetchTallinkOffers(ctx context.Context) ([]tallinkOffer, error) {
	ctx, cancel := context.WithTimeout(ctx, tallinkOffersTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tallinkOffersURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html")
	resp, err := tallinkOffersClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("offers page: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, tallinkOffersMaxBody))
	if err != nil {
		return nil, err
	}
	return parseTallinkOffers(body), nil
}

// fresh reports whether the record still answers for the page: a day after a
// good read, fifteen minutes after a failed one.
func (c tallinkOffersCache) fresh(now time.Time) bool {
	ttl := tallinkOffersFailTTL
	if c.OK {
		ttl = tallinkOffersTTL
	}
	age := now.Sub(c.FetchedAt)
	return age >= 0 && age < ttl
}

// loadTallinkOffers returns the offers from memory or disk while they are
// fresh, else reads the page and records the outcome. A failure returns
// nothing. A search short of time does not start a read, and a cancelled one
// records nothing: neither says anything about the page.
func loadTallinkOffers(ctx context.Context) []tallinkOffer {
	tallinkOffersMu.Lock()
	defer tallinkOffersMu.Unlock()
	now := tallinkOffersNow()
	if tallinkOffersMem.fresh(now) {
		return tallinkOffersMem.Offers
	}
	path := ""
	if dir := tallinkOffersDir(); dir != "" {
		path = filepath.Join(dir, "tallink-offers.json")
		// #nosec G304 -- one fixed file name under the user's own ~/.trvl; no input reaches the path.
		if b, err := os.ReadFile(path); err == nil {
			var c tallinkOffersCache
			if json.Unmarshal(b, &c) == nil && c.fresh(now) {
				tallinkOffersMem = c
				return c.Offers
			}
		}
	}
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) < 2*tallinkOffersTimeout {
		return nil
	}
	offers, err := fetchTallinkOffers(ctx)
	if err != nil {
		slog.Debug("tallink offers: not read", "error", logredact.Err(err))
		if ctx.Err() != nil {
			return nil
		}
	}
	// A page that parses to nothing counts as a failed read: the layout
	// probably changed, so it is retried soon rather than trusted for a day.
	tallinkOffersMem = tallinkOffersCache{FetchedAt: now, OK: err == nil && len(offers) > 0, Offers: offers}
	if path != "" {
		if werr := atomicjson.Write(path, tallinkOffersMem); werr != nil {
			slog.Debug("tallink offers: cache not written", "error", logredact.Err(werr))
		}
	}
	return offers
}

// addOffer appends the offer unless its code is already listed.
func addOffer(list []models.GroundOffer, o models.GroundOffer) []models.GroundOffer {
	if slices.ContainsFunc(list, func(x models.GroundOffer) bool { return x.Provider == o.Provider && x.Code == o.Code }) {
		return list
	}
	return append(list, o)
}

// tallinkOffersFor returns the codes that match the searched route in either
// direction and are not past their last travel date on the given date.
func tallinkOffersFor(ctx context.Context, from, to, date string) []models.GroundOffer {
	fp, ok1 := LookupTallinkPort(from)
	tp, ok2 := LookupTallinkPort(to)
	if !ok1 || !ok2 {
		return nil
	}
	var out []models.GroundOffer
	for _, o := range loadTallinkOffers(ctx) {
		if !o.covers(fp.Code, tp.Code) {
			continue
		}
		// An offer with an end date is hidden when the travel date is unknown.
		if o.ValidUntil != "" && (len(date) != len(o.ValidUntil) || date > o.ValidUntil) {
			continue
		}
		out = addOffer(out, models.GroundOffer{
			Provider: "tallink", Code: o.Code, Title: o.Title, Discount: o.Discount,
			ValidUntil: o.ValidUntil, URL: tallinkOffersURL, Note: models.GroundOfferNote,
		})
	}
	return out
}

// attachTallinkOffers adds the matching Tallink codes to a result that holds a
// Tallink row (as headline or as a merged source). Without one it does nothing
// and sends no request.
func attachTallinkOffers(ctx context.Context, result *models.GroundSearchResult, from, to, date string) {
	has := false
	for _, r := range result.Routes {
		if isTallink(r.Provider) {
			has = true
		}
		for _, s := range r.Sources {
			if isTallink(s.Provider) {
				has = true
			}
		}
	}
	if has {
		result.Offers = tallinkOffersFor(ctx, from, to, date)
	}
}

// isTallink also knows the line by the name booking sites use, "tallink silja line".
func isTallink(provider string) bool {
	return strings.HasPrefix(strings.ToLower(provider), "tallink")
}
