package mcp

import (
	"context"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

var yes, no = boolPtr(true), boolPtr(false)

// allIn is one row of the Harbour Inn: a stay total with taxes in it.
func allIn(shop string, total float64, edit func(*hotels.RoomType)) hotels.RoomType {
	r := hotels.RoomType{Name: "Harbour Double", Source: "harbourfeed", Provider: shop, Price: total, TotalPrice: total, TaxesFeesIncluded: yes, Currency: "EUR"}
	if edit != nil {
		edit(&r)
	}
	return r
}

func dollarsAt(t *testing.T, rate float64) {
	t.Helper()
	orig := convertRateFunc
	t.Cleanup(func() { convertRateFunc = orig })
	convertRateFunc = func(from, to string) (float64, bool) { return rate, from == "USD" && to == "EUR" && rate > 0 }
}

func harbourInn(t *testing.T, rows ...hotels.RoomType) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	stubHotelSearch(t, []models.HotelResult{{Name: "Harbour Inn", HotelID: "harbour", Price: 90, Currency: "EUR"}})
	stubRoomsAndAmenities(t, 1, 1)
	stubRoomList(t, rows)
}

// The rate that leads is the best room match, then the best fit, then the
// firmest price, then the lowest one; the hotel's verified rate agrees.
func TestDetailsLeadWithTheRateThatFits(t *testing.T) {
	refund := func(v *bool) func(*hotels.RoomType) {
		return func(r *hotels.RoomType) { r.Refundable, r.FreeCancellation = v, v }
	}
	meals := func(v *bool) func(*hotels.RoomType) {
		return func(r *hotels.RoomType) { r.BreakfastIncluded = v }
	}
	usd := func(r *hotels.RoomType) { r.Currency = "USD" }
	for _, tc := range []struct {
		about     string
		wish      map[string]any
		dollar    float64
		rows      []hotels.RoomType
		offer     float64 // the first offer's total, in EUR
		rate      float64 // verified_rate's total, as the seller states it
		unmatched bool
	}{
		{"refundable", map[string]any{"refundable_required": true}, 0,
			[]hotels.RoomType{allIn("Quayside", 180, refund(no)), allIn("Quayside", 210, refund(yes))}, 210, 210, false},
		{"free cancellation at another shop", map[string]any{"free_cancellation": true}, 0,
			[]hotels.RoomType{allIn("Quayside", 180, refund(no)), allIn("Lanternstay", 210, refund(yes))}, 210, 210, false},
		{"breakfast", map[string]any{"meal_plan": true}, 0,
			[]hotels.RoomType{allIn("Quayside", 180, meals(no)), allIn("Quayside", 205, meals(yes))}, 205, 205, false},
		{"two fit, the cheaper leads", map[string]any{"refundable_required": true}, 0,
			[]hotels.RoomType{allIn("Quayside", 230, refund(yes)), allIn("Lanternstay", 210, refund(yes)), allIn("Quayside", 180, refund(no))}, 210, 210, false},
		{"none fits, unknown before broken", map[string]any{"refundable_required": true}, 0,
			[]hotels.RoomType{allIn("Quayside", 180, refund(no)), allIn("Lanternstay", 210, nil)}, 210, 210, true},
		{"a hotel-level price that fits", map[string]any{"refundable_required": true}, 0,
			[]hotels.RoomType{allIn("Quayside", 180, refund(no)), allIn("Lanternstay", 150, func(r *hotels.RoomType) {
				refund(yes)(r)
				r.MatchConfidence = models.RoomInventoryMatchPropertyLevelOnly
			})}, 180, 180, true},
		{"confirmed before cheaper", nil, 0,
			[]hotels.RoomType{allIn("Quayside", 100, func(r *hotels.RoomType) { r.TaxesFeesIncluded = nil }), allIn("Lanternstay", 110, nil)}, 110, 110, false},
		{"dollars that convert to less", nil, 0.9,
			[]hotels.RoomType{allIn("Quayside", 190, nil), allIn("Lanternstay", 200, usd)}, 180, 200, false},
		{"dollars with no exchange rate", nil, 0,
			[]hotels.RoomType{allIn("Quayside", 190, nil), allIn("Lanternstay", 150, usd)}, 190, 190, false},
	} {
		t.Run(tc.about, func(t *testing.T) {
			dollarsAt(t, tc.dollar)
			harbourInn(t, tc.rows...)
			args := mergeArgs(budgetDetailArgs, tc.wish)
			_, structured, err := handleSearchHotelsWithDetails(context.Background(), args, nil, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			inn := structured.(hotelDetailsSearchResponse).Hotels[0]
			if len(inn.AccommodationOffers) == 0 || inn.VerifiedRate == nil {
				t.Fatalf("no offer or no verified rate: %+v", inn)
			}
			if got := inn.AccommodationOffers[0]; got.TotalPrice != tc.offer || got.CriteriaMatched == tc.unmatched {
				t.Errorf("offer leads with %v, matched %v (missing %v, unknown %v); want %v, matched %v",
					got.TotalPrice, got.CriteriaMatched, got.MissingCriteria, got.UnknownCriteria, tc.offer, !tc.unmatched)
			}
			if inn.VerifiedRate.TotalPrice != tc.rate {
				t.Errorf("verified_rate is %v, want %v", inn.VerifiedRate.TotalPrice, tc.rate)
			}
		})
	}
}

func TestAccommodationSearchFindsTheRateThatFits(t *testing.T) {
	harbourInn(t,
		allIn("Quayside", 180, func(r *hotels.RoomType) { r.FreeCancellation = no }),
		allIn("Quayside", 210, func(r *hotels.RoomType) { r.FreeCancellation = yes }))
	_, structured, err := handleSearchAccommodations(context.Background(),
		mergeArgs(budgetDetailArgs, map[string]any{"free_cancellation_required": true}), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := structured.(accommodationSearchResponse); got.Count != 1 || got.Offers[0].TotalPrice != 210 {
		t.Errorf("found %d offers: %+v; want the 210 one", got.Count, got.Offers)
	}
}

// quoted is one room whose rates come from several shops; its own headline is
// none of them, so no rate borrows from it.
func quoted(quotes ...models.RoomInventoryQuote) []hotels.RoomType {
	return []hotels.RoomType{{Name: "Harbour Double", Provider: "Front Desk", Price: 999, Currency: "EUR", InventoryOptions: quotes}}
}

func lead(t *testing.T, need models.AccommodationNeed, quotes ...models.RoomInventoryQuote) models.AccommodationOffer {
	t.Helper()
	offers := accommodationOffersFromRooms(models.HotelResult{Name: "Harbour Inn", Currency: "EUR"}, quoted(quotes...), need, time.Unix(1_800_000_000, 0))
	if len(offers) != 1 {
		t.Fatalf("%d offers, want 1", len(offers))
	}
	return offers[0]
}

func TestLeadingRateWithoutAskedCurrency(t *testing.T) {
	euros := models.RoomInventoryQuote{Provider: "Quayside", TotalPrice: 190, Currency: "EUR"}
	dollars := func(total float64) models.RoomInventoryQuote {
		return models.RoomInventoryQuote{Provider: "Lanternstay", TotalPrice: total, Currency: "USD"}
	}
	dollarsAt(t, 0.9)
	if got := lead(t, models.AccommodationNeed{}, euros, dollars(200)); got.TotalPrice != 200 || got.Currency != "USD" {
		t.Errorf("leads with %v %s, want 200 USD, worth 180 EUR", got.TotalPrice, got.Currency)
	}
	dollarsAt(t, 0)
	if got := lead(t, models.AccommodationNeed{}, dollars(150), euros); got.Currency != "EUR" {
		t.Errorf("leads with %v %s; a price that cannot be compared must not win", got.TotalPrice, got.Currency)
	}
}

func TestStayTotalLeadsOverNightOnly(t *testing.T) {
	night := models.RoomInventoryQuote{Provider: "Quayside", NightlyPrice: 100, Currency: "EUR", PriceConfidence: models.PriceConfidenceRoomLevel}
	total := models.RoomInventoryQuote{Provider: "Lanternstay", TotalPrice: 180, Currency: "EUR", PriceConfidence: models.PriceConfidenceRoomLevel}
	if got := lead(t, models.AccommodationNeed{}, night, total); got.TotalPrice != 180 {
		t.Errorf("leads with %v a night, want the 180 total", got.NightlyPrice)
	}
}

// With a known stay a night price is weighed as that many nights. That sum only
// orders the rates: the answer keeps the seller's night price and tax note.
func TestNightPriceWeighsAsTheWholeStay(t *testing.T) {
	total := models.RoomInventoryQuote{Provider: "Lanternstay", TotalPrice: 300, Currency: "EUR", PriceConfidence: models.PriceConfidenceRoomLevel}
	stay := models.AccommodationNeed{CheckIn: "2027-03-10", CheckOut: "2027-03-13"}
	for _, tc := range []struct {
		about string
		need  models.AccommodationNeed
		night float64
		shop  string
	}{
		{"three nights at 95 beat 300", stay, 95, "Quayside"},
		{"three nights at 105 do not", stay, 105, "Lanternstay"},
		{"no dates", models.AccommodationNeed{}, 95, "Lanternstay"},
	} {
		night := models.RoomInventoryQuote{Provider: "Quayside", NightlyPrice: tc.night, TaxesFeesIncluded: no, Currency: "EUR", PriceConfidence: models.PriceConfidenceRoomLevel}
		for _, order := range [][]models.RoomInventoryQuote{{night, total}, {total, night}} {
			got := lead(t, tc.need, order...)
			if got.Provider != tc.shop {
				t.Errorf("%s: %s leads, want %s", tc.about, got.Provider, tc.shop)
			}
			if got.Provider == "Quayside" && (got.NightlyPrice != tc.night || got.TotalPrice != 0 || got.TaxesFeesIncluded == nil || *got.TaxesFeesIncluded) {
				t.Errorf("%s: shown as %v a night, %v in total, taxes in: %v; want the seller's own words", tc.about, got.NightlyPrice, got.TotalPrice, got.TaxesFeesIncluded)
			}
		}
	}
}

// Whatever order the shops answer in, one rate leads. Every triple is tried in
// every order, so a comparison that runs in a circle shows up too.
func TestLeadingRateIgnoresArrivalOrder(t *testing.T) {
	dollarsAt(t, 0.9)
	rng := rand.New(rand.NewSource(12054))
	pick := func(from ...string) string { return from[rng.Intn(len(from))] }
	pool := make([]models.RoomInventoryQuote, 24)
	for i := range pool {
		q := models.RoomInventoryQuote{
			Provider: pick("Quayside", "Lanternstay"), RateID: fmt.Sprint("r", i), Currency: pick("EUR", "USD", "XXX"),
			MatchConfidence: pick(models.RoomInventoryMatchExact, models.RoomInventoryMatchExact, models.RoomInventoryMatchSimilar),
			PriceConfidence: pick(models.PriceConfidenceVerified, models.PriceConfidenceRoomLevel),
			Refundable:      []*bool{nil, yes, no}[rng.Intn(3)],
		}
		if price := float64(100 + 10*rng.Intn(3)); rng.Intn(2) == 0 {
			q.TotalPrice = price
		} else {
			q.NightlyPrice = price
		}
		pool[i] = q
	}
	key := func(o models.AccommodationOffer, quotes []models.RoomInventoryQuote) string {
		return fmt.Sprintln(o.Provider, o.Currency, o.NightlyPrice, o.TotalPrice, o.PriceConfidence, o.CriteriaMatched, o.MissingCriteria, o.UnknownCriteria)
	}
	need := models.AccommodationNeed{RefundableRequired: true, Currency: "EUR"}
	for a := range pool {
		for b := range a {
			for c := range b {
				x, y, z := pool[a], pool[b], pool[c]
				first := ""
				for _, order := range [][]models.RoomInventoryQuote{{x, y, z}, {x, z, y}, {y, x, z}, {y, z, x}, {z, x, y}, {z, y, x}} {
					got := key(lead(t, need, order...), order)
					if first == "" {
						first = got
					} else if got != first {
						t.Fatalf("rates %d, %d, %d: one order leads with %s another with %s", a, b, c, first, got)
					}
				}
			}
		}
	}
	first := key(lead(t, need, pool...), pool)
	for range 50 {
		rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
		if got := key(lead(t, need, pool...), pool); got != first {
			t.Fatalf("shuffled rates lead with %s, before with %s", got, first)
		}
	}
}

// Two rates at one price stay two when any term sets them apart; in the offer
// list a term left out is not the same as "no".
func TestRatesApartByOneTerm(t *testing.T) {
	plain := allIn("Quayside", 180, nil)
	for _, tc := range []struct {
		about  string
		a, b   func(*hotels.RoomType)
		listed int // prices in the offer
		merged int // rows left when b is a search row and a the room page's
	}{
		{"nothing", nil, nil, 1, 1},
		{"rate ID", func(r *hotels.RoomType) { r.RateID = "a" }, func(r *hotels.RoomType) { r.RateID = "b" }, 2, 2},
		{"board", func(r *hotels.RoomType) { r.Board = "Room only" }, func(r *hotels.RoomType) { r.Board = "Half board" }, 2, 2},
		{"breakfast", func(r *hotels.RoomType) { r.BreakfastIncluded = no }, func(r *hotels.RoomType) { r.BreakfastIncluded = yes }, 2, 2},
		{"refund", func(r *hotels.RoomType) { r.Refundable = no }, func(r *hotels.RoomType) { r.Refundable = yes }, 2, 2},
		{"refund, one silent", func(r *hotels.RoomType) { r.Refundable = no }, nil, 2, 1},
		{"free cancellation", func(r *hotels.RoomType) { r.FreeCancellation = no }, func(r *hotels.RoomType) { r.FreeCancellation = yes }, 2, 2},
		{"taxes", nil, func(r *hotels.RoomType) { r.TaxesFeesIncluded = no }, 2, 2},
	} {
		t.Run(tc.about, func(t *testing.T) {
			a, b := plain, plain
			if tc.a != nil {
				tc.a(&a)
			}
			if tc.b != nil {
				tc.b(&b)
			}
			offers := accommodationOffersFromRooms(models.HotelResult{Name: "Harbour Inn"}, []hotels.RoomType{a, b}, models.AccommodationNeed{}, time.Unix(1_800_000_000, 0))
			if len(offers) != 1 || len(offers[0].InventoryOptions) != tc.listed {
				t.Errorf("offers = %+v, want one with %d prices", offers, tc.listed)
			}
			if got := len(mergeDetailAndSearchInventoryRooms([]hotels.RoomType{a}, []hotels.RoomType{b})); got != tc.merged {
				t.Errorf("%d rows after adding the search row, want %d", got, tc.merged)
			}
		})
	}
}

func TestCompletenessCountsShops(t *testing.T) {
	rate := func(shop string, total float64) models.RoomInventoryQuote {
		return models.RoomInventoryQuote{Provider: shop, TotalPrice: total, Currency: "EUR", MatchConfidence: models.RoomInventoryMatchExact}
	}
	if got := lead(t, models.AccommodationNeed{}, rate("Quayside", 180), rate("quayside", 210)).InventoryCompleteness; got != models.RoomInventoryCompletenessSingleProvider {
		t.Errorf("one shop with two rates reads %q", got)
	}
	if got := lead(t, models.AccommodationNeed{}, rate("Quayside", 180), rate("Lanternstay", 210)).InventoryCompleteness; got != models.RoomInventoryCompletenessMultiProviderExact {
		t.Errorf("two shops read %q", got)
	}
}

func cutDetails(t *testing.T, rooms []hotels.RoomType) []hotelWithDetails {
	t.Helper()
	harbourInn(t, rooms...)
	got := callGroundTool(t, "search_hotels_with_details", mergeArgs(budgetDetailArgs, map[string]any{"free_cancellation": true}))
	if got.isError {
		t.Fatalf("isError: %s", got.errText)
	}
	assertUnderPromise(t, got)
	_, structured, err := handleSearchHotelsWithDetails(context.Background(), mergeArgs(budgetDetailArgs, map[string]any{"free_cancellation": true}), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	shown := structured.(hotelDetailsSearchResponse).Hotels
	if shown[0].RoomsOmitted == 0 {
		t.Fatal("the fixture should force a cut")
	}
	return shown
}

// The one room that fits is the dearest of eighty. The cut has to leave it.
func TestReplyCutKeepsTheOnlyRoomThatFits(t *testing.T) {
	rooms := budgetRooms(80, 1500)
	for i := range rooms {
		rooms[i].FreeCancellation = boolPtr(i == 0)
	}
	inn := cutDetails(t, rooms)[0]
	if inn.VerifiedRate == nil || inn.VerifiedRate.RoomName != "Room 00" {
		t.Errorf("verified_rate = %+v, want Room 00", inn.VerifiedRate)
	}
	if !slices.ContainsFunc(inn.AccommodationOffers, func(o models.AccommodationOffer) bool { return o.RoomName == "Room 00" && o.CriteriaMatched }) {
		t.Errorf("no matching offer among the %d shown", len(inn.AccommodationOffers))
	}
}

// Each room has a cheap rate that breaks the wish and a dear one that fits, on
// rows of their own. A room that stays keeps both.
func TestReplyCutKeepsEveryRateOfARoom(t *testing.T) {
	var rooms []hotels.RoomType
	for i := range 40 {
		for _, r := range []hotels.RoomType{{Price: float64(100 + i), FreeCancellation: no}, {Price: float64(1000 + i), FreeCancellation: yes}} {
			r.Name, r.Provider, r.Currency, r.Description = budgetRoomName(i), "Quayside", "EUR", strings.Repeat("r", 1500)
			rooms = append(rooms, r)
		}
	}
	inn := cutDetails(t, rooms)[0]
	for _, o := range inn.AccommodationOffers {
		if !o.CriteriaMatched || len(o.InventoryOptions) != 2 {
			t.Errorf("%s: matched %v with %d rates; want both rates and the one that fits in front", o.RoomName, o.CriteriaMatched, len(o.InventoryOptions))
		}
	}
	if !slices.ContainsFunc(inn.AccommodationOffers, func(o models.AccommodationOffer) bool { return o.RoomName == inn.VerifiedRate.RoomName }) {
		t.Errorf("verified_rate names %s, which is not shown", inn.VerifiedRate.RoomName)
	}
}

// Two sightings of one rate count as the firmer one, whichever came first.
func TestRepeatedRateKeepsTheFirmerSighting(t *testing.T) {
	loose := models.RoomInventoryQuote{Provider: "Quayside", TotalPrice: 180, Currency: "EUR", MatchConfidence: models.RoomInventoryMatchExact, PriceConfidence: models.PriceConfidenceUnverified}
	firm := loose
	firm.PriceConfidence = models.PriceConfidenceVerified
	for _, order := range [][]models.RoomInventoryQuote{{loose, firm}, {firm, loose}} {
		if got := lead(t, models.AccommodationNeed{}, order...); got.PriceConfidence != models.PriceConfidenceVerified || len(got.InventoryOptions) != 1 {
			t.Errorf("%d prices, the leader %q; want one, verified", len(got.InventoryOptions), got.PriceConfidence)
		}
	}
}

func TestQuoteBorrowsNeitherOverItsOwnWords(t *testing.T) {
	room := allIn("Quayside", 180, func(r *hotels.RoomType) { r.Refundable, r.BreakfastIncluded = yes, yes })
	fill := func(q models.RoomInventoryQuote) models.RoomInventoryQuote {
		q.Provider, q.TotalPrice, q.Currency = "Quayside", 180, "EUR"
		return completeRoomInventoryQuote(q, room, models.AccommodationNeed{}, time.Unix(1_800_000_000, 0))
	}
	if got := fill(models.RoomInventoryQuote{Refundable: no}); got.BreakfastIncluded != nil {
		t.Error("a non-refundable rate took breakfast from the refundable one")
	}
	if got := fill(models.RoomInventoryQuote{PriceConfidence: models.PriceConfidenceUnverified}); got.PriceConfidence != models.PriceConfidenceUnverified || got.PriceBasis == "" {
		t.Errorf("trust = %q on %q; want the quote's own doubt and the room's basis", got.PriceConfidence, got.PriceBasis)
	}
}

func TestSearchRowWithAnotherCaseInItsRateID(t *testing.T) {
	a := allIn("Quayside", 180, func(r *hotels.RoomType) { r.RateID = "Rate-a" })
	b := allIn("Quayside", 180, func(r *hotels.RoomType) { r.RateID = "rate-a" })
	if got := mergeDetailAndSearchInventoryRooms([]hotels.RoomType{a}, []hotels.RoomType{b}); len(got) != 2 {
		t.Errorf("%d rows, want 2", len(got))
	}
}

func TestVerifiedRateTellsWhenItsPriceWasSeen(t *testing.T) {
	seen, now := time.Unix(1_700_000_000, 0), time.Unix(1_800_000_000, 0)
	h := hotelWithDetails{checkedAt: now, RoomTypes: quoted(models.RoomInventoryQuote{Provider: "Quayside", TotalPrice: 180, Currency: "EUR", CheckedAt: seen})}
	if h.priceRooms(models.AccommodationNeed{}); !h.VerifiedRate.RetrievedAt.Equal(seen) {
		t.Errorf("retrieved_at = %v, want %v", h.VerifiedRate.RetrievedAt, seen)
	}
}

// A sighting's room match counts before its price trust, and equal ones settle
// the same way in any order: the later check wins.
func TestRepeatedRateSettlesByMatchThenTime(t *testing.T) {
	early, late := time.Unix(1_700_000_000, 0), time.Unix(1_700_000_900, 0)
	exact := models.RoomInventoryQuote{Provider: "Quayside", TotalPrice: 180, Currency: "EUR", MatchConfidence: models.RoomInventoryMatchExact, PriceConfidence: models.PriceConfidenceUnverified, CheckedAt: early}
	similar := exact
	similar.MatchConfidence, similar.PriceConfidence, similar.PriceBasis = models.RoomInventoryMatchSimilar, models.PriceConfidenceVerified, models.PriceBasisTaxInclusiveTotal
	fresh := exact
	fresh.CheckedAt, fresh.ProviderURL = late, "https://quayside.example/late"
	for _, tc := range []struct {
		about      string
		a, b, want models.RoomInventoryQuote
	}{{"match before trust", exact, similar, exact}, {"later check", exact, fresh, fresh}} {
		for _, order := range [][]models.RoomInventoryQuote{{tc.a, tc.b}, {tc.b, tc.a}} {
			got := appendRoomInventoryQuotes(nil, order...)
			if len(got) != 1 || got[0].MatchConfidence != tc.want.MatchConfidence || got[0].ProviderURL != tc.want.ProviderURL {
				t.Errorf("%s: kept %+v, want %+v", tc.about, got, tc.want)
			}
		}
	}
}

func TestQuoteOfAnotherRateIsNotTheRooms(t *testing.T) {
	room := allIn("Quayside", 180, func(r *hotels.RoomType) {
		r.RateID, r.Board, r.CancellationPolicy = "Rate-a", "Half board", "Free until 1 March"
	})
	same := models.RoomInventoryQuote{Provider: "Quayside", RateID: "Rate-a", Board: "half board ", CancellationPolicy: "Free until 1 March", TotalPrice: 180, Currency: "EUR"}
	if !quoteIsRoomsRate(same, room) {
		t.Error("the room's own rate was not recognised")
	}
	for what, change := range map[string]func(*models.RoomInventoryQuote){
		"rate ID": func(q *models.RoomInventoryQuote) { q.RateID = "rate-a" },
		"board":   func(q *models.RoomInventoryQuote) { q.Board = "Room only" },
		"policy":  func(q *models.RoomInventoryQuote) { q.CancellationPolicy = "Non-refundable" },
	} {
		other := same
		change(&other)
		if quoteIsRoomsRate(other, room) {
			t.Errorf("a quote with another %s passes for the room's rate", what)
		}
	}
}

func TestSearchRowWithSpacedBoardIsNoNewRate(t *testing.T) {
	a := allIn("Quayside", 180, func(r *hotels.RoomType) { r.Board = "Breakfast" })
	b := allIn("Quayside", 180, func(r *hotels.RoomType) { r.Board = "breakfast " })
	if got := mergeDetailAndSearchInventoryRooms([]hotels.RoomType{a}, []hotels.RoomType{b}); len(got) != 1 {
		t.Errorf("%d rows, want 1", len(got))
	}
}

func TestOfferTellsWhenItsPriceWasSeen(t *testing.T) {
	seen := time.Unix(1_700_000_000, 0)
	got := lead(t, models.AccommodationNeed{}, models.RoomInventoryQuote{Provider: "Quayside", TotalPrice: 180, Currency: "EUR", CheckedAt: seen})
	if !got.CheckedAt.Equal(seen) {
		t.Errorf("checked_at = %v, want %v", got.CheckedAt, seen)
	}
}

// A price that is the stay total is no price per night.
func TestStayTotalIsNotShownAsANightPrice(t *testing.T) {
	h := hotelWithDetails{RoomTypes: []hotels.RoomType{allIn("Quayside", 500, nil)}}
	h.priceRooms(models.AccommodationNeed{CheckIn: "2027-03-10", CheckOut: "2027-03-15"})
	if o, v := h.AccommodationOffers[0], h.VerifiedRate; o.NightlyPrice != 0 || v.NightlyPrice != 0 || o.TotalPrice != 500 || v.TotalPrice != 500 {
		t.Errorf("offer %v a night, %v in total; verified_rate %v and %v; want 500 in total only", o.NightlyPrice, o.TotalPrice, v.NightlyPrice, v.TotalPrice)
	}
}

// One room can fill the reply with its rates alone. Rows go then, but not the
// one with the rate that fits.
func TestReplyCutTrimsTheRatesOfASingleRoom(t *testing.T) {
	rooms := budgetRooms(80, 1500)
	for i := range rooms {
		rooms[i].Name = "Harbour Double"
		rooms[i].FreeCancellation = boolPtr(i == 0)
	}
	inn := cutDetails(t, rooms)[0]
	if inn.VerifiedRate == nil || inn.VerifiedRate.Price != rooms[0].Price {
		t.Errorf("verified_rate = %+v, want the %v that fits", inn.VerifiedRate, rooms[0].Price)
	}
	if !slices.ContainsFunc(inn.RoomTypes, func(r hotels.RoomType) bool { return r.Price == rooms[0].Price }) {
		t.Errorf("the row that fits is not among the %d shown", len(inn.RoomTypes))
	}
}

// Cutting the 30 m² room must not fold the 20 m² one into the row without a
// size: that row lacks the wifi, so the room would stop fitting and be cut too.
func TestReplyCutKeepsRoomsApartWhenANamesakeGoes(t *testing.T) {
	rooms := budgetRooms(80, 1500)
	for i := range rooms {
		rooms[i].Amenities = []string{"wifi"}
	}
	for i := range 3 {
		rooms[i].Name = "Harbour Double"
	}
	rooms[0].SizeM2, rooms[0].Price, rooms[0].FreeCancellation = 20, 1000, yes
	rooms[1].SizeM2, rooms[1].Price, rooms[1].FreeCancellation = 30, 2000, no
	rooms[2].Price, rooms[2].Amenities = 500, nil
	harbourInn(t, rooms...)
	args := mergeArgs(budgetDetailArgs, map[string]any{"free_cancellation": true, "amenities": "wifi"})
	_, structured, err := handleSearchHotelsWithDetails(context.Background(), args, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	inn := structured.(hotelDetailsSearchResponse).Hotels[0]
	if inn.RoomsOmitted == 0 {
		t.Fatal("the fixture should force a cut")
	}
	if !slices.ContainsFunc(inn.RoomTypes, func(r hotels.RoomType) bool { return r.SizeM2 == 20 }) {
		t.Errorf("the only room that fits was cut; verified_rate = %+v", inn.VerifiedRate)
	}
	if v := inn.VerifiedRate; v == nil || v.Price != 1000 {
		t.Errorf("verified_rate = %+v, want the 1000 of the room that fits", v)
	}
}

// Rooms that share a name are told apart by size only while both are listed.
// The one behind the verified rate stays when its namesake goes.
func TestReplyCutKeepsTheRoomWhoseNamesakeGoes(t *testing.T) {
	rooms := budgetRooms(80, 1500)
	for i := range rooms {
		rooms[i].FreeCancellation = boolPtr(i == 1)
	}
	rooms[0].Name, rooms[1].Name = "Harbour Double", "Harbour Double"
	rooms[0].SizeM2, rooms[1].SizeM2 = 30, 20
	inn := cutDetails(t, rooms)[0]
	if !slices.ContainsFunc(inn.RoomTypes, func(r hotels.RoomType) bool { return r.SizeM2 == 20 }) {
		t.Errorf("the only room that fits was cut; verified_rate = %+v", inn.VerifiedRate)
	}
}
