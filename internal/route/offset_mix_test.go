package route

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Times from providers that give an offset and providers that give station
// wall clock must give the same answer (#816). ÖBB 12:49 arrival at Wien Hbf,
// DB 13:20+01:00 departure from Wien Hbf: a 31-minute change.
func TestConnectionFeasibleAcrossOffsetStyles(t *testing.T) {
	if !IsConnectionFeasible("2026-11-17T12:49:00", "2026-11-17T13:20:00+01:00", "train", "train") {
		t.Error("31-minute train change refused when only one side carries an offset")
	}
	if !IsConnectionFeasible("2026-11-17T12:49:00+01:00", "2026-11-17T13:20:00", "train", "train") {
		t.Error("31-minute train change refused when only the arrival carries an offset")
	}
	if IsConnectionFeasible("2026-11-17T12:49:00+01:00", "2026-11-17T13:10:00", "train", "train") {
		t.Error("21-minute train change accepted, want refused (minimum 30)")
	}
}

// A bare HH:MM constraint is the traveller's local clock, whichever form the
// provider's time takes.
func TestConstraintsUseLocalClock(t *testing.T) {
	its := []models.RouteItinerary{
		{DepartTime: "2026-11-17T08:37:00+01:00", ArriveTime: "2026-11-17T12:49:00+01:00"},
		{DepartTime: "2026-11-17T08:37:00", ArriveTime: "2026-11-17T12:49:00"},
	}
	kept := filterItinerariesByConstraints(append([]models.RouteItinerary(nil), its...), "2026-11-17", Options{DepartAfter: "08:30", ArriveBy: "12:50"})
	if len(kept) != 2 {
		t.Fatalf("kept %d, want both forms of the 08:37 train", len(kept))
	}
	kept = filterItinerariesByConstraints(append([]models.RouteItinerary(nil), its...), "2026-11-17", Options{DepartAfter: "08:40"})
	if len(kept) != 0 {
		t.Fatalf("kept %d, want none departing after 08:40", len(kept))
	}
}

// Total trip time across a zone-less leg and an offset leg is the two ride
// times plus the change at the shared station.
func TestTotalDurationAcrossOffsetStyles(t *testing.T) {
	l1 := models.RouteLeg{Departure: "2026-11-17T08:37:00", Arrival: "2026-11-17T12:49:00", Mode: "train", Duration: 252}
	l2 := models.RouteLeg{Departure: "2026-11-17T13:20:00+01:00", Arrival: "2026-11-17T15:00:00+01:00", Mode: "train", Duration: 100}
	if got := computeTotalDuration(l1, l2); got != 252+31+100 {
		t.Errorf("computeTotalDuration = %d, want %d", got, 252+31+100)
	}
}
