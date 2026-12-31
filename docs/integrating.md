# Integrating with trvl

This page is the contract for programs that call trvl (CLI with `--format json`, or the MCP tools) and show its results to people. Every JSON example below is decoded into the real Go model in CI, so a field named here exists in trvl's output. Field names are the JSON tags in `internal/models`.

Status: describes `main` at the time of writing. The JSON examples are excerpts: fields not under discussion are left out, and every field this page names appears in an example. Fields are optional unless noted. An optional field is left out when it is false, 0, null, or an empty string, array or map, so an absent field can mean false or zero as well as "not set".

## The rule

**You must never claim "no results" unless `completeness.state` is `"complete"`.** A search that timed out, was blocked or failed on some provider is not a search that found nothing. Show "nothing found" only when `completeness.state` is `complete`; otherwise say which providers did not answer (`completeness.missing`, with the detail in `provider_statuses`).

## Provider statuses and completeness

Every flight, hotel and ground search returns `provider_statuses` (one entry per provider asked) and `completeness` (a summary of them).

Provider `status` values: `ok`, `checked_hit` (answered with results), `checked_no_hit` (answered, nothing matched), `failed`, `timeout` (outcome unknown, not empty), `rate_limited` (blocked or throttled, retryable), `not_configured` (credential or connector missing, never checked), `not_authorized`, `stale`, `circuit_broken` (skipped after repeated failures), `skipped` (not queried for this request), `disabled`, `error` (legacy generic failure).

`completeness.state` is `complete` (every provider that was asked gave a definitive answer), `partial` (some timed out or failed; results may be missing) or `blocked` (no provider gave a usable answer). `queried` counts providers actually attempted, `succeeded` those with a definitive answer, `missing` the ids that did not answer.

```json HotelSearchResult
{
  "success": true,
  "count": 1,
  "hotels": [
    {"name": "Hotel Example", "hotel_id": "h1", "rating": 8.4, "review_count": 120, "stars": 4,
     "price": 120, "currency": "EUR", "address": "1 Example Street", "lat": 41.9, "lon": 12.5}
  ],
  "provider_statuses": [
    {"id": "google_hotels", "name": "Google Hotels", "status": "checked_hit", "results": 1},
    {"id": "booking", "name": "Booking.com", "status": "timeout", "error": "auxiliary provider budget exceeded: context deadline exceeded", "reason": "timeout"}
  ],
  "completeness": {"state": "partial", "queried": 2, "succeeded": 1, "missing": ["booking"]}
}
```

Here the one hotel is real, but Booking.com did not answer, so a "cheapest in town" claim would be a guess. A call can bound each provider with `--provider-timeout` (MCP `provider_timeout`) and pick sources with `--provider` (MCP `provider`); a slow provider then shows `timeout` while the others' results still come back.

## Hotel prices: basis, confidence, provenance

A hotel's headline `price` is the most trusted quote among its `sources`, named by `headline_provider`.

- `price_basis` says what the number is: `lead_in` (a "from" price), `room_nightly`, `room_total`, `tax_inclusive_total`, or `monthly` (a monthly rent).
- `price_confidence` says how far to trust it: `unverified` (a teaser), `room_level` (a real room rate) or `verified`.
- `price_warnings` lists machine-readable caveats: `mixed_source_currencies`, `currency_not_converted`, `min_stay_unknown`, `first_month_rent`.
- `price_provenance` on a hotel is `unavailable` when no source carries a usable price; then `price` is 0 and must not be shown as a free room. Absent, it means a usable price was found.
- `sources` lists every provider quote for the hotel, each with its own `price_basis` and `price_confidence`; the headline `price` is one of them.

