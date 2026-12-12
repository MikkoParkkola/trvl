package ground

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11195: ÖBB's location table gives each leg stop an external id.
func TestOebbLegStopsCarryExternalId(t *testing.T) {
	from := oebbStation{ExtID: "1", Name: "A Hbf", City: "A"}
	to := oebbStation{ExtID: "2", Name: "B Hbf", City: "B"}
	res := oebbTripRes{
		Common: oebbCommon{
			LocL:  []oebbLoc{{Name: "A Hbf", ExtID: "ext-a"}, {Name: "B Hbf"}},
			ProdL: []oebbProd{{Name: "RJ 9", Cls: 1}},
		},
		OutConL: []oebbCon{{
			Date: "20260715",
			Dep:  oebbConStop{DTimeS: "070000", LocX: 0},
			Arr:  oebbConStop{ATimeS: "100000", LocX: 1},
			Dur:  "030000",
			SecL: []oebbSec{{
				Type: "JNY",
				Dep:  oebbConStop{DTimeS: "070000", LocX: 0},
				Arr:  oebbConStop{ATimeS: "100000", LocX: 1},
				JnyL: &oebbJny{ProdX: 0},
			}},
		}},
	}
	routes := parseOebbConnections(res, from, to, "2026-07-15", "EUR")
	if len(routes) != 1 || len(routes[0].Legs) != 1 {
		t.Fatalf("routes = %+v", routes)
	}
	leg := routes[0].Legs[0]
	if leg.Departure.ID != "ext-a" || leg.Departure.Provider != "oebb" {
		t.Errorf("departure = %+v, want the location's external id", leg.Departure)
	}
	if leg.Arrival.ID != "" || leg.Arrival.Provider != "" {
		t.Errorf("arrival = %+v, want no id and no provider: the table gave none", leg.Arrival)
	}
}

// MIK-11195: Deutsche Bahn names an EVA number for each place of a leg.
func TestDBStopsCarryEvaNumber(t *testing.T) {
	from := DBStation{EVA: "1", Name: "A", City: "A"}
	to := DBStation{EVA: "2", Name: "B", City: "B"}
	routes := parseDBVerbindungen([]dbVerbindung{{
		VerbindungsAbschnitte: []dbAbschnitt{{
			AbfahrtsZeitpunkt: "2026-07-15T08:00:00+02:00",
			AnkunftsZeitpunkt: "2026-07-15T11:00:00+02:00",
			Typ:               "PUBLICTRANSPORT",
			Verkehrsmittel:    &dbVerkehrsmittel{Name: "ICE 5"},
			Halte: []dbHalt{
				{Ort: &dbOrt{Name: "A Hbf", EvaNr: "eva-a"}},
				{Ort: &dbOrt{Name: "B Hbf"}},
			},
		}},
		AngebotsPreis: &dbPreis{Betrag: 20, Waehrung: "EUR"},
	}}, from, to, "EUR")
	if len(routes) != 1 || len(routes[0].Legs) != 1 {
		t.Fatalf("routes = %+v", routes)
	}
	r, leg := routes[0], routes[0].Legs[0]
	for name, s := range map[string]models.GroundStop{"route": r.Departure, "leg": leg.Departure} {
		if s.ID != "eva-a" || s.Provider != "db" {
			t.Errorf("%s departure = %+v, want the EVA number from db", name, s)
		}
	}
	for name, s := range map[string]models.GroundStop{"route": r.Arrival, "leg": leg.Arrival} {
		if s.ID != "" || s.Provider != "" {
			t.Errorf("%s arrival = %+v, want no id: the place had no EVA number", name, s)
		}
	}
}

// MIK-11195: NS names a UIC code per stop of a leg.
func TestNSStopsCarryUicCode(t *testing.T) {
	from := nsStation{UIC: "1", Name: "A", City: "A", Country: "NL"}
	to := nsStation{UIC: "2", Name: "B", City: "B", Country: "NL"}
	routes := parseNSTrips([]nsTrip{{
		Legs: []nsTripLeg{{
			Origin:                   nsStop{Name: "A Centraal", UICCode: "uic-a"},
			Destination:              nsStop{Name: "B Centraal"},
			TrainCategory:            "Sprinter",
			PlannedDepartureDateTime: "2026-06-18T08:00:00+0200",
			PlannedArrivalDateTime:   "2026-06-18T09:00:00+0200",
		}},
		OptimalPrice: &nsPrice{TotalPriceInCents: 900},
	}}, from, to, "EUR")
	if len(routes) != 1 || len(routes[0].Legs) != 1 {
		t.Fatalf("routes = %+v", routes)
	}
	r, leg := routes[0], routes[0].Legs[0]
	if r.Departure.ID != "uic-a" || r.Departure.Provider != "ns" || leg.Departure.ID != "uic-a" {
		t.Errorf("departures = %+v / %+v", r.Departure, leg.Departure)
	}
	if r.Arrival.ID != "" || r.Arrival.Provider != "" || leg.Arrival.Provider != "" {
		t.Errorf("arrivals = %+v / %+v, want no identity", r.Arrival, leg.Arrival)
	}
}

// MIK-11195: Italo's answer names a station code on every segment.
func TestItaloStopsCarryStationCode(t *testing.T) {
	seg := italoSegment{
		DepartureStation: "NAP", ArrivalStation: "",
		Std: "2026-06-18T08:00:00", Sta: "2026-06-18T11:00:00",
		Fares: []italoFare{{PaxFares: []italoPaxFare{{PaxType: "ADT", FullPaxFarePrice: 40}}}},
	}
	st := &italoStatusResponse{Trips: []italoTrip{{TravelSolutions: []italoTravelSolution{{
		Journeys: []italoJourney{{ServiceProvider: "ITALO", Segments: []italoSegment{seg}}},
	}}}}}
	routes := parseItaloSolutions(st, "Naples", "Rome", "https://example.test/x")
	if len(routes) != 1 {
		t.Fatalf("routes = %d", len(routes))
	}
	if d := routes[0].Departure; d.ID != "NAP" || d.Provider != "italo" {
		t.Errorf("departure = %+v", d)
	}
	if a := routes[0].Arrival; a.ID != "" || a.Provider != "" {
		t.Errorf("arrival = %+v, want no identity", a)
	}
}
