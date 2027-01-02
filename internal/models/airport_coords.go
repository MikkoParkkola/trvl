package models

import (
	_ "embed"
	"encoding/csv"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// airportCoordsCSV is the single source of airport coordinates and countries:
// OurAirports rows (public domain) for every airport with
// scheduled flights. See data/README.md.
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
	size      int     // sizeSmall, sizeMedium or sizeLarge
}

// AirportLookupResult is the reply of an airport lookup by city or code.
type AirportLookupResult struct {
	Success     bool      `json:"success"`
	Query       string    `json:"query"`
	Count       int       `json:"count"`
	Airports    []Airport `json:"airports"`
	Suggestions []string  `json:"suggestions,omitempty"`
}

// LookupAirports answers "which airports serve this city (or code)?", with
// coordinates. Success is false when nothing matches, and Suggestions then
// lists similar known city names.
func LookupAirports(query string) AirportLookupResult {
	var found []Airport
	for _, code := range MetroAirports(query) {
		if a, ok := LookupAirport(code); ok {
			found = append(found, a)
		}
	}
	if found == nil {
		found = AirportsInCity(query)
	}
	res := AirportLookupResult{Success: len(found) > 0, Query: strings.TrimSpace(query), Count: len(found), Airports: found}
	if !res.Success {
		res.Suggestions = SimilarCities(query, 3)
	}
	return res
}

var (
	airportsOnce   sync.Once
	airportsByCode map[string]Airport
	airportsByCity map[string][]Airport // folded place name -> airports, biggest first
)

// parseAirports reads the airport CSV, finding columns by header name. Any row
// that does not parse is an error: the file is embedded, so a bad row is a
// build-time mistake that a test catches, never a runtime condition.
func parseAirports(text string) (map[string]Airport, error) {
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("airport csv: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("airport csv: empty")
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	for _, h := range []string{"iata_code", "name", "municipality", "iso_country", "latitude_deg", "longitude_deg", "type"} {
		if _, ok := col[h]; !ok {
			return nil, fmt.Errorf("airport csv: missing column %q", h)
		}
	}
	out := make(map[string]Airport, len(rows))
	for n, r := range rows[1:] {
		lat, err1 := strconv.ParseFloat(r[col["latitude_deg"]], 64)
		lon, err2 := strconv.ParseFloat(r[col["longitude_deg"]], 64)
		code := r[col["iata_code"]]
		if err1 != nil || err2 != nil || !IsIATACode(code) {
			return nil, fmt.Errorf("airport csv: bad row %d (%q)", n+2, code)
		}
		name, city := r[col["name"]], r[col["municipality"]]
		if city == "" { // "Burketown Airport" names its town
			city = strings.TrimSpace(airportKindWords.ReplaceAllString(name, ""))
		}
		out[code] = Airport{Code: code, Name: name, City: city, Country: r[col["iso_country"]], Latitude: lat, Longitude: lon, size: airportSizes[r[col["type"]]]}
	}
	return out, nil
}

func loadAirports() {
	m, err := parseAirports(airportCoordsCSV)
	if err != nil {
		panic(err) // embedded data: a test fails first
	}
	airportsByCode = m
	airportsByCity = indexAirportCities(m)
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

// foldAirportText lowercases and strips accents, so "Malaga" meets "Málaga".
func foldAirportText(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(strings.TrimSpace(s))) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return unaccentable.Replace(b.String())
}

// unaccentable spells the letters that carry no separable accent the way
// people type them: "Tromso" for Tromsø, "Lodz" for Łódź.
var unaccentable = strings.NewReplacer("ø", "o", "ł", "l", "đ", "d", "ð", "d", "ı", "i", "ß", "ss", "æ", "ae", "œ", "oe", "’", "'")

// airportMetros lists airports that belong to a metro area but are named after
// their own town in the provider-facing city maps (Newark, Dulles). Only the
// airport lookup reads it; hotel and ground city resolution keep their own
// mappings.
var airportMetros = map[string][]string{
	"new york":   {"EWR"},
	"washington": {"DCA", "IAD"},
}

// municipalityNames returns the folded names in an airport's municipality,
// without the part in brackets: "Venezia (VE)" gives venezia.
func municipalityNames(city string) []string {
	var out []string
	for _, part := range strings.Split(city, ",") {
		part, _, _ = strings.Cut(part, "(")
		if name := foldAirportText(part); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// airportNamesCity reports whether the folded query names the airport's city:
// as a whole municipality part ("Luton, Luton", "Venezia (VE)" give Luton and
// Venezia), as the catalog's search-city label, or as the leading or trailing
// words of the catalog's display name ("London Luton", "Milan Bergamo", "Bali
// Denpasar").
func airportNamesCity(a Airport, want string) bool {
	if want == "" {
		return false
	}
	if slices.Contains(municipalityNames(a.City), want) {
		return true
	}
	if foldAirportText(airportSearchCities[a.Code]) == want {
		return true
	}
	display := strings.Fields(foldAirportText(AirportNames[a.Code]))
	if n := len(display); n > 1 && IsIATACode(strings.ToUpper(display[n-1])) {
		display = display[:n-1] // "new york jfk" -> "new york"
	}
	q := strings.Fields(want)
	if len(q) == 0 || len(q) > len(display) {
		return false
	}
	return slices.Equal(display[:len(q)], q) || slices.Equal(display[len(display)-len(q):], q)
}

// AirportsInCity returns the airports with coordinates that serve a city, by
// city name ("Berlin", accents and case ignored) or by IATA code, sorted by
// country then code. A name that clearly means one place (London) gives that
// place; one that fits several (San Jose) gives them all, each carrying its
// Country. A trailing ISO country code ("London, CA") keeps only that
// country's airports. It is empty when the city is unknown.
func AirportsInCity(query string) []Airport {
	airportsOnce.Do(loadAirports)
	query = strings.TrimSpace(query)
	country := ""
	if i := strings.LastIndex(query, ","); i >= 0 {
		if cc := strings.ToUpper(strings.TrimSpace(query[i+1:])); CountryNames[cc] != "" {
			query, country = strings.TrimSpace(query[:i]), cc
		}
	}
	if a, ok := airportsByCode[strings.ToUpper(query)]; ok && IsAirportToken(query) && (country == "" || a.Country == country) {
		return []Airport{a}
	}
	want := foldAirportText(query)
	codes := map[string]bool{}
	for _, c := range ResolveCityToAirports(query) {
		codes[c] = true
	}
	for _, c := range airportMetros[want] {
		codes[c] = true
	}
	known := slices.Collect(maps.Keys(codes)) // a city of the hand-made tables, or one place of the list
	elsewhere := func(a Airport) bool {
		return country == "" && len(known) > 0 && !slices.ContainsFunc(known, func(c string) bool {
			k := airportsByCode[c]
			return a.Serves(k.Latitude, k.Longitude)
		})
	}
	for c, a := range airportsByCode {
		if airportNamesCity(a, want) && !elsewhere(a) {
			codes[c] = true
		}
	}
	for _, a := range airportsNamed(query) {
		if !elsewhere(a) {
			codes[a.Code] = true
		}
	}
	out := []Airport{}
	for c := range codes {
		if a, ok := airportsByCode[c]; ok && (country == "" || a.Country == country) {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Country != out[j].Country {
			return out[i].Country < out[j].Country
		}
		return out[i].Code < out[j].Code
	})
	return out
}
