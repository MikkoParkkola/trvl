package mcp

import (
	"maps"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotels"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// cabin is one row of the Pinewood Inn: who fetched it, who sells it, how big
// it is and what a night costs.
type cabin struct {
	via, shop string
	m2, night float64
}

func (c cabin) row() hotels.RoomType {
	return hotels.RoomType{Name: "Birch Cabin", Source: c.via, Provider: c.shop, SizeM2: c.m2, NightlyPrice: c.night, Currency: "SEK"}
}

// Each case lists the offers a guest gets, as offer ID and number of prices.
func TestOffersFollowTheFetchedSource(t *testing.T) {
	const plain = "pinewood|room|birch cabin"
	for _, tc := range []struct {
		about  string
		cabins []cabin
		offers map[string]int
	}{
		{"one source keeps the short ID", []cabin{{"agoda", "Agoda", 18, 700}}, map[string]int{plain: 1}},
		{"one source, two shops, one offer", []cabin{{"serpapi", "Nordtrip", 18, 700}, {"serpapi", "Fjordbeds", 18, 650}}, map[string]int{plain: 2}},
		{"two sizes from two sources", []cabin{{"agoda", "Agoda", 18, 700}, {"serpapi", "Nordtrip", 41, 1200}},
			map[string]int{plain + "|via:agoda": 1, plain + "|via:serpapi": 1}},
		{"two sources that look alike", []cabin{{"serpapi", "Nordtrip", 18, 650}, {"agoda", "Agoda", 18, 700}},
			map[string]int{plain + "|via:agoda": 1, plain + "|via:serpapi": 1}},
		{"two sizes from one source", []cabin{{"agoda", "Agoda", 18, 700}, {"agoda", "Agoda", 41, 1200}, {"agoda", "Agoda", 41, 1300}},
			map[string]int{plain + "|via:agoda|size:18": 1, plain + "|via:agoda|size:41": 2}},
		{"an unstated size is no other room", []cabin{{"agoda", "Agoda", 18, 700}, {"agoda", "Agoda", 0, 750}}, map[string]int{plain: 2}},
		{"a search row without source", []cabin{{"google_hotels", "Google Hotels", 18, 700}, {"", "Google Hotels", 18, 750}}, map[string]int{plain: 2}},
	} {
		t.Run(tc.about, func(t *testing.T) {
			var rows []hotels.RoomType
			for _, c := range tc.cabins {
				rows = append(rows, c.row())
			}
			got := map[string]int{}
			for _, o := range accommodationOffersFromRooms(models.HotelResult{HotelID: "Pinewood"}, rows, models.AccommodationNeed{Adults: 1}, time.Now()) {
				if _, taken := got[o.OfferID]; taken {
					t.Errorf("two offers share the ID %q", o.OfferID)
				}
				got[o.OfferID] += len(o.InventoryOptions)
			}
			if !maps.Equal(got, tc.offers) {
				t.Errorf("prices per offer = %v, want %v", got, tc.offers)
			}
		})
	}
}

// Terms that both sides state and that differ make two rates.
func TestSearchRateWithOtherTermsIsNew(t *testing.T) {
	for _, tc := range []struct {
		haveID, foundID, havePolicy, foundPolicy string
		repeat                                   bool
	}{{"x1", "x2", "", "", false}, {"x1", "", "", "", true}, {"", "", "Free", "None", false}, {"", "", "Free", "", true}, {"x1", "x1", "Free", "free", true}} {
		have, found := cabin{"agoda", "Agoda", 18, 700}.row(), cabin{"agoda", "Agoda", 18, 700}.row()
		have.RateID, have.CancellationPolicy = tc.haveID, tc.havePolicy
		found.RateID, found.CancellationPolicy = tc.foundID, tc.foundPolicy
		if holdsRate(have, found) != tc.repeat {
			t.Errorf("%+v: repeat = %v", tc, !tc.repeat)
		}
	}
}

// A dearer rate must not borrow the total of its seller's cheaper one.
func TestQuoteTakesNoForeignTotal(t *testing.T) {
	room := cabin{"agoda", "Agoda", 18, 80}.row()
	room.TotalPrice = 240
	for _, tc := range []struct{ night, total, wantNight, wantTotal float64 }{
		{100, 0, 100, 0}, {80, 0, 80, 240}, {0, 300, 0, 300}, {0, 240, 80, 240}, {0, 0, 80, 240},
	} {
		q := fillSellerFields(models.RoomInventoryQuote{NightlyPrice: tc.night, TotalPrice: tc.total}, room)
		if q.NightlyPrice != tc.wantNight || q.TotalPrice != tc.wantTotal {
			t.Errorf("%+v: got %v a night, %v in all", tc, q.NightlyPrice, q.TotalPrice)
		}
	}
}

// Agoda leads the cabin with its flexible 700. Another Agoda rate gets that
// rate's terms and link only when nothing shows it to be a different one.
func TestSecondRateBorrowsNothingFromTheLeader(t *testing.T) {
	flexible, lead := true, cabin{"agoda", "Agoda", 18, 700}.row()
	lead.RateID, lead.RatePlanName, lead.TotalPrice = "flex", "Flexible", 1400
	lead.Refundable, lead.Board, lead.ProviderURL = &flexible, "half_board", "https://agoda.example/flex"
	for about, tc := range map[string]struct {
		rate models.RoomInventoryQuote
		same bool
	}{
		"nothing stated":   {models.RoomInventoryQuote{}, true},
		"same night":       {models.RoomInventoryQuote{NightlyPrice: 700}, true},
		"same name":        {models.RoomInventoryQuote{ProviderRateName: "flexible"}, true},
		"other night":      {models.RoomInventoryQuote{NightlyPrice: 900}, false},
		"other total":      {models.RoomInventoryQuote{NightlyPrice: 700, TotalPrice: 1500}, false},
		"other currency":   {models.RoomInventoryQuote{NightlyPrice: 700, Currency: "NOK"}, false},
		"other rate ID":    {models.RoomInventoryQuote{NightlyPrice: 700, RateID: "saver"}, false},
		"other rate name":  {models.RoomInventoryQuote{NightlyPrice: 700, ProviderRateName: "Saver"}, false},
		"nameless, dearer": {models.RoomInventoryQuote{TotalPrice: 1800}, false},
	} {
		tc.rate.Provider = "Agoda"
		got := completeRoomInventoryQuote(tc.rate, lead, models.AccommodationNeed{}, time.Now())
		if (got.Refundable != nil) != tc.same || (got.Board != "") != tc.same || (got.ProviderURL != "") != tc.same {
			t.Errorf("%s: refundable %v, board %q, link %q; borrowed should be %v", about, got.Refundable, got.Board, got.ProviderURL, tc.same)
		}
	}

	// The offer shows its 650 rate, which has no link: the leader's is not its.
	lead.InventoryOptions = []models.RoomInventoryQuote{{Provider: "Agoda", RateID: "saver", NightlyPrice: 650, Currency: "SEK"}}
	offer := accommodationOffersFromRooms(models.HotelResult{HotelID: "Pinewood"}, []hotels.RoomType{lead}, models.AccommodationNeed{}, time.Now())[0]
	if offer.NightlyPrice != 650 || offer.ProviderURL != "" || offer.Refundable != nil {
		t.Errorf("offer = %v with link %q and refundable %v, want 650 with neither", offer.NightlyPrice, offer.ProviderURL, offer.Refundable)
	}
}

func TestNamelessRowsKeepTheirSource(t *testing.T) {
	a, b := cabin{"agoda", "Nordtrip", 0, 700}.row(), cabin{"serpapi", "Nordtrip", 0, 650}.row()
	a.Name, b.Name = "", ""
	if roomGroupKey(a) == roomGroupKey(b) {
		t.Errorf("both sources share the key %q", roomGroupKey(a))
	}
}

// The detail room already holds Nordtrip's rate under Agoda's headline. Only
// that rate is a repeat: another price or another size is something new.
func TestSearchRowsRepeatingAFoldedRate(t *testing.T) {
	joined := cabin{"agoda", "Agoda", 18, 700}.row()
	joined.InventoryOptions = []models.RoomInventoryQuote{
		{Provider: "Agoda", ProviderRoomName: "Birch Cabin", NightlyPrice: 700, Currency: "SEK"},
		{Provider: "Nordtrip", ProviderRoomName: "Cabin Birch", NightlyPrice: 650, Currency: "SEK"},
	}
	for _, tc := range []struct {
		m2, night float64
		rows      int
	}{{18, 650, 1}, {0, 650, 1}, {18, 610, 2}, {41, 650, 2}} {
		found := cabin{"serpapi", "Nordtrip", tc.m2, tc.night}.row()
		found.Name = "Cabin Birch"
		if got := mergeDetailAndSearchInventoryRooms([]hotels.RoomType{joined}, []hotels.RoomType{found}); len(got) != tc.rows {
			t.Errorf("%v m2 for %v: %d rows, want %d", tc.m2, tc.night, len(got), tc.rows)
		}
	}
}

// Size is all that tells these two apart, and the search row repeats one.
func TestSearchRowsNeverPushOutADetailRow(t *testing.T) {
	small, large := cabin{"agoda", "Agoda", 18, 700}.row(), cabin{"serpapi", "Agoda", 41, 700}.row()
	kept := mergeDetailAndSearchInventoryRooms([]hotels.RoomType{small, large}, []hotels.RoomType{small})
	if len(kept) != 2 || kept[0].SizeM2 != 18 || kept[1].SizeM2 != 41 {
		t.Errorf("kept %+v, want the 18 and the 41 m2 cabin once each", kept)
	}
}