```json HotelSearchResult
{
  "success": true,
  "count": 2,
  "hotels": [
    {"name": "Hotel Example", "hotel_id": "h1", "rating": 8.4, "review_count": 120, "stars": 4,
     "price": 120, "currency": "EUR", "address": "1 Example Street", "lat": 41.9, "lon": 12.5,
     "price_basis": "room_nightly", "price_confidence": "room_level", "headline_provider": "booking",
     "price_warnings": ["mixed_source_currencies"],
     "booking_url": "https://www.booking.com/hotel/it/hotel-example.html?checkin=2027-03-01&checkout=2027-03-03&group_adults=2",
     "booking_url_kind": "offer",
     "sources": [
       {"provider": "booking", "price": 120, "currency": "EUR", "price_basis": "room_nightly", "price_confidence": "room_level"},
       {"provider": "google_hotels", "price": 99, "currency": "USD", "price_basis": "lead_in", "price_confidence": "unverified"}
     ]},
    {"name": "Hotel Without A Quote", "hotel_id": "h2", "rating": 0, "review_count": 0, "stars": 0,
     "price": 0, "currency": "", "address": "", "lat": 0, "lon": 0, "price_provenance": "unavailable"}
  ],
  "provider_statuses": [
    {"id": "google_hotels", "name": "Google Hotels", "status": "checked_hit", "results": 2}
  ],
  "completeness": {"state": "complete", "queried": 1, "succeeded": 1}
}
```

## Booking links: offer, search or unknown

Every hotel, flight and ground search result, every airport-transfer route, every planned route leg and every accommodation offer, and every entry of their `sources`, that has a link (`booking_url`, or the provider link of an accommodation offer) also has a `booking_url_kind`, so a client can label the button honestly. The same holds for the other results that carry a link: car offers, multimodal itineraries and their legs, hotel candidates and verified rates, re-book decisions, and every room, provider price and inventory quote with a provider link. Links you entered yourself (trip legs, saved holds) are your own records and carry no kind.

- `offer`: the link reproduces this result at this price. It carries the result's identity and the stay dates that set the price (today only a Booking.com property page with valid check-in and check-out dates qualifies). Safe to label "book this offer".
- `search`: the link opens a list of results for the query (a Google Travel page, or an airline or operator page prefilled with the route and date). Label it "see offers", not "book this price".
- `unknown`: not verified. trvl never guesses `offer`: a provider whose links have not been checked reports `unknown`.

A result without a link has no `booking_url_kind`. A ground route always prints `booking_url`, as an empty string when it has no link.

## Monthly rentals for long stays

For a stay of a calendar month or more, hotel searches also list monthly rentals from the mid-term sources. They are marked `price_basis: "monthly"`: `price` is the **monthly rent**, never a nightly rate, so do not multiply it by nights. `nightly_equivalent` (rent x 12 / 365) appears only where the provider charges part-months by the day, `monthly_billing` says how a part-month is charged (`prorated_daily`, `per_listing`, `not_stated`), and `min_stay_nights` or `min_stay_months` carries the listing's own minimum when published. A nightly search for a shorter stay leaves monthly rents out and counts them in `monthly_omitted`.

```json HotelSearchResult
{
  "success": true,
  "count": 1,
  "hotels": [
    {"name": "Furnished Studio", "hotel_id": "m1", "rating": 0, "review_count": 0, "stars": 0,
     "price": 1800, "currency": "EUR", "address": "2 Example Street", "lat": 41.9, "lon": 12.5,
     "property_type": "apartment", "price_basis": "monthly", "monthly_billing": "prorated_daily",
     "nightly_equivalent": 59.18, "min_stay_nights": 28, "min_stay_months": 1}
  ],
  "completeness": {"state": "complete", "queried": 1, "succeeded": 1},
  "monthly_omitted": 0
}
```

## Ground stops: identity and position

A ground stop (the departure or arrival of a route or leg) may say which stop it is and where. These fields are set only when the source supplied them; a stop never gets a guessed id or coordinate. A coordinate of 0 is a real position; a missing one is left out, and latitude and longitude come together or not at all.

| Field | Meaning |
|---|---|
| id | the provider's own stop id; only meaningful together with provider |
| provider | whose id it is; present only when id is |
| lat, lon | coordinates of the stop |

Who supplies what today:

- FlixBus: id (its station id), and coordinates when FlixBus's stations lookup lists the station with a location. The search response itself carries none; the lookup is optional, so a failed lookup leaves the stop with its id only.
- Transitous: id and coordinates, where its feed names them.
- Distribusion: id (its station code), and coordinates when the response includes the station.
- Deutsche Bahn (EVA number), NS (UIC code), Italo (station code) and ÖBB's timetable (external id, leg stops only): id, no coordinates.
- VR (Digitransit): coordinates; no id.
- Every other ground provider: neither, because its answer carries no stop id (a city or port code does not count) and no coordinates.

