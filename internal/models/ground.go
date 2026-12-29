package models

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// GroundSearchResult holds the results from searching bus/train providers.
type GroundSearchResult struct {
	Success bool          `json:"success"`
	Count   int           `json:"count"`
	Routes  []GroundRoute `json:"routes"`
	// HackSaving, when non-nil, is the single best money-saving option the
	// travel-hacks savings engine auto-composed from this naive search (e.g. a
	// multimodal or cross-border-rail option cheaper than the naive cheapest
	// route). Additive — the naive Routes are never replaced — and only
	// populated when a real, lower-priced option exists.
	HackSaving *HackSaving `json:"hack_saving,omitempty"`
	// Destination, when non-nil, carries best-effort destination intelligence
	// (weather, safety, holidays, currency, country facts) for the arrival
	// location. Additive and silently degrading — absent when the lookup fails
	// or no destination is known; never blocks the core route search.
	Destination *DestinationInfo `json:"destination,omitempty"`
	// ProviderStatuses reports the outcome of each ground provider (bus / train
	// / ferry) that was attempted, mirroring flight and hotel search. It makes
	// PARTIAL failures honest: when one provider rate-limits or times out but
	// others return routes, the failure is recorded here instead of being
	// silently dropped (the legacy Error field is only populated on a total
	// wipeout). When a provider returns 0 routes without an error its status is
	// "ok" with Results=0 — distinct from "failed"/"timeout"/"skipped".
	ProviderStatuses []ProviderStatus `json:"provider_statuses,omitempty"`
	// Completeness is the composite evidence summary derived from
	// ProviderStatuses. When State != "complete", callers MUST NOT claim
	// "no routes found" — some providers timed out or failed.
	Completeness Completeness `json:"completeness,omitempty"`
	// Offers lists the carrier discount codes that match the searched route
	// (today: Tallink's, read from its public offers page). Additive and
	// best-effort — absent when none match or the page cannot be read. A code
	// never changes a fare in Routes.
	Offers []GroundOffer `json:"offers,omitempty"`
	Error  string        `json:"error,omitempty"`
}

// GroundOfferNote is the caveat every offer carries: a code is not a price.
const GroundOfferNote = "Works on selected departures; not applied to the fares listed."

// GroundOffer is one carrier discount code for a route, in the carrier's own words.
type GroundOffer struct {
	Provider   string `json:"provider"`
	Code       string `json:"code"`
	Title      string `json:"title,omitempty"`
	Discount   string `json:"discount,omitempty"`    // the carrier's wording, e.g. "Save up to 50%"
	ValidUntil string `json:"valid_until,omitempty"` // last travel date, ISO 8601 (year-month-day)
	URL        string `json:"url"`                   // the carrier's offers page
	Note       string `json:"note"`
}

// Line renders the offer as one human-readable line (terminal and MCP text).
func (o GroundOffer) Line() string {
	var parts []string
	for _, p := range []string{o.Title, o.Discount} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if o.ValidUntil != "" {
		parts = append(parts, "travel until "+o.ValidUntil)
	}
	head := "Code " + o.Code
	if o.Provider != "" {
		head = strings.ToUpper(o.Provider[:1]) + o.Provider[1:] + " code " + o.Code
	}
	if len(parts) > 0 {
		head += ": " + strings.Join(parts, ", ")
	}
	return head + ". " + o.Note + " " + o.URL
}

// GroundRoute represents a single bus or train connection.
type GroundRoute struct {
	Provider string `json:"provider"` // "flixbus", "regiojet"
	Type     string `json:"type"`     // "bus", "train", "mixed"
	// Direction marks which half of a round-trip this route belongs to:
	// "outbound" (origin->destination on the departure date) or "inbound"
	// (destination->origin on the return date). Empty for one-way searches.
	// Mirrors models.FlightLeg.Direction so round-trip ground results are
	// honestly labelled rather than silently flattening the return leg away.
	Direction string  `json:"direction,omitempty"`
	Price     float64 `json:"price"`
	PriceMax  float64 `json:"price_max,omitempty"` // RegioJet gives price ranges
	Currency  string  `json:"currency"`
	// PriceProvenance classifies Price: live, estimated or unavailable.
	PriceProvenance PriceProvenance `json:"price_provenance,omitempty"`
	// PriceCheckedAt is when the provider last checked an estimated price
	// (RFC 3339, as the provider sent it); empty when it gave no check time.
	PriceCheckedAt string `json:"price_checked_at,omitempty"`
	// ComparablePrice is the price converted to a common target currency for
	// cross-currency ranking and MaxPrice filtering (and for PriceForRanking).
	// Set by the normalize pass in ground search when conversion succeeds.
	// 0 means "use raw Price" (incomparable across currencies).
	ComparablePrice float64    `json:"comparable_price,omitempty"`
	Duration        int        `json:"duration_minutes"`
	Departure       GroundStop `json:"departure"`
	Arrival         GroundStop `json:"arrival"`
	Transfers       int        `json:"transfers"`
	// TransfersUnknown marks a route whose provider sent no change data:
	// Transfers is then 0 for "not known", never for "direct".
	TransfersUnknown bool           `json:"transfers_unknown,omitempty"`
	Legs             []GroundLeg    `json:"legs"`
	Amenities        []string       `json:"amenities,omitempty"`
	SeatsLeft        *int           `json:"seats_left,omitempty"`
	BookingURL       string         `json:"booking_url"`
	BookingURLKind   BookingURLKind `json:"booking_url_kind,omitempty"` // offer|search|unknown; absent without a link
	// Sources lists every provider that returned this same physical connection
	// (mirrors HotelResult). Populated by ResolveGroundSources. Headline Price
	// is the cheapest across sources.
	Sources        []PriceSource `json:"sources,omitempty"`
	Savings        float64       `json:"savings,omitempty"`
	CheapestSource string        `json:"cheapest_source,omitempty"`
	// Confidence is an honest bookability assessment of the headline Price
	// (innovation #3). Nil when not scored; an unrated Confidence means trvl
	// lacked the signal to judge — it is never a fabricated number.
	Confidence *Confidence `json:"confidence,omitempty"`
	// SeaState is an optional, free Open-Meteo Marine sea-state enrichment for
	// ferry legs (wave height + a coarse calm/moderate/rough label). Nil unless
	// the route is a ferry and the lookup succeeded — it is never blocking and
	// never fabricated.
	SeaState *SeaState `json:"sea_state,omitempty"`
}

