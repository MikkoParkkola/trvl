package models

import (
	"strings"
	"testing"
)

func TestAirportCoordsCoverNamedAirports(t *testing.T) {
	for code := range AirportNames {
		if _, ok := LookupAirport(code); !ok {
			t.Errorf("AirportNames has %s but airport_coords.csv has no row for it", code)
		}
	}
	for code := range airportCountries {
		if _, ok := LookupAirport(code); !ok {
			t.Errorf("airportCountries has %s but airport_coords.csv has no row for it", code)
		}
	}
	for code := range airportSearchCities {
		if _, ok := LookupAirport(code); !ok {
			t.Errorf("airportSearchCities has %s but airport_coords.csv has no row for it", code)
		}
	}
}

func TestAirportCoordsEveryRowParses(t *testing.T) {
	rows := strings.Count(strings.TrimSpace(airportCoordsCSV), "\n") // minus the header
	airportsOnce.Do(loadAirports)
	if len(airportsByCode) != rows {
		t.Errorf("parsed %d airports from %d CSV rows", len(airportsByCode), rows)
	}
	for code, a := range airportsByCode {
		if a.Latitude < -90 || a.Latitude > 90 || a.Longitude < -180 || a.Longitude > 180 {
			t.Errorf("%s has out-of-range coordinates %v,%v", code, a.Latitude, a.Longitude)
		}
	}
}

func TestLookupAirport_BER(t *testing.T) {
	a, ok := LookupAirport(" ber ")
	if !ok || a.Code != "BER" || a.City != "Berlin" || a.Country != "DE" {
		t.Fatalf("LookupAirport(ber) = %+v, %v", a, ok)
	}
	lat, lon, ok := AirportCoords("BER")
	if !ok || lat < 52 || lat > 53 || lon < 13 || lon > 14 {
		t.Errorf("AirportCoords(BER) = %v, %v, %v; want Berlin's position", lat, lon, ok)
	}
}

func TestAirportsInCity(t *testing.T) {
	var codes []string
	for _, a := range AirportsInCity("berlin") {
		codes = append(codes, a.Code)
	}
	if strings.Join(codes, ",") != "BER" {
		t.Errorf("AirportsInCity(berlin) = %v, want [BER]", codes)
	}
	london := AirportsInCity("London")
	if len(london) < 4 {
		t.Errorf("AirportsInCity(London) = %d airports, want at least 4", len(london))
	}
	for _, a := range london {
		if a.Latitude == 0 && a.Longitude == 0 {
			t.Errorf("%s has no coordinates", a.Code)
		}
	}
	if got := AirportsInCity("Atlantis"); len(got) != 0 {
		t.Errorf("AirportsInCity(Atlantis) = %v, want none", got)
	}
}

// TestClosedAirportsGone pins that closed airports are not kept: Berlin Tegel
// (TXL) and Siem Reap's old airport (REP) are no longer named.
func TestClosedAirportsGone(t *testing.T) {
	for _, code := range []string{"TXL", "REP"} {
		if _, ok := LookupAirport(code); ok {
			t.Errorf("%s is closed but still has coordinates", code)
		}
		if _, ok := AirportNames[code]; ok {
			t.Errorf("%s is closed but still in AirportNames", code)
		}
	}
	if _, ok := LookupAirport("SAI"); !ok {
		t.Error("SAI (Siem Reap-Angkor) has no coordinates")
	}
}
