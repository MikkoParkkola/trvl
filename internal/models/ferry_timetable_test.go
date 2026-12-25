package models

import "testing"

func TestLiveFerryTimesReplaceTheBuiltInTimetable(t *testing.T) {
	row := func(kind, provider, to, dep string, p PriceProvenance) GroundRoute {
		return GroundRoute{Type: kind, Provider: provider, Price: 20, PriceProvenance: p,
			Departure: GroundStop{City: "Helsinki", Time: dep}, Arrival: GroundStop{City: to}}
	}
	got, dropped := DropSupersededFerryEstimates([]GroundRoute{
		row("ferry", "viking line", "TALLINN", "2027-02-10T10:30:00", PriceUnavailable), // live times, sold out
		row("ferry", "vikingline", "Tallinn", "2027-02-10T09:30:00", PriceEstimated),    // gone: live times known
		row("ferry", "vikingline", "Tallinn", "2027-02-11T09:30:00", PriceEstimated),    // another day
		row("ferry", "vikingline", "Stockholm", "2027-02-10T17:15:00", PriceEstimated),  // another route
		row("ferry", "eckeroline", "Tallinn", "2027-02-10T09:00:00", PriceEstimated),    // another line
		row("bus", "viking line", "Tallinn", "2027-02-10T09:30:00", PriceEstimated),     // no ferry
	})
	if len(dropped) != 1 || !dropped["vikingline"] {
		t.Errorf("providers that lost rows = %v, want vikingline", dropped)
	}
	if len(got) != 5 || got[1].Departure.Time != "2027-02-11T09:30:00" {
		t.Errorf("%d rows, want all but the superseded 09:30: %+v", len(got), got)
	}
}
