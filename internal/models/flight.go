package models

import (
	"fmt"
	"strings"
	"time"
)

// AirportInfo identifies an airport by IATA code and name.
type AirportInfo struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// FlightLeg represents a single segment of a flight itinerary.
type FlightLeg struct {
	DepartureAirport AirportInfo `json:"departure_airport"`
	ArrivalAirport   AirportInfo `json:"arrival_airport"`
	DepartureTime    string      `json:"departure_time"`
	ArrivalTime      string      `json:"arrival_time"`
	Duration         int         `json:"duration"` // minutes
	Airline          string      `json:"airline"`
	AirlineCode      string      `json:"airline_code"`
	FlightNumber     string      `json:"flight_number"`
	Aircraft         string      `json:"aircraft,omitempty"`        // e.g. "Airbus A350"
	LayoverMinutes   int         `json:"layover_minutes,omitempty"` // time between arrival of previous leg and this departure (0 for first leg)
	// Direction marks which half of a round-trip this leg belongs to:
	// "outbound" (origin->destination) or "inbound" (the return leg). Empty for
	// a one-way search, so single-direction results are byte-unchanged. Set by
	// the round-trip composer so consumers can distinguish the return legs from
	// the outbound legs in the otherwise-flat Legs slice.
	Direction string `json:"direction,omitempty"`
	// Carriers are the airline codes ("AY FR") of every flight in a leg that stands for
	// a whole journey, as Skiplagged's do. For filters only, so not in the JSON.
	Carriers string `json:"-"`
}

// FareType classifies how a round-trip price was assembled. See FlightResult.FareType.
type FareType string

const (
	// FareRoundTrip is a single native round-trip fare from one provider.
	FareRoundTrip FareType = "round_trip"
	// FareSplitTickets is two independent one-way tickets paired by the composer.
	FareSplitTickets FareType = "split_tickets"
)

