// Package watch provides price tracking for flights and hotels. It stores watch
// definitions and price history transactionally in ~/.trvl/watch.db and can
// migrate the legacy JSON pair without discarding its rollback artifacts.
package watch

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// maxRouteObservations caps the TOTAL number of ad-hoc route-keyed points across
// all routes. Eviction is fair rather than globally-oldest-first (see
// pruneGlobalRouteLocked), so a busy route cannot erase a quiet one. Watch-keyed
// points (which back the existing sparkline/fareintel features) are NEVER
// evicted here, so this bounds the new ad-hoc corpus without touching the watch
// corpus.
//
// It is a var, not a const, so eviction tests can drive the real public write
// path to saturation instead of reaching past it to poke the pruner directly.
// Nothing in production ever assigns to it.
var maxRouteObservations = 20000

// currencyChangeConfirmPolls is how many consecutive polls must agree on a
// new currency before a watch adopts it. See Watch.PendingCurrency.
const currencyChangeConfirmPolls = 2

// Watch represents a price tracking rule for a flight or hotel route.
//
// Three watch modes:
//   - Specific date: DepartDate set, no DepartFrom/DepartTo → checks one date
//   - Date range: DepartFrom + DepartTo set → checks cheapest across range
//   - Route watch: no dates at all → checks next 60 days for cheapest on any date
type Watch struct {
	ID   string `json:"id"`
	Type string `json:"type"` // "flight", "hotel", or "room"
	// Owner is the subject that created the watch. Empty is the local subject:
	// the operator, stdio, the CLI, and every watch stored before owners existed.
	// An OAuth caller's owner is "oauth:", the claim kind and its value. The checker and the
	// CLI read every watch; the MCP read and write paths see only the caller's.
	Owner        string    `json:"owner,omitempty"`
	Origin       string    `json:"origin"`
	Destination  string    `json:"destination"`
	DepartDate   string    `json:"depart_date,omitempty"`
	ReturnDate   string    `json:"return_date,omitempty"`
	DepartFrom   string    `json:"depart_from,omitempty"` // date range start (YYYY-MM-DD)
	DepartTo     string    `json:"depart_to,omitempty"`   // date range end (YYYY-MM-DD)
	BelowPrice   float64   `json:"below_price"`
	Currency     string    `json:"currency"`
	CreatedAt    time.Time `json:"created_at"`
	LastCheck    time.Time `json:"last_check"`
	LastPrice    float64   `json:"last_price"`
	LowestPrice  float64   `json:"lowest_price"`
	CheapestDate string    `json:"cheapest_date,omitempty"` // which date had the lowest price

	// RenewedAt is the last time a USER expressed interest in this watch: set on
	// creation and refreshed whenever Store.Add is called for the same target.
	// It is deliberately distinct from LastCheck, which the scheduler updates on
	// its own and therefore never signals abandonment. Route watches age out
	// against this (see isActive / routeWatchTTL).
	RenewedAt time.Time `json:"renewed_at,omitempty"`

	// Last-minute hotel mode flags sub-48h availability when the current price
	// is materially below LastPrice. Drop threshold defaults to 25%.
	LastMinuteMode    bool    `json:"last_minute_mode,omitempty"`
	LastMinuteDropPct float64 `json:"last_minute_drop_pct,omitempty"`

	// Webhook notification URL. When set and a price drop is detected, a JSON
	// payload is POSTed to this URL (fire-and-forget, 10s timeout).
	WebhookURL string `json:"webhook_url,omitempty"`

	// Proactive price-drop alerting (innovation #6: pull -> push).
	// AlertDropPct / AlertDropAbs configure how far the fare must fall below the
	// captured baseline before trvl proactively alerts. Either limb qualifies;
	// when both are zero a sane default (10%) applies. BaselinePrice is the
	// reference fare (captured on first observation, tracks the running peak) and
	// LastAlertedPrice is dedup state so a single drop alerts exactly once.
	AlertDropPct     float64 `json:"alert_drop_pct,omitempty"`
	AlertDropAbs     float64 `json:"alert_drop_abs,omitempty"`
	BaselinePrice    float64 `json:"baseline_price,omitempty"`
	LastAlertedPrice float64 `json:"last_alerted_price,omitempty"`

	// AlertDropAbsClearedByCurrency marks that AlertDropAbs was force-zeroed
	// by a currency mismatch (check.go) or a currency-changing re-watch
	// (store.go's applyIntent) while it was the watch's ONLY alert threshold
	// (AlertDropPct was already <= 0). Without this marker, pricealert's
	// Evaluate silently substitutes DefaultDropPercent (10%) once both
	// limbs read zero -- swapping the user's chosen absolute-drop diligence
	// for an unrequested default with no notification. While true, check.go
	// suspends proactive alerting entirely instead of falling back to the
	// default; applyIntent clears it the moment the user re-supplies either
	// threshold limb. Found by adversarial review, 2026-07-30 (round 17).
	AlertDropAbsClearedByCurrency bool `json:"alert_drop_abs_cleared_by_currency,omitempty"`

	// PendingCurrency and PendingCurrencyPolls hold a currency the provider has
	// started quoting that this watch has NOT yet adopted.
	//
	// A single poll in a different currency is not evidence of a currency
	// change. Providers intermittently return no price in the requested
	// currency at all, and treating that one poll as a change wipes LastPrice,
	// LowestPrice, CheapestDate, BaselinePrice and LastAlertedPrice and clears
	// BelowPrice/AlertDropAbs. If the provider recovers on the next poll the
	// same reset fires in reverse, so a flapping provider destroys accumulated
	// history repeatedly (trvl#546, trvl#550).
	//
	// The asymmetry decides the design: losing that history is permanent, while
	// waiting one extra poll costs almost nothing -- a currency-mismatched poll
	// already skips the threshold comparison, because measuring "below 20000
	// JPY" against a EUR price is meaningless. So the wait forfeits alerts the
	// watch was not going to produce anyway.
	//
	// Two consecutive polls, not three: the second poll is where the evidence
	// is. A third adds no information and doubles the window during which a
	// genuine switch has not taken effect.
	//
	// A watch with NO prior observation adopts its first quote immediately.
	// There is nothing to protect, and refusing would leave a brand-new watch
	// unable to establish a currency at all -- the reason an earlier
	// short-circuit at the provider-selection layer was reverted.
	PendingCurrency      string `json:"pending_currency,omitempty"`
	PendingCurrencyPolls int    `json:"pending_currency_polls,omitempty"`

	// Room watch fields (Type == "room").
	HotelName    string   `json:"hotel_name,omitempty"`    // hotel name for room availability lookups
	RoomKeywords []string `json:"room_keywords,omitempty"` // all keywords must match room name+description
	MatchedRoom  string   `json:"matched_room,omitempty"`  // last matched room name (for display)

	// Opportunity watch fields (Type == "opportunity").
	// Favourites defaults to BucketList ∪ PreviousTrips ∩ AirportAffinity≥0.3 if empty.
	Favourites []string `json:"favourites,omitempty"`  // IATA codes
	WindowFrom string   `json:"window_from,omitempty"` // YYYY-MM-DD or "next_Nd" (e.g. "next_30d")
	WindowTo   string   `json:"window_to,omitempty"`   // YYYY-MM-DD or "next_Nd"
	MinScore   int      `json:"min_score,omitempty"`   // default 85
	MinNights  int      `json:"min_nights,omitempty"`  // default 3
	MaxNights  int      `json:"max_nights,omitempty"`  // default 14
}

