package hacks

import "testing"

func TestAirportRegion_FrenchPolynesiaIsOceania(t *testing.T) {
	if got := airportRegion("PPT"); got != "oceania" {
		t.Errorf("airportRegion(PPT) = %q, want oceania", got)
	}
	if got := airportRegion("TUN"); got != "africa" {
		t.Errorf("airportRegion(TUN) = %q, want africa", got)
	}
	for code, want := range map[string]string{"SYD": "oceania", "JFK": "americas", "HEL": "europe", "HER": "europe", "RHO": "europe", "JMK": "europe", "JTR": "europe", "LPA": "europe", "TFS": "europe", "IST": "middle_east", "AYT": "middle_east"} {
		if got := airportRegion(code); got != want {
			t.Errorf("airportRegion(%s) = %q, want %s", code, got, want)
		}
	}
}