// FlightResult represents a single flight option with price and routing.
type FlightResult struct {
	// Price is the total for all travellers searched for, and so are
	// OriginalPrice and ComparablePrice.
	Price    float64 `json:"price"`
	Currency string  `json:"currency"`
	// OriginalPrice and OriginalCurrency are the fare as the source quoted it,
	// set only when Price and Currency are a conversion into the ranking
	// currency, so the reply never shows a converted number as the source's.
	OriginalPrice    float64 `json:"original_price,omitempty"`
	OriginalCurrency string  `json:"original_currency,omitempty"`
	// PriceProvenance is "unavailable" when the source listed the itinerary
	// without a fare (Price 0), so it never reads as a free flight.
	PriceProvenance PriceProvenance `json:"price_provenance,omitempty"`
	Duration        int             `json:"duration"` // total minutes
	Stops           int             `json:"stops"`
	Provider        string          `json:"provider,omitempty"`
	SelfConnect     bool            `json:"self_connect,omitempty"`
	// FareType distinguishes how a round-trip Price was obtained, so a consumer
	// never mistakes the expensive case for the cheap one:
	//   FareRoundTrip   — a single native round-trip fare from one provider; may
	//                     carry a return discount and round-trip-only fare rules.
	//   FareSplitTickets — two independent one-way tickets paired by trvl's
	//                     composer; the sum of two fares, booked separately, with
	//                     no return discount and no through-protection.
	// Empty for a one-way result. A composed itinerary is always FareSplitTickets;
	// it is NOT a substitute for a native round-trip fare, which can be cheaper.
	FareType            FareType       `json:"fare_type,omitempty"`
	Warnings            []string       `json:"warnings,omitempty"`
	Legs                []FlightLeg    `json:"legs"`
	SourceRows          []string       `json:"-"` // ids of the provider rows behind it (two for a pair); round-trip counts only
	BookingURL          string         `json:"booking_url,omitempty"`
	BookingURLKind      BookingURLKind `json:"booking_url_kind,omitempty"`      // offer|search|unknown; absent without a link
	CarryOnIncluded     *bool          `json:"carry_on_included,omitempty"`     // true if carry-on bag is included in price
	CheckedBagsIncluded *int           `json:"checked_bags_included,omitempty"` // 0=not included, 1=one bag, 2=two bags; absent when not known
	Emissions           int            `json:"emissions,omitempty"`             // estimated CO2 in grams; 0 if unavailable
	// Sources lists every provider that returned this same physical itinerary
	// (mirrors HotelResult). Populated by ResolveFlightSources. Headline Price
	// is the cheapest across sources.
	Sources        []PriceSource `json:"sources,omitempty"`
	Savings        float64       `json:"savings,omitempty"`         // dearest source price - cheapest
	CheapestSource string        `json:"cheapest_source,omitempty"` // provider name of cheapest source
	// ComparablePrice is the all-in cost (base fare + unavoidable bag fees minus
	// applicable frequent-flyer benefits), in the same currency as Price. It is
	// what ranking should use so low-cost-carrier base fares are not unfairly
	// favoured over fares that already include a bag. 0 = not computed (use Price).
	// NOTE: this is a FEES axis. HotelResult/GroundRoute.ComparablePrice is a
	// CURRENCY axis (converted headline price). Same json tag, different meaning;
	// do not read comparable_price generically across result types.
	ComparablePrice     float64 `json:"comparable_price,omitempty"`
	ComparableBreakdown string  `json:"comparable_breakdown,omitempty"`

	// SegmentSources carries the cross-shop "book-direct" re-pricing of a
	// multi-stop / self-connect itinerary (MIK-4956 Phase C, XSHOP.4): one
	// PriceSource per leg, aligned to Legs by index, each re-priced on a
	// direct provider (Google Flights) for that segment's route + date. It is
	// DISTINCT from Sources: Sources collapses the same physical itinerary
	// returned by several providers (cheapest headline), whereas
	// SegmentSources decomposes ONE itinerary into separately-bookable legs
	// whose prices are SUMMED into the headline Price. The no-fabrication
	// guard (XSHOP.4) requires SegmentSources to be either empty or fully
	// populated (one entry per leg); a partially-priced itinerary never
	// carries a summed total.
	SegmentSources []PriceSource `json:"segment_sources,omitempty"`
	// BookDirect marks this FlightResult as a synthetic separate-tickets
	// alternative assembled from SegmentSources, not a single bookable fare.
	BookDirect bool `json:"book_direct,omitempty"`

	// Confidence is an honest bookability assessment of the headline Price
	// (innovation #3). Nil when not scored; an unrated Confidence means trvl
	// lacked the signal to judge — it is never a fabricated number.
	Confidence *Confidence `json:"confidence,omitempty"`
}

// CheapestPriced is the index of the cheapest fare that has a price, or -1 when
// none has: an unpriced row is never the cheapest.
func CheapestPriced(list []FlightResult) int {
	best := -1
	for i, f := range list {
		if f.Price > 0 && (best < 0 || f.Price < list[best].Price) {
			best = i
		}
	}
	return best
}

// PriceForRanking returns ComparablePrice when computed, else the base Price.
func (f FlightResult) PriceForRanking() float64 {
	if f.ComparablePrice > 0 {
		return f.ComparablePrice
	}
	return f.Price
}

// HasStalePrice reports whether the cheapest-bearing source for this flight is
// stale, so renderers can avoid superlatives ("cheapest") on aged prices.
// A flight with no recorded sources is treated as fresh (just fetched).
func (f FlightResult) HasStalePrice() bool {
	for _, s := range f.Sources {
		if s.Freshness == FreshnessStale {
			return true
		}
	}
	return false
}

