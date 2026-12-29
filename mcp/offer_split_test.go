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
	} {
		t.Run(tc.about, func(t *testing.T) {
			var rows []hotels.RoomType
			for _, c := range tc.cabins {
				rows = append(rows, c.row())
			}
			got := map[string]int{}
			for _, o := range accommodationOffersFromRooms(models.HotelResult{HotelID: "Pinewood"}, rows, models.AccommodationNeed{Adults: 1}, time.Now()) {
				got[o.OfferID] += len(o.InventoryOptions)
			}
			if !maps.Equal(got, tc.offers) {
				t.Errorf("prices per offer = %v, want %v", got, tc.offers)
			}
		})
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