// SameTarget reports whether two watches monitor the SAME thing, ignoring
// accumulated state (prices, check times) and adjustable thresholds.
//
// This is watch identity. "Watch HEL->BCN" asked twice is one watch, not two:
// re-asking expresses the same intent and should update it, not accumulate.
// Without this, every agent session that called watch_price added another row.
// One real store reached 468 permanently-active watches covering 4 distinct
// routes — HEL->BCN alone was watched 319 times — and every one of them was
// re-checked against live providers every 30 minutes, forever.
//
// BelowPrice, Currency, webhook and alert settings are deliberately NOT part of
// identity: re-watching a route with a new target price updates the target
// rather than creating a rival watch for the same route.
func (w Watch) SameTarget(other Watch) bool {
	if w.Type != other.Type {
		return false
	}
	if w.IsOpportunityWatch() {
		return w.WindowFrom == other.WindowFrom &&
			w.WindowTo == other.WindowTo &&
			w.MinScore == other.MinScore &&
			w.MinNights == other.MinNights &&
			w.MaxNights == other.MaxNights &&
			equalStrings(w.Favourites, other.Favourites)
	}
	return w.Origin == other.Origin &&
		w.Destination == other.Destination &&
		w.DepartDate == other.DepartDate &&
		w.ReturnDate == other.ReturnDate &&
		w.DepartFrom == other.DepartFrom &&
		w.DepartTo == other.DepartTo &&
		w.HotelName == other.HotelName &&
		equalStrings(w.RoomKeywords, other.RoomKeywords)
}

// equalStrings compares two string slices order-insensitively, treating nil and
// empty as equal. Keyword order is not part of a watch's meaning.
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	x := append([]string(nil), a...)
	y := append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// IsRouteWatch returns true if this watch monitors a route without specific dates.