// FlightSearchResult is the top-level response for a flight search.
type FlightSearchResult struct {
	Success  bool           `json:"success"`
	Count    int            `json:"count"`
	TripType string         `json:"trip_type"`
	Flights  []FlightResult `json:"flights"`
	// PageRetrievedAt is when Google served the page these fares came from,
	// set only for fares answered from the store; zero when asked now.
	PageRetrievedAt time.Time `json:"-"`
	// ProviderStatuses reports the outcome of each upstream flight
	// provider (Google Flights / Kiwi / Skiplagged) so callers can see
	// which providers contributed, which were skipped, and which failed
	// — and why. Mirrors the per-provider transparency pattern already
	// used for hotel search. When a provider returns 0 results without
	// an error its status is "ok" with Results=0; this is distinct from
	// "error" or "skipped".
	ProviderStatuses []ProviderStatus `json:"provider_statuses,omitempty"`
	// Completeness is the composite evidence summary derived from
	// ProviderStatuses. When State != "complete", callers MUST NOT claim
	// "no flights found" — some providers timed out or failed.
	Completeness Completeness `json:"completeness,omitempty"`
	// ImplausibleDropped counts, per reason, the merged results removed because
	// they contradict themselves (arrival before departure, a return before the
	// outbound lands, a nonstop that takes a day, ...). Absent when none were.
	// Count and Flights exclude them, so "no flights" never hides a drop.
	ImplausibleDropped map[string]int `json:"implausible_dropped,omitempty"`
	// UnrankedFares are whole fares a round trip could not convert to its
	// ranking currency (no exchange rate, or no currency). They are shown
	// apart and never ranked, paired or summed with other fares.
	UnrankedFares []FlightResult `json:"unranked_fares,omitempty"`
	// UnrankedOmitted counts the fares shown apart that the bounded list leaves
	// out (5 per currency, 10 in all).
	UnrankedOmitted int `json:"unranked_omitted,omitempty"`
	// BudgetNote says, when the price limit alone left no fare, that fares exist
	// above it and which is the cheapest, so a too-low limit is not read as a
	// route with no service.
	BudgetNote string `json:"budget_note,omitempty"`
	// CurrencyNote says, when no exchange rate existed, that the fares are
	// ranked in their own currency instead of the chosen one.
	CurrencyNote string `json:"currency_note,omitempty"`
	// LoungeNote names the stopover airports whose lounges could not be
	// checked; the lounge filter left out no flight because of them.
	LoungeNote string `json:"lounge_note,omitempty"`
	// HackSaving, when non-nil, is the single best money-saving option the
	// travel-hacks savings engine auto-composed from this naive search (e.g. a
	// hidden-city or positioning fare cheaper than the naive cheapest flight).
	// It is additive — the naive Flights are never replaced — and is only
	// populated when a real, lower-priced option exists.
	HackSaving *HackSaving `json:"hack_saving,omitempty"`
	// MatrixURL is the ITA Matrix address of this same search, for the user to
	// open in their own browser; trvl never contacts Matrix. Present only for
	// the settings MatrixSearchURL can carry (MIK-11550). MatrixNote is the sentence
	// that goes with it: an assistant should pass it on.
	MatrixURL  string `json:"matrix_url,omitempty"`
	MatrixNote string `json:"matrix_note,omitempty"`
	// Destination carries best-effort destination intelligence (weather, safety,
	// holidays, currency, country facts) for the arrival city. Additive and
	// silently degrading — absent when the lookup fails; never blocks the search.
	Destination *DestinationInfo `json:"destination,omitempty"`
	Error       string           `json:"error,omitempty"`
}

// DatePriceResult represents the cheapest price for a single departure date.
type DatePriceResult struct {
	Date       string  `json:"date"`
	Price      float64 `json:"price"`
	Currency   string  `json:"currency"`
	ReturnDate string  `json:"return_date,omitempty"`
	// FareType says what a round-trip row's price is: one native round-trip
	// fare or two separate tickets (see FlightResult.FareType). Empty for a
	// one-way row.
	FareType FareType `json:"fare_type,omitempty"`
	// Warning carries the provider's booking warning for a native round-trip
	// fare whose price is the starting total, with the return chosen at booking.
	Warning string `json:"warning,omitempty"`
	// Approximate marks a price from a source's price calendar that no search of
	// the day itself confirmed.
	Approximate bool `json:"approximate,omitempty"`
	// Airline and AirlineCode are those of the fare's first flight, for code
	// that adds the airline's bag fee. Not part of the printed result.
	Airline     string `json:"-"`
	AirlineCode string `json:"-"`
}