## Flight and ground prices: provenance

A flight or ground route carries `price_provenance`:

- `live`: one fare for this departure, parsed from the upstream answer;
- `estimated`: a table value, a day-best or a calendar minimum: indicative, not a quote for this departure;
- `unavailable`: no fare is known and `price` is 0. It is not a free ticket.

```json FlightSearchResult
{
  "success": true,
  "count": 1,
  "trip_type": "one_way",
  "flights": [
    {"price": 0, "currency": "EUR", "price_provenance": "unavailable", "duration": 195, "stops": 0}
  ],
  "provider_statuses": [
    {"id": "google_flights", "name": "Google Flights", "status": "checked_hit", "results": 1}
  ],
  "completeness": {"state": "complete", "queried": 1, "succeeded": 1}
}
```

```json GroundSearchResult
{
  "success": true,
  "count": 3,
  "routes": [
    {"provider": "flixbus", "type": "bus", "price": 19.9, "currency": "EUR", "price_provenance": "live", "duration_minutes": 240, "transfers": 0},
    {"provider": "db", "type": "train", "price": 29, "currency": "EUR", "price_provenance": "estimated", "duration_minutes": 200, "transfers": 1},
    {"provider": "ferry", "type": "ferry", "price": 0, "currency": "EUR", "price_provenance": "unavailable", "duration_minutes": 90, "transfers": 0}
  ],
  "provider_statuses": [
    {"id": "flixbus", "name": "FlixBus", "status": "checked_hit", "results": 1},
    {"id": "db", "name": "Deutsche Bahn", "status": "checked_hit", "results": 1},
    {"id": "ferry", "name": "Ferry", "status": "checked_hit", "results": 1}
  ],
  "completeness": {"state": "complete", "queried": 3, "succeeded": 3}
}
```

## MCP over HTTP, read-only

`trvl mcp` speaks stdio by default. `trvl mcp --http` serves MCP over HTTP on `127.0.0.1:8080` (change with `--host` and `--port`) and refuses to start without authentication. For an integrator that only searches, hand out a read-only credential:

```sh
TRVL_MCP_READ_TOKEN="$READ_TOKEN" TRVL_MCP_WRITE_TOKEN="$WRITE_TOKEN" trvl mcp --http
```

Pass the tokens through the environment, as above, rather than as `--read-token` and `--write-token` arguments: arguments show up in process listings. `--read-token` (or `TRVL_MCP_READ_TOKEN`) authorises only the read scope: tools marked read-only, which covers searching. `--write-token` (or `TRVL_MCP_WRITE_TOKEN`) adds the tools that change state. `--token` (or `TRVL_MCP_TOKEN`) is one all-access token, and OAuth 2.1 token introspection is available for remote use (see `docs/REMOTE-MCP-OAUTH.md`).

## Relative dates

Any date input accepts `today` and `tomorrow` (any case) in place of a YYYY-MM-DD date: command-line date arguments and date flags, and the date arguments of the MCP tools, including through the `travel` tool. They are turned into ISO dates once, before the command or tool runs, so every reply shows the ISO date. The day is the user's own: the zone of the machine trvl runs on (the `TZ` setting is honoured). Over stdio, which is how an AI client starts trvl, that is the user's zone; an HTTP server uses its own. Nothing else is understood: no weekday names and no offsets such as `today+3`.

A date is accepted when it is today or later anywhere on Earth, so your local today is never refused, whatever your zone.

An MCP reply to a call that used one of the words ends with a line giving each resolved date and the time zone it was read in, and the tool descriptions say so too. A client in a different zone from an HTTP server should send ISO dates. Resolving the words and checking for a past date use one clock per call.

## Discovering what this build can do

