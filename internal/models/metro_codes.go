package models

import "strings"

// metroCities are IATA codes for a city with several airports that are not
// themselves an airport code. Source: Wikipedia, "IATA airport code", section
// "Cities with multiple commercial airports", the list of cities whose code is
// reserved for the city (read 2026-12-22). A code like BKK, which is both the
// city and an airport, is not here. REK is added because Google's own place
// dictionary names it "Metropolitan Area", as it does LON, MIL, PAR, ROM and STO.
var metroCities = map[string]string{
	"BHZ": "Belo Horizonte", "BJS": "Beijing", "BUE": "Buenos Aires", "BUH": "Bucharest",
	"CHI": "Chicago", "JKT": "Jakarta", "LON": "London", "MIL": "Milan", "MOW": "Moscow",
	"NYC": "New York", "OSA": "Osaka", "PAR": "Paris", "REK": "Reykjavik",
	"RIO": "Rio de Janeiro", "ROM": "Rome", "SAO": "Sao Paulo", "SEL": "Seoul",
	"SPK": "Sapporo", "STO": "Stockholm", "TCI": "Tenerife", "TYO": "Tokyo",
	"WAS": "Washington", "YMQ": "Montreal", "YTO": "Toronto",
}

// MetroCity is the city a code like LON stands for, or "" for any other code.
func MetroCity(code string) string {
	return metroCities[strings.ToUpper(strings.TrimSpace(code))]
}
