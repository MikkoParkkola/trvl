package models

import (
	"strings"
	"testing"
)

// TestMetroAliasesLeaveProviderCityMapsAlone pins that grouping Newark under
// New York is a lookup-only association: hotel and ground resolution keep
// Newark as its own city.
func TestMetroAliasesLeaveProviderCityMapsAlone(t *testing.T) {
	if got := ResolveHotelCity("EWR"); got != "Newark" {
		t.Errorf("ResolveHotelCity(EWR) = %q, want Newark", got)
	}
	if got := ResolveCityToAirports("Newark"); strings.Join(got, ",") != "EWR" {
		t.Errorf("ResolveCityToAirports(Newark) = %v, want [EWR]", got)
	}
	var codes []string
	for _, a := range AirportsInCity("New York") {
		codes = append(codes, a.Code)
	}
	if strings.Join(codes, ",") != "EWR,JFK,LGA" {
		t.Errorf("AirportsInCity(New York) = %v, want EWR, JFK, LGA", codes)
	}
}

func TestResolveCityToAirports_FoldsAccentsOnBothSides(t *testing.T) {
	want := ResolveCityToAirports("San Jose Costa Rica")
	if len(want) == 0 {
		t.Fatal("San Jose Costa Rica should resolve")
	}
	if got := ResolveCityToAirports("San José Costa Rica"); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("accented query = %v, want %v", got, want)
	}
}
