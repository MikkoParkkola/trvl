package hotels

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// RoomType represents a specific room category at a hotel.
type RoomType struct {
	Name              string  `json:"name"`
	Price             float64 `json:"price"`
	NightlyPrice      float64 `json:"nightly_price,omitempty"`
	TotalPrice        float64 `json:"total_price,omitempty"`
	TaxesAndFees      float64 `json:"taxes_and_fees,omitempty"`
	TaxesFeesIncluded *bool   `json:"taxes_fees_included,omitempty"`
	Currency          string  `json:"currency"`
	Provider          string  `json:"provider,omitempty"`
	ProviderURL       string  `json:"provider_url,omitempty"`
	// BookingURLKind is filled when the room is marshalled; see MarshalJSON.
	BookingURLKind models.BookingURLKind `json:"booking_url_kind,omitempty"`
	// Source is the trvl provider that fetched this room; Provider is the
	// seller it reported. Internal only.
	Source          string `json:"-"`
	RateID          string `json:"rate_id,omitempty"`
	RatePlanName    string `json:"rate_plan_name,omitempty"`
	MatchConfidence string `json:"match_confidence,omitempty"`
	// Readiness is the composed booking-readiness verdict (ready|caution|
	// unverified) from roomReadiness: one trustworthy gate over the scattered
	// price, link-durability, identity, and refundability signals. See MIK-6232.
	Readiness          string                      `json:"readiness,omitempty"`
	MaxGuests          int                         `json:"max_guests,omitempty"`
	BedType            string                      `json:"bed_type,omitempty"`
	SizeM2             float64                     `json:"size_m2,omitempty"`
	Description        string                      `json:"description,omitempty"`
	Amenities          []string                    `json:"amenities,omitempty"`
	CancellationPolicy string                      `json:"cancellation_policy,omitempty"`
	Refundable         *bool                       `json:"refundable,omitempty"`
	FreeCancellation   *bool                       `json:"free_cancellation,omitempty"`
	Board              string                      `json:"board,omitempty"`
	BreakfastIncluded  *bool                       `json:"breakfast_included,omitempty"`
	InventoryOptions   []models.RoomInventoryQuote `json:"inventory_options,omitempty"`
	// BudgetStatus is within, over, or not_compared against a per-night cap, set
	// by ApplyRoomTypeBudgetToHotel; empty when no cap was given.
	BudgetStatus string `json:"budget_status,omitempty"`

	nameInvented bool          // trvl made the name up, though the rate is a room's
	guestsStated bool          // MaxGuests is the seller's limit, not perhaps the search's number
	written      []writtenRoom // what each joined seller wrote; see asWritten
}

// RoomAvailability is the response for a room-type search.
type RoomAvailability struct {
	Success  bool       `json:"success"`
	HotelID  string     `json:"hotel_id"`
	Name     string     `json:"name,omitempty"`
	CheckIn  string     `json:"check_in"`
	CheckOut string     `json:"check_out"`
	Rooms    []RoomType `json:"rooms"`
	Notice   string     `json:"notice,omitempty"`
	Error    string     `json:"error,omitempty"`
	// Party is the group the rooms were asked for.
	Party *models.Party `json:"party,omitempty"`
}

// RoomSearchOptions configures a room availability search.
type RoomSearchOptions struct {
	HotelID      string // Google Hotels entity ID
	CheckIn      string // YYYY-MM-DD
	CheckOut     string // YYYY-MM-DD
	Currency     string // e.g. "USD", "EUR"
	Guests       int    // the whole party, children included; defaults to 2 adults
	ChildrenAges []int  // one age per child; the adults are Guests minus these
	Rooms        int    // requested room count
	BookingURL   string // optional Booking.com hotel URL for rich room data
	Location     string // optional city/area hint for search-based fallback
	// LocationKind says whether Location is a place (the default) or the
	// caller's hotel query ("Hotel Sacher" or "Hotel Sacher, Vienna").
	LocationKind LocationKind
	// searchRow marks a lookup the hotel search makes for one of its own rows.
	// It skips Google's room calls: they return no rooms to this client, and
	// five hotels' worth of them right after the search gets it refused.
	searchRow bool
	// googleRefused keeps the relay, which is another way to Google, unasked.
	googleRefused bool
}