`trvl capabilities` prints one JSON document (always JSON, whatever `--format` says; offline): the version, the global flags, every command with its flags, every provider and whether headless mode is on. It is read from the live command tree, so a new command or flag appears without anyone editing a list. Hidden commands and flags and the generated help and completion commands are left out; a flag a command inherits from a parent command (other than a global flag) is listed on it, marked as inherited. Defaults that contain your home directory show it as `~`.

Providers are listed with a category and a kind: built-in ones (flights, hotels, ground) are part of the binary, optional ones are reviewed definitions you can enable or disable, and only those carry an enabled state. The document has its own schema version, which counts changes to this document only: it goes up when a key is removed or renamed or a value changes type, and does not when a key is added. Other JSON replies do not carry a version yet.

## Headless and automated runs

One switch covers a packaged deployment: `TRVL_HEADLESS=1` (any value except empty, `0`, `false` or `no`) stands in for all of these at once: `TRVL_NO_TELEMETRY`, `NO_TELEMETRY`, `DO_NOT_TRACK`, `TRVL_DISABLE_UPDATE_CHECK`, `TRVL_NO_BROWSER_COOKIES`, `TRVL_NO_TIER2_CDP`, `TRVL_ALLOW_BROWSER_FALLBACKS=false` and `CI=1`. It does not export any of them: child processes see only what you set. As `CI=1` does, it also turns off the automatic IP-based location lookup. A value you set yourself always wins, so `TRVL_HEADLESS=1` with `TRVL_ALLOW_BROWSER_FALLBACKS=true` keeps the fallbacks on. `trvl capabilities` reports whether headless mode is on.

The same settings, one by one: trvl makes two background network calls beyond your searches. Switch them off in servers, containers and tests:

- `TRVL_NO_TELEMETRY`, `NO_TELEMETRY` or `DO_NOT_TRACK` (any value except empty, `0` or `false`) stops the anonymous daily heartbeat. It is also skipped automatically in CI and dev builds.
- `TRVL_DISABLE_UPDATE_CHECK` (any value except empty, `0` or `false`) stops the update-available check. It is also skipped in recognised CI environments.

`TRVL_PROVIDER_TIMEOUT` (for example `8s`) sets the per-provider time budget when no `--provider-timeout` is given.

`TRVL_NOMINATIM_URL` replaces the place-name lookup server (OpenStreetMap's public Nominatim) with the full search address of another one, for example `http://localhost:8080/search`. An empty or unusable value is ignored, and trvl prints one warning line on stderr that names the variable when the value is set but unusable. A server on your own machine also needs `TRVL_ALLOW_LOCAL_PROVIDERS=1`, because every place lookup refuses loopback addresses otherwise. Place lookups follow trvl's proxy rules: a proxy on a private address needs `TRVL_ALLOW_PRIVATE_PROXY=1`, and a proxy with a user name is not supported. trvl keeps to one request per second across the whole program on the public server only; a server you name sets its own rules.

When a search carries a `destination` object (weather, safety, holidays, currency) and that object has a non-empty `note`, the destination feeds were not reached for this answer. Its `location` stays; every other field in it is empty or zero, not "nothing to report" (the example below is shortened: the object still carries those zero-valued fields): show the note, not the fields. When only some facts could not be loaded, `missing` names them (`country`, `currency`, `holidays`, `safety`, `weather`) and every other fact is valid. `safety.level` runs from 1 (lowest risk) to `level_max`; it is absent when the source gives no single level for the place, and `safety.advisory` then says why.

```json HotelSearchResult
{"success": true, "destination": {"location": "Oslo", "note": "Destination info unavailable right now."}}
```

Here only the exchange rate could not be loaded:

```json HotelSearchResult
{"success": true, "destination": {"location": "Oslo", "country": {"name": "Norway", "code": "NO", "capital": "Oslo"}, "weather": {"forecast": [{"date": "2027-05-16", "temp_high_c": 15, "temp_low_c": 6}]}, "holidays": [{"date": "2027-05-17", "name": "Constitution Day", "type": "Public"}], "safety": {"level": 1, "level_max": 4, "advisory": "Exercise Normal Precautions", "source": "US State Department"}, "currency": {"local_currency": "NOK", "base_currency": "EUR"}, "missing": ["currency"]}}
```
