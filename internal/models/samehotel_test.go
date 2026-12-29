package models

import (
	"fmt"
	"testing"
)

type seller struct {
	name, address string
	lat, lon      float64
}

// joined returns how many hotels are left after joining the offers in the
// given order, and checks that no seller's price got lost.
func joined(t *testing.T, offers ...seller) int {
	t.Helper()
	batches := make([][]HotelResult, len(offers))
	for i, o := range offers {
		price := float64(100 + i)
		batches[i] = []HotelResult{{
			Name: o.name, Address: o.address, Lat: o.lat, Lon: o.lon, Price: price, Currency: "EUR",
			Sources: []PriceSource{{Provider: fmt.Sprint("seller", i), Price: price, Currency: "EUR"}},
		}}
	}
	result := MergeHotelResults(batches...)
	prices := 0
	for _, h := range result {
		prices += len(h.Sources)
	}
	if prices != len(offers) {
		t.Errorf("%d of %d prices left for %v", prices, len(offers), offers)
	}
	return len(result)
}

func TestSameHotelSpelledDifferently(t *testing.T) {
	const lat, lon = 60.1700, 24.9400
	for _, tc := range []struct {
		what string
		a, b seller
		same bool
	}{
		{"short street form", seller{name: "Harbour Lights Hotel", address: "10 Quay Street, Oldport"}, seller{name: "Harbour Lights Hotel", address: "10 Quay St."}, true},
		{"street with direction", seller{name: "Harbour Lights", address: "7 W 3rd St"}, seller{name: "Harbour Lights", address: "7 West Third Street, Oldport 12345"}, true},
		{"German street", seller{name: "Gasthof Lindenbaum", address: "Hauptstr. 5"}, seller{name: "Gasthof Lindenbaum", address: "Hauptstraße 5, 1234 Altdorf"}, true},
		{"house letter", seller{name: "Gasthof Lindenbaum", address: "Ringweg 8 B"}, seller{name: "Gasthof Lindenbaum", address: "Ringweg 8b"}, true},
		{"no house number, town in name", seller{name: "Seaview Oldport", address: "Quay Street, Oldport"}, seller{name: "Seaview Oldport", address: "10 Quay Street, Oldport"}, true},
		{"no house number, chain name only", seller{name: "Seaview Inn", address: "Quay Street, Oldport"}, seller{name: "Seaview Inn", address: "10 Quay Street, Oldport"}, false},
		{"no house number, chain name, near", seller{"Seaview Inn", "Quay Street", lat, lon}, seller{"Seaview Inn", "10 Quay Street", lat + 0.0008, lon}, true},
		{"same address, far apart", seller{"Seaview Inn", "10 Quay St", lat, lon}, seller{"Seaview Inn", "10 Quay Street", lat + 0.02, lon}, false},
		{"escaped and sign", seller{name: "Grand Hotel & Spa Oldport"}, seller{name: "Grand Hotel &amp; Spa Oldport"}, true},
		{"and sign without spaces", seller{name: "Grand Hotel&Spa Oldport"}, seller{name: "Grand Hotel and Spa Oldport"}, true},
		{"accents", seller{name: "Strandhotell Åby Värdshus"}, seller{name: "Strandhotell Aby Vardshus"}, true},
		{"owner in the middle", seller{name: "Embassy Suites by Hilton Oldport", address: "1 Dock Rd"}, seller{name: "Embassy Suites Oldport", address: "1 Dock Road"}, true},
		{"owner after a comma", seller{name: "Kimpton Oldport, an IHG Hotel", address: "1 Dock Rd"}, seller{name: "Kimpton Oldport", address: "1 Dock Road"}, true},
		{"the word hotel", seller{name: "Hotel The Orchard", address: "1 Dock Rd"}, seller{name: "The Orchard", address: "1 Dock Road"}, true},

		{"town and country in the street line", seller{name: "Seaview Oldport", address: "10 Quay St Oldport United States 12345, Oldport"}, seller{name: "Seaview Oldport", address: "10 Quay Street, 12345, Oldport"}, true},

		{"other town in the street line", seller{name: "Seaview Grand Hotel", address: "10 Quay St Newport"}, seller{name: "Seaview Grand Hotel", address: "10 Quay Street, Oldport"}, false},
		{"number in its own part", seller{name: "Seaview Oldport", address: "10, Quay Street, Oldport"}, seller{name: "Seaview Oldport", address: "10 Quay St"}, true},
		{"postcode first", seller{name: "Seaview Oldport", address: "12345, 10 Quay Street"}, seller{name: "Seaview Oldport", address: "10 Quay St"}, true},
		{"saint", seller{name: "Seaview Oldport", address: "10 Saint John Road"}, seller{name: "Seaview Oldport", address: "10 St John Rd"}, true},
		{"and left out", seller{name: "Grand Rooms Spa", address: "1 Dock Rd"}, seller{name: "Grand Rooms and Spa", address: "1 Dock Road"}, true},
		{"a town that holds a brand's name", seller{"Harbour Rooms Southampton", "", lat, lon}, seller{"Harbour Rooms", "", lat, lon}, true},

		{"saint is not street", seller{name: "Seaview Oldport", address: "10 St John Road"}, seller{name: "Seaview Oldport", address: "10 John Rd"}, false},
		{"other house letter", seller{name: "Seaview Oldport", address: "8A Quay Street"}, seller{name: "Seaview Oldport", address: "8B Quay St"}, false},
		{"same postcode first, other street", seller{name: "Seaview Oldport", address: "12345, 10 Quay Street"}, seller{name: "Seaview Oldport", address: "12345, 10 Dock Road"}, false},
		{"units the wrong way round", seller{name: "Seaview Oldport", address: "10 Lake Road Unit 12"}, seller{name: "Seaview Oldport", address: "12 Lake Rd Unit 10"}, false},
		{"towers with one pin", seller{"Central Plaza Hotel East", "", lat, lon}, seller{"Central Plaza Hotel West", "", lat, lon}, false},
		{"JW is another hotel", seller{"Marriott Oldport", "", lat, lon}, seller{"JW Marriott Oldport", "", lat, lon}, false},
		{"no house number, pins 400 m apart", seller{"Seaview Oldport", "Quay Street", lat, lon}, seller{"Seaview Oldport", "10 Quay Street", lat + 0.0036, lon}, false},
		{"other number after a slash", seller{name: "Seaview Oldport", address: "123/4 Main Road"}, seller{name: "Seaview Oldport", address: "123/5 Main Rd"}, false},
		{"long house numbers in their own part", seller{name: "Seaview Oldport", address: "1000, Quay Street, Oldport"}, seller{name: "Seaview Oldport", address: "1002, Quay St, Oldport"}, false},
		{"postcode on the street line", seller{name: "Seaview Oldport", address: "10 Main Street 10001"}, seller{name: "Seaview Oldport", address: "10 Main St 20001"}, false},
		{"north west and south west", seller{name: "Seaview Oldport", address: "10 North West Main Street"}, seller{name: "Seaview Oldport", address: "10 South West Main St"}, false},
		{"other house number", seller{name: "Seaview Oldport", address: "10 Quay Street"}, seller{name: "Seaview Oldport", address: "12 Quay Street"}, false},
		{"unit is not the house number", seller{name: "Seaview Oldport", address: "10 Lake Road Unit 20"}, seller{name: "Seaview Oldport", address: "20 Lake Rd"}, false},
		{"other direction", seller{name: "Seaview Oldport", address: "10 North Main Street"}, seller{name: "Seaview Oldport", address: "10 S Main St"}, false},
		{"other street type", seller{name: "Seaview Oldport", address: "10 Main Street"}, seller{name: "Seaview Oldport", address: "10 Main Avenue"}, false},
		{"other street, one word more", seller{name: "Seaview Oldport", address: "1 Main Street"}, seller{name: "Seaview Oldport", address: "1 Old Main Street"}, false},
		{"other postcode", seller{name: "Seaview Oldport", address: "1 Main Street, 10115 Oldport"}, seller{name: "Seaview Oldport", address: "1 Main St, 20095 Newport"}, false},
		{"two brands in one building", seller{"Courtyard by Marriott Oldport Harbour", "1 Dock Road", lat, lon}, seller{"Residence Inn by Marriott Oldport Harbour", "1 Dock Road", lat, lon}, false},
		{"express is another hotel", seller{"Holiday Inn Oldport", "1 Dock Road", lat, lon}, seller{"Holiday Inn Express Oldport", "1 Dock Road", lat, lon}, false},
		{"sister with one word more", seller{name: "Marriott Hotel Oldport", address: "1 Dock Road"}, seller{name: "JW Marriott Hotel Oldport", address: "1 Dock Rd"}, false},
		{"east and west tower", seller{name: "Central Plaza Hotel East", address: "1 Dock Road"}, seller{name: "Central Plaza Hotel West", address: "1 Dock Rd"}, false},
	} {
		want := 2
		if tc.same {
			want = 1
		}
		if got := joined(t, tc.a, tc.b); got != want {
			t.Errorf("%s: %d hotels, want %d", tc.what, got, want)
		}
		if got := joined(t, tc.b, tc.a); got != want {
			t.Errorf("%s, other way round: %d hotels, want %d", tc.what, got, want)
		}
	}
}