// GetRoomAvailability fetches room-level pricing for a specific hotel.
//
// It fetches the hotel entity page and parses AF_initDataCallback blocks
// to extract room type names, prices, and provider information.
//
// When a BookingURL is provided (via opts or the bookingURL parameter),
// the function also fetches the Booking.com detail page to extract rich
// room data (descriptions, amenities, bed types, sizes) and merges those
// rooms into the result.
func GetRoomAvailability(ctx context.Context, hotelID, checkIn, checkOut, currency string) (*RoomAvailability, error) {
	return GetRoomAvailabilityWithOpts(ctx, RoomSearchOptions{
		HotelID:  hotelID,
		CheckIn:  checkIn,
		CheckOut: checkOut,
		Currency: currency,
	})
}

// GetRoomAvailabilityWithOpts fetches room-level pricing with full options,
// including optional Booking.com room enrichment.
//
// Google's entity page now uses deferred data loading via batchexecute RPCs
// that require browser session context. The inline AF_initDataCallback blocks
// are empty. As a fallback, this function searches for the hotel on the
// Google Hotels search page (which still embeds data inline) and constructs
// room entries from the search result price data.
func GetRoomAvailabilityWithOpts(ctx context.Context, opts RoomSearchOptions) (*RoomAvailability, error) {
	av, err := roomAvailabilityFor(ctx, opts)
	if av != nil {
		party := models.NewParty(opts.Guests, opts.ChildrenAges, opts.Rooms)
		av.Party = &party
		if opts.Rooms > 1 && len(av.Rooms) > 0 {
			// Room rates are per room type; none is multiplied by the room count.
			av.Notice = appendNotice(av.Notice, fmt.Sprintf("Room prices are for one room; %d rooms were asked for.", opts.Rooms))
		}
	}
	return av, err
}

