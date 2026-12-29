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

	saveHome(t, "BHX")
	if got, err := cityArg(" Home "); got != "Birmingham" || err != nil {
		t.Errorf("cityArg = %q, %v, want Birmingham", got, err)
	}
	// Alabama has a Birmingham as well, so a map lookup needs the country.
	if got, err := placeArg("home"); got != "Birmingham, GB" || err != nil {
		t.Errorf("placeArg = %q, %v, want the country too", got, err)
	}

	saveHome(t, "LHR")
	if got, err := cityArg("home"); got != "London" || err != nil {
		t.Errorf("cityArg = %q, %v, want London", got, err)
	}

	saveHome(t, "BHX", "Coventry")
	if got, err := placeArg("home"); got != "Coventry" || err != nil {
		t.Errorf("a saved home city gave %q, %v, want Coventry", got, err)
	}
}

// No city command may look up a place that is called Home. With nothing saved
// each one stops before its first request and names the command that saves it.
func TestCityCommandsAskForTheSavedHome(t *testing.T) {
	newTraveller(t)
	defer rootCmd.SetArgs(nil)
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
