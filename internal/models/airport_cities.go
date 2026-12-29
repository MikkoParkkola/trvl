package models

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	// samePlaceKm is how far apart airports of one city may be. Same-named
	// cities lie further apart; the few names that stay ambiguous are refused.
	samePlaceKm = 150
	// largeAirportKm is how far a traveller goes for a large airport before a
	// nearer, smaller one is taken.
	largeAirportKm = 100
)

// Airport sizes, from the OurAirports type. The zero value is the smallest.
const (
	sizeSmall = iota
	sizeMedium
	sizeLarge
)

var airportSizes = map[string]int{"medium_airport": sizeMedium, "large_airport": sizeLarge}

// airportCityAliases are everyday names of places that the list spells another
// way or gives only to a smaller place.
var airportCityAliases = map[string][]string{
	"azores":    {"PDL"},
	"bariloche": {"BRC"},
	"basel":     {"BSL"},
	"cebu":      {"CEB"},
	"cluj":      {"CLJ"},
	"cologne":   {"CGN"},
	"danang":    {"DAD"},
	"fez":       {"FEZ"},
	"florence":  {"FLR"},
	"genoa":     {"GOA"},
	"goa":       {"GOI", "GOX"},
	"hanover":   {"HAJ"},
	"koh samui": {"USM"},
	"kona":      {"KOA"},
	"ljubljana": {"LJU"},
	"madeira":   {"FNC"},
	"maldives":  {"MLE"},
	"mauritius": {"MRU"},
	"okinawa":   {"OKA"},
	"padua":     {"VCE"},
	"reunion":   {"RUN"},
	"st louis":  {"STL"},
	"xian":      {"XIY"},
}

// airportKindWords end the part of an airport's name that says where it is:
// "Graz Airport", "Oulu International Airport".
var airportKindWords = regexp.MustCompile(`(?i)\b(airport|international|intercontinental|regional|municipal|metropolitan|domestic|county|memorial|airfield|aerodrome|field|air base)\b.*`)

// indexAirportCities lists the airports of each folded place name, biggest
// first. The municipality counts first. A place no municipality names is taken
// from the airport's own name, because many airports lie in a town next to the
// city they serve (Graz, Turin), and from airportCityAliases.
func indexAirportCities(byCode map[string]Airport) map[string][]Airport {
	towns := make(map[string][]Airport, len(byCode))
	for _, a := range byCode {
		for _, name := range municipalityNames(a.City) {
			towns[name] = append(towns[name], a)
		}
	}
	others := map[string][]Airport{}
	add := func(name string, a Airport) {
		name = strings.Trim(name, " -–/")
		_, code := byCode[strings.ToUpper(name)] // "lea" is an airport, not Lea County
		if len(name) > 2 && !code && towns[name] == nil && !slices.Contains(others[name], a) {
			others[name] = append(others[name], a)
		}
	}
	for _, a := range byCode {
		place := airportKindWords.ReplaceAllString(foldAirportText(a.Name), "")
		add(place, a)
		town, _, _ := strings.Cut(foldAirportText(a.City), "(")
		for _, part := range append(strings.FieldsFunc(place, isPlaceSeparator), strings.Split(town, "/")...) {
			add(part, a)
		}
	}
	for name, codes := range airportCityAliases {
		others[name] = towns[name] // Florence in South Carolina stays, beside the bigger one
		for _, code := range codes {
			if a, ok := byCode[code]; ok && !slices.Contains(others[name], a) {
				others[name] = append(others[name], a)
			}
		}
	}
	maps.Copy(towns, others)
	for _, as := range towns {
		sort.Slice(as, func(i, j int) bool {
			if as[i].size != as[j].size {
				return as[i].size > as[j].size
			}
			return as[i].Code < as[j].Code
		})
	}
	return towns
}

func isPlaceSeparator(r rune) bool { return r == '-' || r == '–' || r == '/' }

// KmFrom returns the distance between the airport and the coordinates.
func (a Airport) KmFrom(lat, lon float64) float64 {
	return haversineMeters(a.Latitude, a.Longitude, lat, lon) / 1000
}