func (w Watch) IsRouteWatch() bool {
	return w.DepartDate == "" && w.DepartFrom == "" && w.DepartTo == ""
}

// IsDateRange returns true if this watch monitors a date range.
func (w Watch) IsDateRange() bool {
	return w.DepartFrom != "" && w.DepartTo != ""
}

// IsRoomWatch returns true if this watch monitors room availability.
func (w Watch) IsRoomWatch() bool {
	return w.Type == "room"
}

// IsOpportunityWatch returns true if this watch is an opportunity watch.
func (w Watch) IsOpportunityWatch() bool {
	return w.Type == "opportunity"
}

// MatchRoomKeywords checks whether all keywords appear (case-insensitive) in the
// combined room name and description. Returns true if every keyword is found.
// Sellers name one room differently, so the name in any one quote will do too.
func MatchRoomKeywords(keywords []string, roomName, roomDescription string, quotes ...models.RoomInventoryQuote) bool {
	if len(keywords) == 0 {
		return false
	}
	found := func(name string) bool {
		text := strings.ToLower(name + " " + roomDescription)
		return !slices.ContainsFunc(keywords, func(kw string) bool { return !strings.Contains(text, strings.ToLower(kw)) })
	}
	return found(roomName) || slices.ContainsFunc(quotes, func(q models.RoomInventoryQuote) bool { return found(q.ProviderRoomName) })
}

const watchDateLayout = "2006-01-02"

// Validate rejects malformed or ambiguous watch date combinations before they
// get persisted and later fail during background checks.
func (w Watch) Validate() error {
	if err := validateWatchDate("depart date", w.DepartDate); err != nil {
		return err
	}
	if err := validateWatchDate("return date", w.ReturnDate); err != nil {
		return err
	}
	if err := validateWatchDate("date range start", w.DepartFrom); err != nil {
		return err
	}
	if err := validateWatchDate("date range end", w.DepartTo); err != nil {
		return err
	}

	// Round 21 found provider-observed currencies were validated
	// (IsValidCurrencyFormat, check.go/store.go) but USER-supplied currency
	// at watch-creation/re-watch time never was -- only normalized
	// (trim+uppercase). A caller could create or re-watch with a malformed
	// currency like "EU R" and, because it's non-empty, have it treated as
	// a genuine currency CHANGE on the very next poll -- immediately
	// wiping alert thresholds and price history via applyIntent. Reject it
	// here instead of trusting it. Store.Add's own normalization runs
	// AFTER Validate, so check the trimmed+uppercased form explicitly
	// rather than relying on w.Currency already being clean. Found by GPT
	// second-opinion review, 2026-07-30 (round 21).
	if cur := strings.ToUpper(strings.TrimSpace(w.Currency)); cur != "" && !IsValidCurrencyFormat(cur) {
		return fmt.Errorf("invalid currency %q: must be a 3-letter code (e.g. USD, EUR)", w.Currency)
	}

	// Checked BEFORE the type-specific blocks below, because each of them
	// returns early.
	//
	// Sitting after them, this guard was unreachable for exactly the types it
	// exists to reject: a room or opportunity watch with last_minute set
	// validated, persisted, and then never ran a last-minute check, because
	// detection requires Type == "hotel". The user was told the mode was on and
	// nothing ever happened -- the worst shape for a setting, since there is no
	// error to notice and no behaviour to miss (trvl#543).
	if w.LastMinuteMode {
		if w.Type != "hotel" {
			return fmt.Errorf("last-minute mode is only supported for hotel watches")
		}
		if w.LastMinuteDropPct < 0 {
			return fmt.Errorf("last-minute drop threshold must be non-negative")
		}
	}

	// Room watch validation.
	if w.IsRoomWatch() {
		if w.HotelName == "" {
			return fmt.Errorf("room watch requires a hotel name")
		}
		if len(w.RoomKeywords) == 0 {
			return fmt.Errorf("room watch requires at least one keyword")
		}
		if w.DepartDate == "" || w.ReturnDate == "" {
			return fmt.Errorf("room watch requires check-in (depart_date) and check-out (return_date)")
		}
		return nil
	}

	// Opportunity watch validation.
	if w.IsOpportunityWatch() {
		if len(w.Favourites) == 0 && w.MinNights <= 0 {
			return fmt.Errorf("opportunity watch requires favourites or a min_nights value")
		}
		return nil
	}

	if w.DepartDate != "" && (w.DepartFrom != "" || w.DepartTo != "") {
		return fmt.Errorf("cannot combine a specific depart date with a date range")
	}
	if (w.DepartFrom == "") != (w.DepartTo == "") {
		return fmt.Errorf("date range requires both start and end dates")
	}
	if w.IsDateRange() {
		from, _ := time.Parse(watchDateLayout, w.DepartFrom)
		to, _ := time.Parse(watchDateLayout, w.DepartTo)
		if from.After(to) {
			return fmt.Errorf("date range start must be on or before end")
		}
	}
	return nil
}

