package models

import (
	_ "embed"
	"encoding/csv"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// airportCoordsCSV is the single source of airport coordinates: OurAirports
// rows (public domain) for every airport trvl names. See data/README.md.
//
//go:embed data/airport_coords.csv
var airportCoordsCSV string

// Airport is one airport with its location.
type Airport struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	City      string  `json:"city"`
	Country   string  `json:"country"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// AirportLookupResult is the reply of an airport lookup by city or code.
type AirportLookupResult struct {
	Success  bool      `json:"success"`
	Query    string    `json:"query"`
	Count    int       `json:"count"`
	Airports []Airport `json:"airports"`
}

// LookupAirports answers "which airports serve this city (or code)?", with
// coordinates. Success is false when nothing matches.
func LookupAirports(query string) AirportLookupResult {
	found := AirportsInCity(query)
	return AirportLookupResult{Success: len(found) > 0, Query: strings.TrimSpace(query), Count: len(found), Airports: found}
}

var (
	airportsOnce  sync.Once
	airportsByCode map[string]Airport
)

// loadAirports parses the embedded CSV (columns iata_code, name, municipality,
// iso_country, latitude_deg, longitude_deg, type). Rows that do not parse are
// skipped; a test pins that none are.
func loadAirports() {
	airportsByCode = map[string]Airport{}
	rows, _ := csv.NewReader(strings.NewReader(airportCoordsCSV)).ReadAll()
	for i, r := range rows {
		if i == 0 || len(r) < 6 {
			continue
		}
		lat, err1 := strconv.ParseFloat(r[4], 64)
		lon, err2 := strconv.ParseFloat(r[5], 64)
		if err1 != nil || err2 != nil || len(r[0]) != 3 {
			continue
		}
		airportsByCode[r[0]] = Airport{Code: r[0], Name: r[1], City: r[2], Country: r[3], Latitude: lat, Longitude: lon}
	}
}

// LookupAirport returns the airport with the given IATA code (case-insensitive).
func LookupAirport(code string) (Airport, bool) {
	airportsOnce.Do(loadAirports)
	a, ok := airportsByCode[strings.ToUpper(strings.TrimSpace(code))]
	return a, ok
}

// AirportCoords returns the latitude and longitude of an airport by IATA code.
func AirportCoords(code string) (lat, lon float64, ok bool) {
	a, ok := LookupAirport(code)
	return a.Latitude, a.Longitude, ok
}

// AirportsInCity returns the airports with coordinates that serve a city, by
// city name ("Berlin") or by IATA code, sorted by code. It is empty when the
// city is unknown.
func AirportsInCity(query string) []Airport {
	airportsOnce.Do(loadAirports)
	query = strings.TrimSpace(query)
	codes := map[string]bool{}
	for _, c := range ResolveCityToAirports(query) {
		codes[c] = true
	}
	for c, a := range airportsByCode {
		if strings.EqualFold(a.City, query) || strings.EqualFold(c, query) {
			codes[c] = true
		}
	}
	var out []Airport
	for c := range codes {
		if a, ok := airportsByCode[c]; ok {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}