func TestSameHotelThreeSellers(t *testing.T) {
	ten := seller{name: "Seaview Oldport", address: "10 Main Street, Oldport"}
	tenToo := seller{name: "Seaview Oldport", address: "10 Main St"}
	twelve := seller{name: "Seaview Oldport", address: "12 Main Street, Oldport"}
	noNumber := seller{name: "Seaview Oldport", address: "Main Street, Oldport"}
	for _, tc := range []struct {
		what   string
		offers [3]seller
		want   int
	}{
		{"third seller of a split name keeps its price", [3]seller{ten, twelve, tenToo}, 2},
		{"the same address twice after another", [3]seller{twelve, ten, ten}, 2},
		{"an offer that fits two hotels stays apart", [3]seller{ten, twelve, noNumber}, 3},
		{"near two hotels stays apart", [3]seller{
			{"Seaview Oldport", "10 Main Street", 60, 24}, {"Seaview Oldport", "12 Main Street", 60.0002, 24}, {"Seaview Oldport", "Main Street", 60.0001, 24},
		}, 3},
		{"fits two street directions equally well", [3]seller{
			{name: "Seaview Oldport", address: "10 North Main Street"}, {name: "Seaview Oldport", address: "10 South Main Street"}, {name: "Seaview Oldport", address: "10 Main St"},
		}, 3},
		{"no bridge over two street directions", [3]seller{
			{"Harbour Rooms Oldport", "10 North Main Street", 60, 24}, {"Harbour Rooms", "10 South Main Street", 60, 24}, {"Harbour Rooms Oldport", "", 60, 24},
		}, 3},
		{"two spellings and no number", [3]seller{ten, tenToo, noNumber}, 1},
	} {
		for _, p := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
			if got := joined(t, tc.offers[p[0]], tc.offers[p[1]], tc.offers[p[2]]); got != tc.want {
				t.Errorf("%s, order %v: %d hotels, want %d", tc.what, p, got, tc.want)
			}
		}
	}
}

func TestSimilarNamesDoNotChain(t *testing.T) {
	// Each neighbor is 40 m on; the first and the last are 80 m apart.
	first := seller{"Grand Central Station Hotel", "", 60, 24}
	middle := seller{"Grand Central Station Plaza Hotel", "", 60.00036, 24}
	last := seller{"Central Plaza Hotel", "", 60.00072, 24}
	if got := joined(t, first, middle, last); got != 2 {
		t.Errorf("%d hotels, want 2", got)
	}
}
