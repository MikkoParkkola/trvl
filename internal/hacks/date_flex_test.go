package hacks

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestDetectDateFlex_PicksTheCheapestOtherDay(t *testing.T) {
	in := DetectorInput{Origin: "HEL", Destination: "CDG", Date: "2027-05-07", Currency: "EUR", NaivePrice: 200}
	in.NearbyDays = func(context.Context) []models.FlightResult {
		var rows []models.FlightResult
		for day, price := range map[string]float64{"2027-05-07": 90, "2027-05-08": 150, "2027-05-09": 120} {
			rows = append(rows, fly(price, day+"T10:00", day+"T12:00", "HEL", "CDG")...)
		}
		return append(rows, models.FlightResult{Price: 1, Currency: "EUR"}) // no legs, no day
	}
	got := detectDateFlex(t.Context(), in)
	if len(got) != 1 || got[0].Price != 120 {
		t.Fatalf("got %+v, want 120 on 2027-05-09", got)
	}
	in.NaivePrice = 135
	if got := detectDateFlex(t.Context(), in); got != nil {
		t.Errorf("a saving under %v was offered: %+v", dateFlexMinSaving, got)
	}
}

func TestDetectDateFlex_ReturnTipNamesBothDaysAndItsOffer(t *testing.T) {
	const offer = "https://kiwi.example/offer"
	in := DetectorInput{Origin: "HEL", Destination: "CDG", Date: "2027-05-07", ReturnDate: "2027-05-14", Currency: "EUR", NaivePrice: 200}
	in.NearbyDays = func(context.Context) []models.FlightResult {
		row := fly(120, "2027-05-09T10:00", "2027-05-09T12:00", "HEL", "CDG")
		row[0].BookingURL = offer
		return row
	}
	got := detectDateFlex(t.Context(), in)
	if len(got) != 1 || !strings.Contains(got[0].Steps[0], "2027-05-09, back on 2027-05-16") || got[0].Citations[0] != offer {
		t.Errorf("got %+v", got)
	}
}
