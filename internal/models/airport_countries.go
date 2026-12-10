package models

// AirportCountry maps an IATA airport code to its ISO 3166-1 alpha-2 country
// code; "" when the airport is unknown. It reads the shared airport record
// (internal/models/data/airport_coords.csv), the single source of airport
// countries.
func AirportCountry(code string) string {
	a, _ := LookupAirport(code)
	return a.Country
}
