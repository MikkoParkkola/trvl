package main

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// newTraveller gives the test an empty profile, on Windows too.
func newTraveller(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(name, dir)
	}
}

func saveHome(t *testing.T, airport string, cities ...string) {
	t.Helper()
	p := preferences.Default()
	p.HomeAirports, p.HomeCities = []string{airport}, cities
	if err := preferences.Save(p); err != nil {
		t.Fatal(err)
	}
}

func TestCityArgKnowsHome(t *testing.T) {
	newTraveller(t)
	if got, err := cityArg("Prague"); got != "Prague" || err != nil {
		t.Errorf("a typed city became %q, %v", got, err)
	}
	for airport, want := range map[string]string{
		"LHR": "London",         // several airports, one city
		"PRG": "Prague",         // the only one
		"BHX": "Birmingham",     // the one searches take
		"BHM": "Birmingham, US", // Alabama's
	} {
		saveHome(t, airport)
		if got, err := cityArg(" Home "); got != want || err != nil {
			t.Errorf("home %s gave %q, %v, want %s", airport, got, err, want)
		}
	}
	// Maine has a Portland, and most searches would take Oregon's.
	saveHome(t, "PWM")
	if got, err := cityArg("home"); err == nil || !strings.Contains(err.Error(), "in full") {
		t.Errorf("home PWM gave %q, %v, want a question for the full name", got, err)
	}

	saveHome(t, "BHM", "Birmingham")
	if got, err := cityArg("home"); got != "Birmingham, US" || err != nil {
		t.Errorf("home BHM with its city saved gave %q, %v", got, err)
	}
	saveHome(t, "PWM", " South Portland ")
	if got, err := cityArg("home"); got != "South Portland" || err != nil {
		t.Errorf("a saved home city gave %q, %v", got, err)
	}
}

func TestCityArgNeedsNoAirportWithASavedCity(t *testing.T) {
	newTraveller(t)
	p := preferences.Default()
	p.HomeAirports, p.HomeCities = nil, []string{"Siena"}
	if err := preferences.Save(p); err != nil {
		t.Fatal(err)
	}
	if got, err := cityArg("home"); got != "Siena" || err != nil {
		t.Errorf("cityArg = %q, %v, want Siena", got, err)
	}
}

// No city command may look up a place that is called Home. With nothing saved
// each one stops before its first request and names the command that saves it.
func TestCityCommandsAskForTheSavedHome(t *testing.T) {
	newTraveller(t)
	keepCommandTree(t)
	for _, line := range []string{
		"weather home",
		"air home",
		"sun home",
		"bikes home",
		"nearby home",
		"restaurants home",
		"hacks-accom home --checkin 2027-05-01 --checkout 2027-05-03",
		"hotels home --checkin 2027-05-01 --checkout 2027-05-03",
		"cars home 2027-05-01 2027-05-03",
		"cars Prague 2027-05-01 2027-05-03 --dropoff-location home",
		"events home --from 2027-05-01 --to 2027-05-03",
		"destination home",
		"guide home",
		"serpapi home --checkin 2027-05-01 --checkout 2027-05-03",
		"route home Prague 2027-05-01",
		"route Prague home 2027-05-01",
		"airport-transfer PRG home 2027-05-01",
		"ground home Prague 2027-05-01",
		"ground Prague home 2027-05-01",
		"multimodal home Prague 2027-05-01",
	} {
		rootCmd.SetArgs(strings.Fields(line))
		if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "trvl prefs set home") {
			t.Errorf("trvl %s: %v, want how to save a home", line, err)
		}
	}
}