// DateSearchResult is the top-level response for a date range price search.
type DateSearchResult struct {
	Success   bool              `json:"success"`
	Count     int               `json:"count"`
	TripType  string            `json:"trip_type"`
	DateRange string            `json:"date_range"`
	Dates     []DatePriceResult `json:"dates"`
	Error     string            `json:"error,omitempty"`
	// Note states, once for the whole range, a source the search did not ask
	// and why (a per-day sweep does not ask Google Flights).
	Note string `json:"note,omitempty"`
	// Partial names the days a date range did not fully search and why, so a
	// missing day never reads as "no fare that day". Empty when every day was
	// fully searched.
	Partial string `json:"partial,omitempty"`
}

// CabinClass represents the cabin/service class for a flight.
type CabinClass int

const (
	Economy        CabinClass = 1
	PremiumEconomy CabinClass = 2
	Business       CabinClass = 3
	First          CabinClass = 4
)

// String returns the human-readable name of the cabin class.
func (c CabinClass) String() string {
	switch c {
	case Economy:
		return "economy"
	case PremiumEconomy:
		return "premium_economy"
	case Business:
		return "business"
	case First:
		return "first"
	default:
		return "economy"
	}
}

// ParseCabinClass converts a string to a CabinClass. Case-insensitive.
func ParseCabinClass(s string) (CabinClass, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "economy", "e", "y", "1", "coach", "standard", "2nd", "eco", "economy class":
		return Economy, nil
	case "premium_economy", "premium-economy", "premiumeconomy", "premium economy", "premium", "pe", "w", "2":
		return PremiumEconomy, nil
	case "business", "b", "c", "j", "biz", "business class", "3":
		return Business, nil
	case "first", "f", "1st", "first class", "4":
		return First, nil
	default:
		return Economy, fmt.Errorf("unknown cabin class: %q", s)
	}
}

// MaxStops constrains the number of stops in a flight search.
type MaxStops int

const (
	AnyStops     MaxStops = 0
	NonStop      MaxStops = 1
	OneStop      MaxStops = 2
	TwoPlusStops MaxStops = 3
)

// String returns the human-readable name of the stop filter.
func (m MaxStops) String() string {
	switch m {
	case AnyStops:
		return "any"
	case NonStop:
		return "nonstop"
	case OneStop:
		return "one_stop"
	case TwoPlusStops:
		return "two_plus"
	default:
		return "any"
	}
}

// ParseMaxStops converts a string to a MaxStops value. Case-insensitive.
func ParseMaxStops(s string) (MaxStops, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "any", "0", "":
		return AnyStops, nil
	case "nonstop", "non_stop", "non-stop", "1":
		return NonStop, nil
	case "one_stop", "one-stop", "onestop", "2":
		return OneStop, nil
	case "two_plus", "two-plus", "twoplus", "3":
		return TwoPlusStops, nil
	default:
		return AnyStops, fmt.Errorf("unknown max stops: %q", s)
	}
}

// SortBy controls the ordering of flight search results.
type SortBy int

const (
	SortCheapest      SortBy = 0
	SortDuration      SortBy = 1
	SortDepartureTime SortBy = 2
	SortArrivalTime   SortBy = 3
)

// String returns the human-readable name of the sort order.
func (s SortBy) String() string {
	switch s {
	case SortCheapest:
		return "cheapest"
	case SortDuration:
		return "duration"
	case SortDepartureTime:
		return "departure"
	case SortArrivalTime:
		return "arrival"
	default:
		return "cheapest"
	}
}

// ParseSortBy converts a string to a SortBy value. Case-insensitive.
func ParseSortBy(s string) (SortBy, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "cheapest", "price", "0", "":
		return SortCheapest, nil
	case "duration", "time", "1":
		return SortDuration, nil
	case "departure", "departure_time", "depart", "2":
		return SortDepartureTime, nil
	case "arrival", "arrival_time", "arrive", "3":
		return SortArrivalTime, nil
	default:
		return SortCheapest, fmt.Errorf("unknown sort order: %q", s)
	}
}
