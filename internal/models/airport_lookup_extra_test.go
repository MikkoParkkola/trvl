package models

import (
	"strings"
	"testing"
)

func TestAirportsInCity_AccentsAndCountry(t *testing.T) {
	codes := func(q string) string {
		var c []string
		for _, a := range AirportsInCity(q) {
			c = append(c, a.Code)
		}
		return strings.Join(c, ",")
	}
	if got := codes("Malaga"); got != "AGP" {
		t.Errorf("AirportsInCity(Malaga) = %q, want AGP (accent-insensitive)", got)
	}
	if got := codes("MÁLAGA"); got != "AGP" {
		t.Errorf("AirportsInCity(MÁLAGA) = %q, want AGP", got)
	}
	if got := codes("London, GB"); got != "LCY,LGW,LHR,LTN,SEN,STN" {
		t.Errorf("AirportsInCity(London, GB) = %q, want the six London airports", got)
	}
	if got := codes("London, US"); got != "" {
		t.Errorf("AirportsInCity(London, US) = %q, want none", got)
	}
}

func TestParseAirports(t *testing.T) {
	// Columns are found by header name, whatever their order.
	got, err := parseAirports("longitude_deg,latitude_deg,iso_country,municipality,name,type,iata_code\n13.5,52.3,DE,Berlin,Berlin Brandenburg,large_airport,BER\n")
	if err != nil || got["BER"].Latitude != 52.3 || got["BER"].Longitude != 13.5 || got["BER"].Country != "DE" {
		t.Errorf("reordered columns: %+v, %v", got["BER"], err)
	}
	for name, text := range map[string]string{
		"missing column": "iata_code,name\nBER,Berlin\n",
		"bad latitude":   "iata_code,name,municipality,iso_country,latitude_deg,longitude_deg,type\nBER,B,Berlin,DE,north,13.5,large_airport\n",
		"bad code":       "iata_code,name,municipality,iso_country,latitude_deg,longitude_deg,type\nBERLIN,B,Berlin,DE,52.3,13.5,large_airport\n",
		"ragged row":     "iata_code,name,municipality,iso_country,latitude_deg,longitude_deg,type\nBER,B,Berlin\n",
		"empty":          "",
	} {
		if _, err := parseAirports(text); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