// PriceCheckedNote is the label suffix for an estimated price with a check
// time, ", checked 2026-12-22", or "" without one. The CLI table and the MCP
// summary both use it, so every such price shows how old it is.
func (r GroundRoute) PriceCheckedNote() string {
	t, err := time.Parse(time.RFC3339, r.PriceCheckedAt)
	if err != nil {
		return ""
	}
	return ", checked " + t.Format("2006-01-02")
}

// SeaState is a coarse sea-state forecast for a ferry leg, sourced from the
// keyless Open-Meteo Marine API. It is a "nice to have" enrichment: absent when
// coordinates are unavailable or the lookup fails.
type SeaState struct {
	// WaveHeight is the maximum significant wave height in metres.
	WaveHeight float64 `json:"wave_height_m"`
	// SwellHeight is the maximum swell wave height in metres (0 if unavailable).
	SwellHeight float64 `json:"swell_height_m,omitempty"`
	// Label is a coarse human-readable state: "calm", "moderate", or "rough".
	Label string `json:"label"`
}

// GroundStop represents a departure or arrival point.
//
// ID, Provider, Lat and Lon say which stop it is and where, and are set only
// when the source supplied them (MIK-11195). ID is the provider's own stop id
// and Provider names whose id it is, so Provider is set only with an ID. Lat
// and Lon come as a pair or not at all; they are pointers so a real 0 prints.
type GroundStop struct {
	City     string   `json:"city"`
	Station  string   `json:"station,omitempty"`
	Time     string   `json:"time"` // ISO 8601
	ID       string   `json:"id,omitempty"`
	Provider string   `json:"provider,omitempty"`
	Lat      *float64 `json:"lat,omitempty"`
	Lon      *float64 `json:"lon,omitempty"`
}

// Equal reports whether two stops say the same thing, comparing the
// coordinates by value (== on the struct would compare the pointers).
func (s GroundStop) Equal(o GroundStop) bool {
	same := func(a, b *float64) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
	return s.City == o.City && s.Station == o.Station && s.Time == o.Time && s.ID == o.ID &&
		s.Provider == o.Provider && same(s.Lat, o.Lat) && same(s.Lon, o.Lon)
}

// StopCoordinates returns pointers for a coordinate pair, or two nils when
// either half is missing: a stop has both coordinates or neither. A real 0
// (the equator or the prime meridian) survives, since only nil is omitted.
func StopCoordinates(lat, lon *float64) (*float64, *float64) {
	if lat == nil || lon == nil {
		return nil, nil
	}
	la, lo := *lat, *lon
	return &la, &lo
}

// GroundLeg represents one segment of a multi-leg ground journey.
type GroundLeg struct {
	Type      string     `json:"type"` // "bus", "train"
	Provider  string     `json:"provider"`
	Departure GroundStop `json:"departure"`
	Arrival   GroundStop `json:"arrival"`
	Duration  int        `json:"duration_minutes"`
	Amenities []string   `json:"amenities,omitempty"`
}

// PriceForRanking returns the normalized comparable price when available,
// falling back to the raw Price. Used for cross-currency-safe ranking.
func (r GroundRoute) PriceForRanking() float64 {
	if r.ComparablePrice > 0 {
		return r.ComparablePrice
	}
	return r.Price
}

// Operators names who runs a route. Transitous is a timetable, not a railway or
// a bus company, so its routes are named after the operators of their legs.
func (r GroundRoute) Operators() string {
	if r.Provider != "transitous" {
		return r.Provider
	}
	var names []string
	for _, l := range r.Legs {
		if l.Provider != "" && l.Provider != r.Provider && !slices.Contains(names, l.Provider) {
			names = append(names, l.Provider)
		}
	}
	switch {
	case len(names) == 0:
		return r.Provider
	case len(names) > 2:
		return fmt.Sprintf("%s + %d more", names[0], len(names)-1)
	}
	return strings.Join(names, " + ")
}
