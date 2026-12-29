package travelctx

import (
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// countryPrimaryAirport maps an ISO 3166-1 alpha-2 country code to that
// country's primary international gateway IATA code. This is a coarse
// last-resort fallback: used only when geo-IP gives us a country but the city
// could not be mapped to an airport. It covers the countries trvl's airport
// table already knows; unknown countries simply yield "" and the caller
// degrades to "no origin resolved".
//
// Scope is deliberately the busiest hub per country (the one a traveler is
// most likely to actually depart from), not every airport. Kept in sync by
// hand with models.AirportNames.
var countryPrimaryAirport = map[string]string{
	"FI": "HEL", "GB": "LHR", "FR": "CDG", "NL": "AMS", "DE": "FRA",
	"ES": "MAD", "IT": "FCO", "CH": "ZRH", "AT": "VIE", "BE": "BRU",
	"DK": "CPH", "NO": "OSL", "SE": "ARN", "IE": "DUB", "PT": "LIS",
	"GR": "ATH", "PL": "WAW", "CZ": "PRG", "HU": "BUD", "RO": "OTP",
	"BG": "SOF", "TR": "IST", "HR": "ZAG", "RS": "BEG", "EE": "TLL",
	"LV": "RIX", "LT": "VNO", "IS": "KEF",
	"US": "JFK", "CA": "YYZ", "MX": "MEX",
	"JP": "HND", "KR": "ICN", "CN": "PEK", "HK": "HKG", "TW": "TPE",
	"SG": "SIN", "TH": "BKK", "MY": "KUL", "ID": "CGK", "PH": "MNL",
	"VN": "SGN", "IN": "DEL", "LK": "CMB", "NP": "KTM", "KH": "PNH",
	"MM": "RGN",
	"AE": "DXB", "QA": "DOH", "SA": "RUH", "IL": "TLV", "JO": "AMM",
	"BH": "BAH", "OM": "MCT", "KW": "KWI",
	"ZA": "JNB", "KE": "NBO", "EG": "CAI", "MA": "CMN", "ET": "ADD",
	"NG": "LOS", "GH": "ACC", "SN": "DSS", "TN": "TUN",
	"AU": "SYD", "NZ": "AKL", "FJ": "NAN",
	"BR": "GRU", "AR": "EZE", "CL": "SCL", "CO": "BOG", "PE": "LIM",
	"EC": "UIO", "VE": "CCS", "UY": "MVD", "PA": "PTY", "CR": "SJO",
	"CU": "HAV", "DO": "SDQ", "JM": "MBJ",
}

// airportForLocation maps a detected location to a best-guess origin airport
// IATA code. It tries, in order:
//
//  1. City name → the first airport serving it (models.ResolveCityToAirports)
//     that lies in the country and near the coordinates, as far as both are known.
//  2. Coordinates → the nearest airport.
//  3. Country code → that country's primary hub (countryPrimaryAirport).
//
// Returns "" when none yields a match — the caller treats that as
// "origin unresolved" and falls back to requiring an explicit argument.
func airportForLocation(loc Location) string {
	country := strings.ToUpper(strings.TrimSpace(loc.Country))
	placed := loc.Lat != 0 || loc.Lon != 0
	for _, code := range models.ResolveCityToAirports(loc.City) {
		a, ok := models.LookupAirport(code)
		if ok && (country == "" || a.Country == country) && (!placed || a.Serves(loc.Lat, loc.Lon)) {
			return code
		}
	}
	if placed {
		if a, ok := models.NearestAirport(loc.Lat, loc.Lon); ok {
			return a.Code
		}
	}
	return countryPrimaryAirport[country]
}
