package mcp

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/hotels"
)

// MIK-11348: a room's plausibility is judged on its nightly figure. A long
// stay's total can pass the nightly ceiling without being a data error.
func TestDropImplausibleRoomsJudgesTheNightlyFigure(t *testing.T) {
	rooms := []hotels.RoomType{
		{Name: "Suite 30 nights", Price: 3500, NightlyPrice: 3500, TotalPrice: 105000, Currency: "EUR"},
		{Name: "Total only", TotalPrice: 105000, Currency: "EUR"},
		{Name: "Absurd nightly", NightlyPrice: 17033665, TotalPrice: 17033665, Currency: "EUR"},
		{Name: "Absurd total only", TotalPrice: 17033665 * 30, Currency: "EUR"},
		{Name: "Negative", NightlyPrice: -5, Currency: "EUR"},
		{Name: "Yen", NightlyPrice: 2000000, Currency: "JPY"},
	}
	var got []string
	for _, r := range dropImplausibleRooms(rooms, 30) {
		got = append(got, r.Name)
	}
	want := "Suite 30 nights,Total only,Yen"
	if joined := joinNames(got); joined != want {
		t.Fatalf("kept = %s, want %s", joined, want)
	}
}

// With no known stay length a total cannot be turned into a nightly figure, so
// only the negative check applies to it.
func TestDropImplausibleRoomsUnknownNightsSkipsTotalCeiling(t *testing.T) {
	rooms := []hotels.RoomType{
		{Name: "Total only", TotalPrice: 105000, Currency: "EUR"},
		{Name: "Absurd nightly", NightlyPrice: 17033665, Currency: "EUR"},
		{Name: "Negative total", TotalPrice: -1, Currency: "EUR"},
	}
	var got []string
	for _, r := range dropImplausibleRooms(rooms, 0) {
		got = append(got, r.Name)
	}
	if joined := joinNames(got); joined != "Total only" {
		t.Fatalf("kept = %s, want Total only", joined)
	}
}

func joinNames(in []string) string {
	out := ""
	for i, n := range in {
		if i > 0 {
			out += ","
		}
		out += n
	}
	return out
}