func validateWatchDate(label, value string) error {
	if value == "" {
		return nil
	}
	if _, err := time.Parse(watchDateLayout, value); err != nil {
		return fmt.Errorf("%s must use YYYY-MM-DD", label)
	}
	return nil
}

// PricePoint records a single price observation.
//
// Observations come from two sources, distinguished by which key is set:
//   - Watch scheduler checks set WatchID (the original, watch-scoped corpus).
//   - Ad-hoc searches set RouteKey (MIK-6229), so the history corpus compounds
//     across every searched route, not only the watched ones.
//
// Exactly one of WatchID / RouteKey is expected to be set on a given point;
// older records carry only WatchID and remain valid.
type PricePoint struct {
	WatchID   string    `json:"watch_id,omitempty"`
	RouteKey  string    `json:"route_key,omitempty"`
	Price     float64   `json:"price"`
	Currency  string    `json:"currency"`
	Timestamp time.Time `json:"timestamp"`
	// DropFrom is the previous price when this observation was recorded as a
	// drop against it (more than the duplicate epsilon, same currency). It is
	// written with the point so a later eviction of the previous point cannot
	// erase the drop (MIK-11113).
	DropFrom float64 `json:"drop_from,omitempty"`

	// seq is the key the point is stored under in the bbolt history: its
	// identity across rewrites. Set when the point is loaded, never serialized,
	// zero for a point that has not been stored yet.
	seq uint64
}

// RouteKey builds the canonical history key for an ad-hoc observation. The key
// is provider-agnostic and date-scoped so that a "flight AMS->VLC on
// 2026-07-15" search accrues to the same series regardless of which provider
// returned the cheapest fare. Inputs are upper-cased and trimmed; an empty
// date is allowed (route-level series).
func RouteKey(kind, origin, destination, date string) string {
	norm := func(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
	return strings.Join([]string{norm(kind), norm(origin), norm(destination), strings.TrimSpace(date)}, "|")
}

// FlightRouteKey is the history key for a flight search. A one-way search keys
// as RouteKey("flight", ...). A round trip gets its own kind and an
// "outbound/return" date slot (MIK-10963): its price covers both legs, so it
// must never land in the one-way series for its outbound date. Readers that
// only understand kind FLIGHT (travelgraph) skip these keys. A price is the
// total for the party, so two or more adults get a kind of their own too.
func FlightRouteKey(origin, destination, depart, ret string, adults int) string {
	kind, date := "flight", strings.TrimSpace(depart)
	if ret = strings.TrimSpace(ret); ret != "" {
		kind, date = "flight-roundtrip", date+"/"+ret
	}
	if adults > 1 {
		kind += fmt.Sprintf("-%dadults", adults)
	}
	return RouteKey(kind, origin, destination, date)
}

// Sparkline renders a compact Unicode sparkline from price history.
// Uses the last N points (up to maxPoints) scaled to 8 block-element levels.
// Returns "" if fewer than 2 data points exist.
func Sparkline(history []PricePoint, maxPoints int) string {
	if len(history) < 2 {
		return ""
	}

	// Take the tail.
	start := 0
	if len(history) > maxPoints {
		start = len(history) - maxPoints
	}
	pts := history[start:]

	// Find min/max for scaling.
	lo, hi := pts[0].Price, pts[0].Price
	for _, p := range pts[1:] {
		if p.Price < lo {
			lo = p.Price
		}
		if p.Price > hi {
			hi = p.Price
		}
	}

	bars := []rune("▁▂▃▄▅▆▇█")
	spread := hi - lo
	var b []rune
	for _, p := range pts {
		idx := 0
		if spread > 0 {
			idx = int((p.Price - lo) / spread * float64(len(bars)-1))
			if idx >= len(bars) {
				idx = len(bars) - 1
			}
		} else {
			idx = len(bars) / 2 // flat line
		}
		b = append(b, bars[idx])
	}
	return string(b)
}

// TrendArrow returns a directional indicator comparing the last two prices.
// Returns "" if there are fewer than 2 data points.
func TrendArrow(history []PricePoint) string {
	if len(history) < 2 {
		return ""
	}
	prev := history[len(history)-2].Price
	curr := history[len(history)-1].Price
	switch {
	case curr < prev:
		return "↓"
	case curr > prev:
		return "↑"
	default:
		return "→"
	}
}
