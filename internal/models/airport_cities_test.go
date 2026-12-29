package models

import (
	_ "embed"
	"slices"
	"strings"
	"testing"
	"time"
)

// handMadeCities is what every city of the hand-made tables gave before the
// airport list grew to all airports with scheduled flights.
//
//go:embed testdata/hand_made_cities.golden
var handMadeCities string

func TestResolveCityToAirports_HandMadeCitiesUnchanged(t *testing.T) {
	lines := strings.Fields(strings.ReplaceAll(handMadeCities, " ", "_"))
	if len(lines) != 190 {
		t.Fatalf("golden file has %d cities, want 190", len(lines))
	}
	for _, line := range lines {
		city, want, _ := strings.Cut(line, "=")
		city = strings.ReplaceAll(city, "_", " ")
		if got := strings.Join(ResolveCityToAirports(city), ","); got != want {
			t.Errorf("ResolveCityToAirports(%q) = %s, want %s", city, got, want)
		}
	}
}

func TestResolveCityToAirports_EveryScheduledCity(t *testing.T) {
	for city, want := range map[string]string{
		"Sacramento": "SMF", "Pittsburgh": "PIT", "Cleveland": "CLE", "Rovaniemi": "RVN",
		"Turku": "TKU", "Cluj": "CLJ", "Bari": "BRI", "Bilbao": "BIO", "Bordeaux": "BOD",
		"Leeds": "LBA", "Fukuoka": "FUK", "Pune": "PNQ", "Cusco": "CUZ", "Durban": "DUR",
		"Adelaide": "ADL", "Hobart": "HBA", "Bremen": "BRE", "Graz": "GRZ", "Bergen": "BGO",
		"Tromso": "TOS", "Tromsø": "TOS", "Lodz": "LCJ", "Gothenburg": "GOT",
		"Newcastle": "NCL", "Medellin": "MDE", "Perth": "PER", "Calgary": "YYC",
		"Pau": "PUF", "Hue": "HUI", "Turin": "TRN", "Tampere": "TMP", "Genoa": "GOA", "Raleigh": "RDU",
		"Cologne": "CGN", "Basel": "BSL", "Madeira": "FNC", "Santorini": "JTR", "Goa": "GOI,GOX",
		// The biggest airport decides which place a shared name means.
		"Columbus": "CMH,LCK",
	} {
		if got := strings.Join(ResolveCityToAirports(city), ","); got != want {
			t.Errorf("ResolveCityToAirports(%q) = %q, want %q", city, got, want)
		}
	}
}

func TestResolveCityToAirports_SharedNameIsRefused(t *testing.T) {
	for city, codes := range map[string][]string{
		"Springfield": {"SGF", "SPI"},
		"San Jose":    {"SJC", "SJO"},
		"Wilmington":  {"ILG", "ILM"},
	} {
		if got := ResolveCityToAirports(city); got != nil {
			t.Errorf("ResolveCityToAirports(%q) = %v, want none: the name fits several places", city, got)
		}
		msg := UnresolvedPlace(city).Error()
		for _, code := range codes {
			if !strings.Contains(msg, code+" (") {
				t.Errorf("UnresolvedPlace(%q) does not offer %s: %s", city, code, msg)
			}
		}
	}
	if msg := UnresolvedPlace("Sacremento").Error(); !strings.Contains(msg, "sacramento") {
		t.Errorf("a misspelt city gets no suggestion: %s", msg)
	}
}

func TestAirportsInCity_ListsEveryPlace(t *testing.T) {
	var got []string
	for _, a := range AirportsInCity("San Jose") {
		got = append(got, a.Code)
	}
	for _, code := range []string{"SJC", "SJO"} {
		if !slices.Contains(got, code) {
			t.Errorf("AirportsInCity(San Jose) = %v, lacks %s", got, code)
		}
	}
}

func TestAirportNames_OutsideTheHandMadeTable(t *testing.T) {
	for name, got := range map[string]string{
		"LookupAirportName":   LookupAirportName("SMF"),
		"ResolveAirportCity":  ResolveAirportCity("smf"),
		"ResolveLocationName": ResolveLocationName("SMF"),
		"ResolveHotelCity":    ResolveHotelCity("SMF"),
	} {
		if got != "Sacramento" {
			t.Errorf("%s(SMF) = %q, want Sacramento", name, got)
		}
	}
	if got := LookupAirportName("ZZZ"); got != "ZZZ" {
		t.Errorf("LookupAirportName(ZZZ) = %q, want the code", got)
	}
}

func TestNearestAirport(t *testing.T) {
	for name, tc := range map[string]struct {
		lat, lon float64
		want     string
	}{
		"south Tenerife":            {28.10, -16.68, "TFS"},
		"a large one over a field":  {37.37, -122.04, "SJC"},
		"Rovaniemi":                 {66.50, 25.72, "RVN"},
		"mid-Atlantic":              {35, -40, ""},
		"not the large one far off": {57.76, 14.07, "JKG"},
		"only a small one":          {-17.74, 139.55, "BUC"},
	} {
		a, ok := NearestAirport(tc.lat, tc.lon)
		if a.Code != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: NearestAirport = %q, %v; want %q", name, a.Code, ok, tc.want)
		}
	}
}

// TestAirportListLoadsFast guards the first lookup of a run, which every
// command pays. The limit is wide for a loaded CI machine.
func TestAirportListLoadsFast(t *testing.T) {
	start := time.Now()
	m, err := parseAirports(airportCoordsCSV)
	if err != nil {
		t.Fatal(err)
	}
	indexAirportCities(m)
	took := time.Since(start)
	t.Logf("%d airports in %v", len(m), took)
	if took > time.Second {
		t.Errorf("loading the airport list took %v", took)
	}
}

func TestIsAirportToken(t *testing.T) {
	for token, want := range map[string]bool{
		"HEL": true, "hel": true, "sea": true, "lea": true, // codes; "sea" is also part of an airport's name in Rome
		"HUE": true, "Hue": false, "pau": false, // capitals are a code, else the city
		"Helsinki": false,
	} {
		if got := IsAirportToken(token); got != want {
			t.Errorf("IsAirportToken(%q) = %v, want %v", token, got, want)
		}
	}
}

func TestResolveCityToAirports_SmallAirports(t *testing.T) {
	for city, want := range map[string]string{
		"Dalian":    "DLC", // not the small CNI on an island nearby
		"Burketown": "BUC", // small, and the list names no town for it
		"Florence":  "FLR", // not the smaller one in South Carolina
	} {
		if got := strings.Join(ResolveCityToAirports(city), ","); got != want {
			t.Errorf("ResolveCityToAirports(%q) = %q, want %q", city, got, want)
		}
	}
}

func TestAirportWithoutATownInTheList(t *testing.T) {
	if got := LookupAirportName("BUC"); got != "Burketown" {
		t.Errorf("LookupAirportName(BUC) = %q, want Burketown", got)
	}
}

func TestAirportsInCity_CodeIsOneAirport(t *testing.T) {
	got := AirportsInCity("HUE") // Humera, not also the Vietnamese town
	if len(got) != 1 || got[0].Code != "HUE" {
		t.Errorf("AirportsInCity(HUE) = %v, want HUE alone", got)
	}
}