// airportsNamed returns every airport of the name, biggest first, whichever
// place it is.
func airportsNamed(name string) []Airport {
	airportsOnce.Do(loadAirports)
	return airportsByCity[foldAirportText(name)]
}

// IsAirportToken reports whether a three-letter word is meant as an airport
// code rather than as a city. Capitals are a code, and so is any airport of the
// hand-made table ("hel"); otherwise a city of that name wins, so "Pau" is the
// French town and "Hue" the Vietnamese one, not two airports far away.
func IsAirportToken(s string) bool {
	up := strings.ToUpper(s)
	return IsIATACode(up) && (s == up || AirportNames[up] != "" || len(ResolveCityToAirports(s)) == 0)
}

// catalogCityAirports returns the airports of the one place the name means,
// biggest first, or nil when there is none or the name fits several. The
// biggest airport decides the place: Columbus is Ohio's, not Georgia's.
func catalogCityAirports(name string) []string {
	as := airportsNamed(name)
	var codes []string
	for _, a := range as {
		near := a.KmFrom(as[0].Latitude, as[0].Longitude) <= samePlaceKm
		if !near && a.size == as[0].size {
			return nil
		}
		if near && (a.size > sizeSmall || as[0].size == sizeSmall) {
			codes = append(codes, a.Code)
		}
	}
	return codes
}

// Serves reports whether the airport is close enough to the coordinates for a
// traveller there to use it.
func (a Airport) Serves(lat, lon float64) bool {
	return a.KmFrom(lat, lon) <= samePlaceKm
}

// NearestAirport returns the airport a traveller at the coordinates would most
// likely use: the nearest large one within largeAirportKm, else the nearest
// large or medium one within samePlaceKm, else the nearest small one there.
func NearestAirport(lat, lon float64) (Airport, bool) {
	airportsOnce.Do(loadAirports)
	var best Airport
	bestKm, bestSize := 0.0, -1
	for _, a := range airportsByCode {
		km, size := a.KmFrom(lat, lon), a.size
		if size == sizeLarge && km > largeAirportKm {
			size = sizeMedium
		}
		if km > samePlaceKm {
			continue
		}
		if size > bestSize || size == bestSize && (km < bestKm || km == bestKm && a.Code < best.Code) {
			best, bestKm, bestSize = a, km, size
		}
	}
	return best, best.Code != ""
}

// AirportFor turns an airport code or a city name into one airport. A city with
// several airports is refused with its list, because the choice changes fares.
func AirportFor(typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	if IsAirportToken(typed) {
		return strings.ToUpper(typed), nil
	}
	codes := ResolveCityToAirports(typed)
	switch len(codes) {
	case 0:
		return "", UnresolvedPlace(typed)
	case 1:
		return codes[0], nil
	}
	names := make([]string, len(codes))
	for i, code := range codes {
		names[i] = code
		if a, ok := LookupAirport(code); ok {
			names[i] += " (" + a.Name + ")"
		}
	}
	return "", fmt.Errorf("%q has several airports; pass one of them: %s", typed, strings.Join(names, ", "))
}

// UnresolvedPlace explains a name that gave no airport: it fits several places,
// whose airports are listed, or trvl does not know it. The caller's own
// spelling is echoed.
func UnresolvedPlace(name string) error {
	if as := airportsNamed(name); len(as) > 0 {
		list := make([]string, len(as))
		for i, a := range as {
			list[i] = fmt.Sprintf("%s (%s, %s)", a.Code, a.Name, a.Country)
		}
		return fmt.Errorf("%q fits several places; pass the 3-letter IATA code of the airport instead: %s", name, strings.Join(list, ", "))
	}
	msg := fmt.Sprintf("%q is not an IATA airport code and not a city in trvl's airport list; pass the 3-letter IATA code of the airport instead", name)
	if similar := SimilarCities(name, 3); len(similar) > 0 {
		msg += " (known cities with a similar name: " + strings.Join(similar, ", ") + ")"
	}
	return errors.New(msg)
}
