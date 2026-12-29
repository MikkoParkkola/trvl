# airport_coords.csv

Every airport with scheduled passenger flights, plus the few others trvl names,
one row per IATA code: coordinates, country and the city it serves.

- Source: OurAirports `airports.csv` (https://ourairports.com/data/), downloaded 2026-12-29.
  Filter: `scheduled_service` is `yes`, the type is an airport (not a heliport, a
  seaplane base or a closed airport) and `iata_code` is three letters. Rows trvl
  already had are kept as they were. This file is also the source of airport
  countries (`models.AirportCountry`) and of the cities outside trvl's own tables.
- Licence: public domain (OurAirports releases its data to the public domain).
- Columns: `iata_code,name,municipality,iso_country,latitude_deg,longitude_deg,type`.
- Closed airports are not kept: TXL (Berlin Tegel) is BER, REP (Siem Reap) is SAI.

To add an airport, add its row from OurAirports; `TestAirportCoordsCoverNamedAirports`
fails when a named airport has no row.
