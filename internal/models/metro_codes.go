package models

import "strings"

// metroAirports are the airports of each IATA code that stands for a city and is
// not itself an airport code, main airport first. Source: Wikipedia, "IATA
// airport code", section "Cities with multiple commercial airports" (codes read
// 2026-12-22, airports 2027-01-02), without airports that airport_coords.csv
// does not have. The list is needed because the city name misses airports that
// lie in another town: Skavsta for Stockholm, Beauvais for Paris. A code like
// BKK, which is both the city and an airport, is not here. REK is added because
// Google's own place dictionary names it "Metropolitan Area", as it does LON,
// MIL, PAR, ROM and STO.
var metroAirports = map[string][]string{
	"BHZ": {"CNF"},
	"BJS": {"PEK", "PKX"},
	"BUE": {"EZE", "AEP"},
	"BUH": {"OTP", "BBU"},
	"CHI": {"ORD", "MDW", "RFD"},
	"JKT": {"CGK", "HLP"},
	"LON": {"LHR", "LGW", "STN", "LTN", "LCY", "SEN"},
	"MIL": {"MXP", "BGY", "LIN"},
	"MOW": {"SVO", "DME", "VKO", "ZIA"},
	"NYC": {"JFK", "EWR", "LGA"},
	"OSA": {"KIX", "ITM", "UKB"},
	"PAR": {"CDG", "ORY", "BVA"},
	"REK": {"KEF", "RKV"},
	"RIO": {"GIG", "SDU"},
	"ROM": {"FCO", "CIA"},
	"SAO": {"GRU", "CGH", "VCP"},
	"SEL": {"ICN", "GMP"},
	"SPK": {"CTS", "OKD"},
	"STO": {"ARN", "BMA", "NYO", "VST"},
	"TCI": {"TFS", "TFN"},
	"TYO": {"HND", "NRT"},
	"WAS": {"IAD", "DCA", "BWI"},
	"YMQ": {"YUL", "YHU", "YMX"},
	"YTO": {"YYZ", "YTZ", "YHM", "YKF"},
}

// MetroAirports lists the airports of a city code like LON, or nil for any other
// code. Callers must not change the list.
func MetroAirports(code string) []string {
	return metroAirports[strings.ToUpper(strings.TrimSpace(code))]
}
