package ground

// Baolau (baolau.com) sells train, bus and ferry tickets in Asia. Its public
// MCP endpoint (Streamable HTTP, plain JSON answers, no sign-in, no session)
// serves search_routes: the departures it sells between two towns on a date.
//
// Its prices come from its last check of the operator, not a live quote, so
// they are never labelled live and show the check date. The terms allow
// personal, non-commercial use only. The provider is asked only when a search
// names it (see baolauLaunch), and only for pairs inside its region.
//
// Only search_routes is ever called: get_booking_link, check_availability and
// register_fare_alert (which takes an email address) are never used.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/MikkoParkkola/trvl/internal/credits"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// baolauMCPURL, baolauClient, baolauLimiter and baolauNow are vars so tests can
// point the whole path at a local server and a fixed clock.
var (
	baolauMCPURL = "https://www.baolau.com/mcp"
	baolauClient = newGuardedHTTPClient()
	// One call per 3 s: the allowance for other clients is unpublished.
	baolauLimiter = newProviderLimiter(3 * time.Second)
	baolauNow     = time.Now
)

// baolauMaxPriceAge is how old a price check may be and still show as a
// price. The answer is "from our most recent check of the operator"; a price
// that old says little about today's fare, so it becomes a schedule-only row.
const baolauMaxPriceAge = 30 * 24 * time.Hour

// baolauAnswer is the structured result of search_routes.
type baolauAnswer struct {
	Currency   string                  `json:"currency"`
	Departures []baolauDepartureAnswer `json:"departures"`
	PageURL    string                  `json:"page_url"`
	Note       string                  `json:"note"`

	// dropped counts the departures baolauClean could not read.
	dropped int
}

type baolauDepartureAnswer struct {
	Departs         string            `json:"departs"` // local "2006-01-02 15:04", no offset
	Arrives         string            `json:"arrives"`
	DurationMinutes int               `json:"duration_minutes"`
	PriceFrom       float64           `json:"price_from"` // per passenger, all legs; absent when nothing is on sale
	PricesCheckedAt string            `json:"prices_checked_at"`
	Legs            []baolauLegAnswer `json:"legs"`
}

type baolauLegAnswer struct {
	Mode            string `json:"mode"`
	Operator        string `json:"operator"`
	From            string `json:"from"`
	To              string `json:"to"`
	Departs         string `json:"departs"`
	Arrives         string `json:"arrives"`
	DurationMinutes int    `json:"duration_minutes"`
}

// baolauNaiveTime turns Baolau's local "2006-01-02 15:04" into the naive ISO
// form the other ground sources use. No offset is invented.
func baolauNaiveTime(s string) string {
	t, err := time.Parse("2006-01-02 15:04", strings.TrimSpace(s))
	if err != nil {
		return ""
	}
	return t.Format("2006-01-02T15:04:05")
}

// baolauSanitizeURL keeps a link only if it is https on baolau.com or one of
// its subdomains and holds no whitespace (which could carry a second link) and
// no control or invisible format character (Unicode Cf, such as a direction
// override), which could disguise the link on screen.
func baolauSanitizeURL(raw string) string {
	if strings.IndexFunc(raw, func(r rune) bool { return baolauHiddenRune(r) || unicode.IsSpace(r) }) >= 0 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	if h := strings.ToLower(u.Hostname()); h != "baolau.com" && !strings.HasSuffix(h, ".baolau.com") {
		return ""
	}
	return raw
}

// baolauPriceFresh reports whether a price check is recent enough to show as a
// price. A missing or unreadable check date is not fresh.
func baolauPriceFresh(checkedAt string, now time.Time) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, checkedAt)
	if err != nil {
		return time.Time{}, false
	}
	return t, now.Sub(t) <= baolauMaxPriceAge
}

// baolauBuild maps the answer to routes. Departures with a plane leg are
// dropped (this is the ground search). Pure: no network.
func baolauBuild(a *baolauAnswer, now time.Time) []models.GroundRoute {
	link := baolauSanitizeURL(a.PageURL)
	var routes []models.GroundRoute
	for _, d := range a.Departures {
		if r, ok := baolauRoute(d, a.Currency, link, now); ok {
			routes = append(routes, r)
		}
	}
	return routes
}