func roomAvailabilityFor(ctx context.Context, opts RoomSearchOptions) (*RoomAvailability, error) {
	if opts.HotelID == "" {
		return nil, fmt.Errorf("hotel ID is required")
	}
	if opts.CheckIn == "" || opts.CheckOut == "" {
		return nil, fmt.Errorf("check-in and check-out dates are required")
	}
	if opts.Currency == "" {
		opts.Currency = "USD"
	}

	// Try the entity page first (fast path, works when Google serves inline data).
	// Also capture any location hint extracted from the entity page so the
	// search-page fallback can use it when no Location was provided by the caller
	// (e.g. raw hotel ID lookups from the CLI or MCP without a name hint).
	var rooms []RoomType
	var hotelName, entityLocation string
	var entityErr error
	if !opts.searchRow {
		rooms, hotelName, entityLocation, entityErr = tryEntityPage(ctx, opts)
	}
	if opts.Location == "" && entityLocation != "" {
		// The entity page names the hotel's city: a place, whatever kind of
		// hint the caller declared for its (empty) Location.
		opts.Location, opts.LocationKind = entityLocation, LocationArea
	}

	// Fetch Booking.com rooms to provide room-level data alongside Google's.
	// Runs synchronously before the fallback so Booking data is available
	// regardless of whether the Google entity page returns room data.
	var bookingRooms []RoomType
	var bookingNotice string
	if opts.BookingURL != "" {
		// The room page prices the party in its address: always write the party
		// asked for there (2 adults when none was named), so a link made for
		// other travellers is never used under this party's label.
		bookingURL := withBookingStay(opts.BookingURL, opts.CheckIn, opts.CheckOut, opts.Guests, opts.ChildrenAges)
		br, brErr := FetchBookingRooms(ctx, bookingURL, opts.CheckIn, opts.CheckOut, opts.Currency)
		if brErr != nil {
			// The destination pin refused this URL: the caller asked for a
			// host that is not an https booking.com page, so no request was
			// made. That is a bad request, not a thin result. Degrading to an
			// empty room list here would make a refused destination
			// indistinguishable from a hotel that genuinely has no rooms, and
			// the caller would keep re-sending the URL that can never work.
			if errors.Is(brErr, ErrNotBookingURL) {
				return nil, fmt.Errorf("booking_url %q: %w", opts.BookingURL, brErr)
			}
			slog.Debug("booking rooms fetch failed", "error", logredact.Err(brErr))
			// A bot-wall / 429 / transient 5xx is retryable, not a genuine
			// "no rooms" result. Surface it so the caller knows Booking room
			// pricing was withheld this time rather than silently absent — the
			// same rate-limited-vs-failed distinction the completeness model
			// preserves at the search layer. Hard parse failures stay quiet
			// (the debug log above) since a retry won't help.
			bookingNotice = bookingRateLimitNotice(brErr)
		} else {
			bookingRooms = br
		}
	}

	// Google's entity-page inline room data is dead, but the yY52ce
	// batchexecute RPC still returns the live booking-partner price matrix for
	// the hotel. Pull it and convert each partner price into a property-level
	// room entry. This surfaces the full OTA matrix — including any Booking.com
	// partner URL, which the downstream exact-room Booking.com fetch needs to
	// produce a booking-ready offer.
	// google is this lookup's one Google outcome (#813, #826 design rev 6).
	// Each Google call is merged with the caller's settled decision: a call
	// whose Google data the result uses clears a refusal; otherwise the call's
	// refusal is recorded and no other event can erase it.
	var google googleOutcome
	var entityCall googleCall
	entityCall.note(0, entityErr)
	google.merge(entityCall, len(rooms) > 0)
	if len(rooms) == 0 && !opts.searchRow {
		rpcRooms, rpcName, rpcErr := tryBatchExecutePrices(ctx, opts)
		var rpcCall googleCall
		rpcCall.note(0, rpcErr)
		// Partner prices are Google's data, cached or live.
		google.merge(rpcCall, len(rpcRooms) > 0)
		if len(rpcRooms) > 0 {
			rooms = rpcRooms
			if hotelName == "" {
				hotelName = rpcName
			}
		}
	}

	// Fallback: search for the hotel on the search page by location extracted
	// from the hotel ID's geocoded area. The search page still has inline
	// AF_initDataCallback data. Without a location it asks nobody.
	if len(rooms) == 0 && opts.Location != "" {
		var name string
		rooms, name = trySearchPageFallback(ctx, opts, &google)
		if name != "" {
			hotelName = name
		}
	}

	// Opt-in Google Hotels room-level detail fetch. Google's public yY52ce RPC
	// returns a null payload to static clients (probed 2026-06-25 — see
	// google_room_detail.go), so the per-room matrix is only reachable when an
	// operator supplies a session-holding relay via GOOGLE_HOTELS_DETAIL_API_BASE.
	// When configured this surfaces real room-level Google rates (room_level
	// confidence + ProviderURL); when unconfigured it is a silent no-op. Run it
	// only when the free Google paths have not already produced a verified room,
	// and merge so any existing lead-ins stay while the bookability sort leads
	// with the real room rate.
	var relayNote string
	// A search row with a verified Booking.com room is answered: waiting for a slow
	// relay could cost it that room at the search's deadline.
	answered := opts.searchRow && hasVerifiedRoom(bookingRooms)
	if googleRoomDetailConfigured() && !opts.googleRefused && !answered && (len(rooms) == 0 || !hasVerifiedRoom(rooms)) {
		if len(opts.ChildrenAges) > 0 {
			// The relay's request has no field for children: it is not asked,
			// and the reply says so rather than leaving a silent gap.
			relayNote = "The configured Google room-detail relay was not asked: its request cannot carry the children's ages."
		}
		detailRooms, detailName, detailCall := tryGoogleRoomDetail(ctx, opts)
		// Relay rates are Google's data.
		google.merge(detailCall, len(detailRooms) > 0)
		if len(detailRooms) > 0 {
			if len(rooms) == 0 {
				rooms = detailRooms
			} else {
				rooms = mergeRoomTypes(rooms, detailRooms)
			}
			if hotelName == "" {
				hotelName = detailName
			}
		}
	}
	// One Google clause, decided after every Google call, worded as for Agoda
	// and Booking.com.
	notice := appendNotice(providerRateLimitNotice("Google Hotels", google.Err()), relayNote)

	// The Booking.com rooms fetched above are merged only at the end, but a
	// verified one already answers what SerpAPI and Agoda would be asked for,
	// so both gates count it (#828).
	bookingVerified := hasVerifiedRoom(bookingRooms)

	// SerpAPI is the richest room source we have (named rooms, stay totals,
	// refundability) but every lookup spends metered
	// quota. Consult it only when the free Google paths could not produce a
	// verified room-level price -- i.e. nothing at all, or only sub-verified
	// lead-ins / "similar" matches. This upgrades a weak Google result (e.g. a
	// nightly-only "similar" price that downgrades to caution) into a
	// booking-ready offer, without burning a search when Google already
	// returned a verified room.
	if !bookingVerified && (len(rooms) == 0 || !hasVerifiedRoom(rooms)) {
		serpRooms, serpName, serpNotice := trySerpAPIRoomFallback(ctx, opts)
		if len(serpRooms) > 0 {
			if len(rooms) == 0 {
				rooms = serpRooms
			} else {
				// Keep Google's lead-ins, add SerpAPI's verified rooms.
				rooms = mergeRoomTypes(rooms, serpRooms)
			}
			notice = appendNotice(notice, serpNotice)
			if hotelName == "" {
				hotelName = serpName
			}
		} else if serpNotice != "" {
			// SerpAPI returned no rooms but flagged a retryable rate-limit;
			// surface it rather than silently degrading to no upgrade.
			notice = appendNotice(notice, serpNotice)
		}
	}

	// Consult Agoda for a room-level rate when the free Google paths (and the
	// optional SerpAPI upgrade) still produced no verified room price. Agoda is
	// key-free and its search already carries per-room inventory, so this adds a
	// real second priced provider to the drill-down without burning the hot
	// path. Merge so any Google lead-ins stay; bookability sort below leads with
	// whichever provider actually has a bookable price. The rooms check runs
	// again here so a verified SerpAPI room merged above also spares Agoda.
	if !bookingVerified && (len(rooms) == 0 || !hasVerifiedRoom(rooms)) {
		if agodaRooms, agodaNotice := agodaRoomLevelFn(ctx, opts); len(agodaRooms) > 0 {
			if len(rooms) == 0 {
				rooms = agodaRooms
			} else {
				rooms = mergeRoomTypes(rooms, agodaRooms)
			}
		} else if agodaNotice != "" {
			// Agoda room data was withheld by a retryable bot-wall, not absent.
			notice = appendNotice(notice, agodaNotice)
		}
	}

	// Merge Booking.com rooms with Google rooms if both are available.
	if len(bookingRooms) > 0 {
		rooms = mergeRoomTypes(rooms, bookingRooms)
	} else if bookingNotice != "" {
		// Booking room data was withheld by a retryable bot-wall, not absent.
		notice = appendNotice(notice, bookingNotice)
	}

	// Lead with the rooms that carry a real, bookable price. Sources are merged
	// in fetch order (Google entity, partner matrix, search fallback, SerpAPI,
	// Booking) so a property-level lead-in can otherwise sit above a verified
	// room-level rate. Order by bookability (exact > similar > property-level
	// lead-in), then cheapest-first within a tier, so the most actionable price
	// surfaces first and unpriced lead-ins sink to the bottom.
	sortRoomsByBookability(rooms)

	// Compose the per-room booking-readiness verdict over the now-final trust
	// signals (price, link durability, room identity, refundability). One gate
	// the agent and CLI can lead with instead of re-deriving from scattered
	// fields. See MIK-6232.
	for i := range rooms {
		rooms[i].Readiness = roomReadiness(rooms[i])
		// Callers compare sellers by name, so none leaves blank: not the
		// room's, and not a quote's (a blank quote is the room's own seller).
		rooms[i].Provider = roomSeller(rooms[i])
		for j := range rooms[i].InventoryOptions {
			if strings.TrimSpace(rooms[i].InventoryOptions[j].Provider) == "" {
				rooms[i].InventoryOptions[j].Provider = rooms[i].Provider
			}
		}
	}

	return &RoomAvailability{
		Success:  true,
		HotelID:  opts.HotelID,
		Name:     hotelName,
		CheckIn:  opts.CheckIn,
		CheckOut: opts.CheckOut,
		Rooms:    rooms,
		Notice:   notice,
	}, nil
}
