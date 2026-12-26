package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11544 PR 1: a round-trip dates table tells a native round-trip fare
// from two separate tickets, marks a fare whose return is chosen at booking
// as a starting price, and prints that booking warning once below the table.
// A one-way table has no fare column.
func TestPrintDatesTableNamesTheFareKind(t *testing.T) {
	const warning = "test warning: starting total, return picked when booking"
	result := &models.DateSearchResult{
		Success: true, Count: 5, DateRange: "2027-03-01 to 2027-03-04", TripType: "round_trip",
		Dates: []models.DatePriceResult{
			{Date: "2027-03-01", ReturnDate: "2027-03-06", Price: 120, Currency: "EUR", FareType: models.FareRoundTrip},
			{Date: "2027-03-02", ReturnDate: "2027-03-07", Price: 100, Currency: "EUR", FareType: models.FareSplitTickets},
			{Date: "2027-03-03", ReturnDate: "2027-03-08", Price: 90, Currency: "EUR", FareType: models.FareRoundTrip, Warning: warning},
			{Date: "2027-03-04", ReturnDate: "2027-03-09", Price: 95, Currency: "EUR", FareType: models.FareRoundTrip, Warning: warning},
			{Date: "2027-03-05", ReturnDate: "2027-03-10", Price: 99, Currency: "EUR", Approximate: true},
		},
	}
	out := captureStdout(t, func() {
		if err := printDatesTable(context.Background(), "", result); err != nil {
			t.Fatalf("printDatesTable: %v", err)
		}
	})
	for _, want := range []string{"Fare", "round trip, from", "separate tickets", "approximate", warning} {
		if !strings.Contains(out, want) {
			t.Fatalf("table lacks %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, warning); n != 1 {
		t.Fatalf("booking warning printed %d times, want once:\n%s", n, out)
	}
	if n := strings.Count(out, "round trip  ") + strings.Count(out, "round trip\n"); n == 0 {
		t.Fatalf("no plain round-trip row:\n%s", out)
	}

	oneWay := &models.DateSearchResult{
		Success: true, Count: 1, DateRange: "2027-03-01 to 2027-03-01", TripType: "one_way",
		Dates: []models.DatePriceResult{{Date: "2027-03-01", Price: 60, Currency: "EUR"}},
	}
	out = captureStdout(t, func() {
		if err := printDatesTable(context.Background(), "", oneWay); err != nil {
			t.Fatalf("printDatesTable: %v", err)
		}
	})
	if strings.Contains(out, "Fare") {
		t.Fatalf("one-way table has a fare column:\n%s", out)
	}
}

func TestPrintDateProgress(t *testing.T) {
	var out strings.Builder
	printDateProgress(&out, 4, 1, 2)
	printDateProgress(&out, 4, 2, 2)
	printDateProgress(&out, 0, 1, 1)
	want := "\rChecking single days: 1 of 2, stays of 4 nights\rChecking single days: 2 of 2, stays of 4 nights\n\rChecking single days: 1 of 1\n"
	if out.String() != want {
		t.Errorf("got %q, want %q", out.String(), want)
	}
}
