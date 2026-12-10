# airport_coords.csv

Coordinates for every airport trvl names (`AirportNames`, `airportCountries`,
`airportSearchCities`), one row per IATA code.

- Source: OurAirports `airports.csv` (https://ourairports.com/data/), downloaded 2026-12-10.
  Filter: rows whose `iata_code` is in trvl's code set (the union of `AirportNames`,
  `airportCountries` and `airportSearchCities`), closed airports excluded.
- Licence: public domain (OurAirports releases its data to the public domain).
- Columns: `iata_code,name,municipality,iso_country,latitude_deg,longitude_deg,type`.
- Closed airports are not kept: TXL (Berlin Tegel) is BER, REP (Siem Reap) is SAI.

To add an airport, add its row from OurAirports; `TestAirportCoordsCoverNamedAirports`
fails when a named airport has no row.