func baolauRoute(d baolauDepartureAnswer, currency, link string, now time.Time) (models.GroundRoute, bool) {
	if len(d.Legs) == 0 {
		return models.GroundRoute{}, false
	}
	var legs []models.GroundLeg
	types := map[string]bool{}
	for _, l := range d.Legs {
		if l.Mode == "plane" {
			return models.GroundRoute{}, false
		}
		types[l.Mode] = true
		legs = append(legs, models.GroundLeg{
			Type: l.Mode, Provider: l.Operator, Duration: l.DurationMinutes,
			Departure: models.GroundStop{City: l.From, Station: l.From, Time: baolauNaiveTime(l.Departs)},
			Arrival:   models.GroundStop{City: l.To, Station: l.To, Time: baolauNaiveTime(l.Arrives)},
		})
	}
	first, last := d.Legs[0], d.Legs[len(d.Legs)-1]
	r := models.GroundRoute{
		Provider: "baolau", Type: d.Legs[0].Mode, Currency: currency, Duration: d.DurationMinutes,
		Departure: models.GroundStop{City: first.From, Station: first.From, Time: baolauNaiveTime(d.Departs)},
		Arrival:   models.GroundStop{City: last.To, Station: last.To, Time: baolauNaiveTime(d.Arrives)},
		Transfers: len(d.Legs) - 1, BookingURL: link,
		// Every trip keeps its legs, a direct one too: the leg's provider
		// names the operator, as in the other ground sources.
		Legs: legs,
	}
	if len(types) > 1 {
		r.Type = "mixed"
	}
	if link != "" {
		r.BookingURLKind = models.BookingURLSearch
	}
	if _, fresh := baolauPriceFresh(d.PricesCheckedAt, now); fresh && d.PriceFrom > 0 && currency != "" {
		r.Price, r.PriceProvenance = d.PriceFrom, models.PriceEstimated
		r.PriceCheckedAt = d.PricesCheckedAt
	}
	return r, true
}

// baolauNoData is an empty answer: Baolau sells the route but has nothing on
// file for this date. It is a healthy answer (checked, no hit), never "not
// served", so it never reaches the negative cache or the breaker.
type baolauNoData struct {
	hint    string
	partial bool // only part of the list came back
}

func (e *baolauNoData) Error() string {
	if e.partial {
		return "baolau: only part of the list was returned, with no train, bus or ferry departure in it"
	}
	return "baolau: no departures on file for this date"
}

// baolauShowingPart matches Baolau's note for a shortened list, "Showing 25 of
// 51 departures".
var baolauShowingPart = regexp.MustCompile(`(?i)showing (\d+) of (\d+)`)

// baolauPartial reports whether the note says only part of the list came
// back. It reads the whole note, with whitespace joined, before any shortening.
func baolauPartial(note string) bool {
	m := baolauShowingPart.FindStringSubmatch(strings.Join(strings.Fields(note), " "))
	if m == nil {
		return false
	}
	shown, _ := strconv.Atoi(m[1])
	total, _ := strconv.Atoi(m[2])
	return total > shown
}

// baolauNotice turns the answer into the provider row's hint when it gave no
// usable row, and its note into a hint when it did ("25 of 51"):
//   - departures trvl could not read: a failed check, not an empty day;
//   - only part of the list returned, none of it a ground departure: says so;
//   - a complete answer with no ground departure: nothing on file.
func baolauNotice(a *baolauAnswer, routes int) error {
	note := baolauText(a.Note)
	link := baolauSanitizeURL(a.PageURL)
	withLink := func(s string) string {
		if link != "" {
			s += "; its page shows what is on sale: " + link
		}
		return s
	}
	if routes == 0 {
		switch {
		case a.dropped > 0:
			return &models.ProviderNotice{
				Reason:  models.ReasonOther,
				FixHint: withLink("Baolau answered, but trvl could not read its departures"),
				Err:     fmt.Errorf("baolau: answered, but trvl could not read %d of its departures", a.dropped),
			}
		case baolauPartial(a.Note):
			return &baolauNoData{partial: true, hint: withLink("Baolau returned only part of its list for this date, and none of it was a train, bus or ferry departure")}
		}
		return &baolauNoData{hint: withLink("Baolau has no train, bus or ferry departures on file for this date")}
	}
	if note == "" {
		return nil
	}
	return &models.ProviderNotice{Reason: models.ReasonOther, FixHint: note, Err: errors.New("baolau: " + note)}
}

// baolauMarkCredit marks the Baolau credit on the caller's context when a
// result holds a Baolau row, as headline or price source, fresh or cached.
func baolauMarkCredit(ctx context.Context, res *models.GroundSearchResult) {
	if res == nil {
		return
	}
	for _, r := range res.Routes {
		if r.Provider == "baolau" || slices.ContainsFunc(r.Sources, func(s models.PriceSource) bool { return s.Provider == "baolau" }) {
			credits.Mark(ctx, credits.Baolau)
			return
		}
	}
}

// baolauLaunch: Baolau runs only when the search names it, never in a
// speculative prefetch. Switching it on for every search is this one line.
func baolauLaunch(ctx context.Context, opts SearchOptions) bool {
	return len(opts.Providers) > 0 && providerEnabled("baolau", opts.Providers, opts.ExcludeProviders) && !groundPrefetchDisabled(ctx)
}
