# Legal Analysis

## What trvl does

trvl accesses public-facing internal APIs from Google and European transport providers. It sends HTTP requests to the same endpoints that a web browser uses when you visit google.com/travel, flixbus.com, or similar sites. This is the same approach used by [fli](https://github.com/punitarani/fli) (3,100+ stars, MIT licensed, openly reverse-engineers Google Flights since January 2025).

Specifically, trvl:

- Sends HTTP requests to publicly accessible URLs (no VPN tunneling, no network-level tricks)
- Parses the responses (JSON, HTML, GraphQL) into structured data
- Applies a token-bucket rate limiter to every provider
- Does not store or redistribute the raw responses

## Legal precedent

Three cases are directly relevant:

**hiQ Labs v. LinkedIn (2022, 9th Circuit)** -- The court ruled that scraping publicly accessible data does not violate the Computer Fraud and Abuse Act (CFAA). The CFAA's "without authorization" language applies to systems that require authentication, not to public-facing websites. This is the leading US case on scraping public data.

**Meta Platforms v. Bright Data (2024, N.D. Cal.)** -- Meta's claims were dismissed for Bright Data's collection of publicly available data. The court distinguished between accessing public pages (lawful) and circumventing access controls to reach private data (potentially unlawful). trvl only accesses public pages.

**fli library (2025-present)** -- The [fli](https://github.com/punitarani/fli) library has openly reverse-engineered Google Flights' batchexecute protocol since January 2025, accumulating 3,100+ stars. It remains available on GitHub and PyPI with no legal challenge from Google. trvl uses the same protocol and approach, with attribution to fli.

## What trvl does NOT do

- **No authentication bypass** -- trvl never logs in, never supplies credentials, never accesses content behind a login wall
- **No CAPTCHA solving** -- if Google or any provider presents a CAPTCHA, trvl returns an error
- **No rate limit circumvention** -- trvl includes its own rate limiters that are more conservative than what the providers would allow; it backs off exponentially on 5xx responses; after a Google HTTP 429 or rate-limit error it makes no further Google calls until a cooldown ends, and after Google Flights refuses a request (wrb.fr status 9 or 13, or HTTP 403) it makes no further Google Flights calls until a cooldown ends
- **No personal data collection** -- trvl searches for flights, hotels, and transport routes; it does not collect, store, or process personal information about individuals
- **No content behind login** -- every endpoint trvl accesses is reachable by an unauthenticated browser visit
- **No Terms of Service circumvention** -- trvl does not agree to any ToS (it never visits a page with a ToS clickwrap), so there is no contractual obligation to breach

## Rate limiting

Every provider has a client-side token-bucket rate limiter implemented via Go's `golang.org/x/time/rate` package. The limits are deliberately conservative:

| Provider | Limit | Implementation |
|----------|-------|----------------|
| Google (flights, hotels, explore) | 10 req/s, burst 1 | `internal/batchexec/client.go` |
| FlixBus | 10 req/s, burst 1 | `internal/ground/search.go` |
| RegioJet | 10 req/s, burst 1 | `internal/ground/search.go` |
| Deutsche Bahn | 1 req/2s (0.5 req/s) | `internal/ground/deutschebahn.go` |
| SNCF | 1 req/6s (~0.17 req/s) | `internal/ground/sncf.go` |
| Eurostar | 1 req/20s (0.05 req/s) | `internal/ground/eurostar.go` |
| Transitous | 1 req/6s (~0.17 req/s) | `internal/ground/transitous.go` |

Google server errors (5xx) retry with exponential backoff (base 1s, max 3 retries). A Google refusal is not retried: trvl records a cooldown (Google's retry hint when the response carries one, capped at 15 minutes; otherwise 15 minutes, or 60 seconds for HTTP 429) and keeps it for the next trvl process on the same machine too. An HTTP 429, or a rate-limit error object on an HTTP 200 or on a Google Flights HTTP 403, pauses every Google call. A Google Flights answer carrying wrb.fr status 9 or 13 (Google gives no reason) on an HTTP 200, or a Google Flights HTTP 403 without a rate-limit object, pauses Google Flights calls only; Google Hotels and the other Google pages keep working. Non-Google hosts still retry HTTP 429. The in-memory cache (5-minute TTL for flights, 10-minute for hotels, 1-hour for destinations) further reduces request volume, and a refusal body is not cached as a successful fare.

## Provider-specific notes

### Google Flights and Hotels

trvl uses Google's `batchexecute` protocol -- the same internal RPC mechanism that google.com/travel uses in the browser. The [fli](https://github.com/punitarani/fli) library documented this protocol in January 2025 and it has been used by thousands of developers since. Google has not taken action against fli or any similar project. The TLS fingerprint impersonation (via [utls](https://github.com/refraction-networking/utls)) ensures requests look like normal Chrome browser traffic.

### FlixBus

FlixBus exposes a public REST API at `global.api.flixbus.com` that requires no authentication. This API is used by their own website and mobile app. Multiple open-source projects use it (e.g., [CombiTrip](https://github.com/combitrip), various FlixBus API wrappers on GitHub).

### RegioJet

RegioJet's public API at `brn-ybus-pubapi.sa.cz` is unauthenticated and serves their website and third-party integrations. It returns standard JSON responses with no access restrictions.

### Eurostar

Eurostar's `site-api.eurostar.com/gateway` GraphQL endpoint is the same API their booking website uses. It requires no authentication for schedule and price queries.

### Deutsche Bahn

DB's Vendo API at `int.bahn.de/web/api` powers their international booking site. Deutsche Bahn has a long history of supporting open data initiatives (DB Open Data Portal, HAFAS-based projects). Multiple established open-source projects access DB's APIs, including [direkt.bahn.guru](https://github.com/juliuste/direkt.bahn.guru) and the broader [FPTF ecosystem](https://github.com/public-transport/friendly-public-transport-format).

### SNCF

SNCF Connect's API serves their booking frontend. SNCF actively publishes open data through [data.sncf.com](https://data.sncf.com/) and supports the open transit data ecosystem. trvl's conservative 1-request-per-6-seconds limit generates less traffic than a single user browsing their website.

### Transitous

[Transitous](https://transitous.org) publishes public transit timetables through a MOTIS2 API (`api.transitous.org`). trvl calls it without a key and gets schedules, no fares. Its data sources are listed at <https://transitous.org/sources/>.

## Risk assessment

### What could happen

- **API changes** -- Google or any provider could change their API format at any time, breaking trvl's parsing. This is the most likely disruption and is purely a maintenance issue, not a legal one.
- **IP blocking** -- Providers could block requests from known cloud/VPN IPs or implement stricter bot detection. trvl's rate limiting makes this unlikely for individual users, but possible at scale.
- **Cease and desist** -- A provider could send a C&D letter requesting that trvl stop accessing their API. This would be a business decision to comply with, not a legal obligation under current case law (per hiQ v. LinkedIn).

### What is unlikely

- **Lawsuit** -- Given hiQ v. LinkedIn, Meta v. Bright Data, and the continued existence of fli and hundreds of similar projects, a lawsuit over accessing public travel data is extremely unlikely. There is no precedent for it succeeding.
- **Criminal liability** -- The CFAA requires access "without authorization" to a protected computer. Public APIs that require no authentication do not meet this threshold under current 9th Circuit interpretation.
- **GDPR/privacy issues** -- trvl does not collect, store, or process personal data. Search queries (origin, destination, date) are not personal data. Results (prices, schedules) are publicly available commercial information.

## TLS compatibility and anti-bot systems

trvl uses the [utls](https://github.com/refraction-networking/utls) library (BSD-3, developed by the University of Colorado for censorship circumvention research) to maintain TLS compatibility with modern web servers. Many CDNs and web servers validate the TLS ClientHello fingerprint and reject connections that don't match a known browser profile. Without TLS fingerprinting, standard Go HTTP clients receive HTTP 403 responses from approximately 40% of modern web servers.

Whether TLS fingerprinting constitutes circumvention of a Technological Protection Measure (TPM) is unsettled law. DMCA Section 1201 (US) and EU Directive 2001/29/EC Article 6 protect "effective technological measures that control access to a work." The application of these provisions to TLS fingerprint validation by commercial web services has not been definitively adjudicated. Users in jurisdictions with strict TPM laws should consider this when configuring optional providers that require Chrome TLS fingerprinting.

## Privacy and data handling

trvl does not collect, store, or process personal data about individuals. Search queries (origin, destination, date) are not personal data. Results (prices, schedules) are publicly available commercial information.

Provider state stored under `~/.trvl` records which providers are enabled, the consent given (timestamp and domain), and health counters. Endpoint URLs and request templates live in the binary as reviewed source, not on disk. Session cookies obtained during preflight requests are used for the current session only and are not persisted to disk. Consent records contain a timestamp and domain name — users should be aware this constitutes metadata about their provider usage.

Legacy `~/.trvl/providers/*.json` files written by versions before 1.21.0 may still be present. They are no longer loaded or executed; they are retained so a user can roll back or migrate them by hand, and can be deleted at any time.

Diagnostic files under `~/.trvl` — the health journal and the per-provider state — record which provider failed and why. Since 1.21.0 the URLs inside those errors are replaced with a salted fingerprint before being written, so a failure can still be correlated across entries without the file holding the search itself (origin, destination, dates, party size). See issue #531.

## User responsibility

Users of trvl should:

1. **Respect the built-in rate limits** -- Do not modify the rate limiter constants to send faster requests
2. **Do not use for commercial scraping** -- trvl is designed for personal travel search, not bulk data collection
3. **Do not redistribute raw data** -- Displaying search results to yourself or an AI assistant is personal use; bulk redistribution may raise different legal questions
4. **Check local laws** -- While US case law (hiQ v. LinkedIn) is favorable, other jurisdictions may have different rules about automated access to websites
5. **Comply with any C&D requests** -- If a provider specifically asks you to stop, it is wise to comply regardless of legal standing

## Built-in vs. optional providers

trvl includes two tiers of data providers, clearly separated by how they are maintained and where legal responsibility lies.

### Built-in providers (maintained by trvl)

These providers are part of trvl's source code and are active by default, apart from the optional places APIs that need the user's own key. trvl's maintainers are responsible for keeping them working and for any legal implications of their use.

| Provider | Method | Notes |
|----------|--------|-------|
| Google Flights | batchexecute protocol (same approach as [fli](https://github.com/punitarani/fli)) | No API key required |
| Google Hotels | HTML parsing of Google Travel pages | No API key required |
| Kiwi.com | REST API | Fallback for specific flight queries |
| FlixBus | Public REST API at `global.api.flixbus.com` | No API key required |
| RegioJet | Public REST API | No API key required |
| Eurostar | Public GraphQL API | No API key required |
| Deutsche Bahn | Vendo API (widely used by OSS projects) | No API key required |
| SNCF | Public API + SNCF Open Data | No API key required |
| Transitous | Open-source MOTIS 2 transit router | Public timetable API, no key, no fares |
| DigiTransit | Finnish Transport Agency open API | CC-BY licensed |
| European Sleeper | Booking site's public JSON API (europeansleeperprod-api.azurewebsites.net, used by booking.europeansleeper.eu) | Night trains Brussels↔Amsterdam↔Berlin↔Prague, Paris↔Berlin, Brussels↔Milan |
| Snälltåget | Booking-app API (apiv2.snalltaget.se) with the site's anonymous guest token | Trains Stockholm↔Malmö↔Copenhagen↔Hamburg↔Berlin and the Stockholm↔Åre night train |
| Ferry operators | Various APIs (DFDS, Viking Line, Tallink, Stena, Eckerö, FerryHopper) | No API key required |
| Baolau | Public MCP endpoint `www.baolau.com/mcp`, `search_routes` only, asked only when a search names it | Terms: personal, non-commercial use only (read 2026-12-23); an hourly allowance of unpublished size for other clients, so trvl sends one request at a time, at most one per 3 s, and pauses 15 min after a refusal; `register_fare_alert` (takes an email address) is never called; results show "Train, bus and ferry data: Baolau" |
| (Booking.com was moved to optional providers in v0.4.0) | — | — |
| Distribusion | Partner API | Requires `DISTRIBUSION_API_KEY` |
| Open-Meteo | Weather API | CC-BY 4.0 data; the free API is for non-commercial use only ([terms](https://open-meteo.com/en/terms), read 2026-12-23) |
| Priority Pass | Public lounge pages at `www.prioritypass.com/en-GB/lounges/` (`trvl lounges`, the lounge filter) | Read one page at a time and kept for a day; the site's robots.txt leaves these pages open (read 2026-12-29), and trvl asks for none that it closes. Each answer links to its page |
| Wikivoyage | MediaWiki API | CC-BY-SA 3.0 |
| OpenStreetMap | Overpass API | ODbL licensed |
| Nominatim (OpenStreetMap) | `nominatim.openstreetmap.org` geocoding of city names | OSM data under the ODbL; usage policy ([read 2026-12-23](https://operations.osmfoundation.org/policies/nominatim/)): at most 1 request per second for the whole application (not per user), an identifying User-Agent, attribution as suits the medium, and the application must be able to switch to another service without a software update |
| sunrise-sunset.org | Sun-times API (`trvl sun`) | Free for reasonable volumes; attribution required ([terms](https://sunrise-sunset.org/api), read 2026-12-23): `trvl sun` prints "Sun times: sunrise-sunset.org" |
| CityBikes | `api.citybik.es` (`trvl bikes`) | Free; its terms ask for a clear statement of the source with a link to the project; `trvl bikes` prints a credit line and its JSON carries an `attribution` field. It states its data is not open data |
| Exchange Rate API | Open-access `v4/latest` endpoint, used for price conversion | Free; attribution required: its open-access documentation asks for the link text "Rates By Exchange Rate API" on pages that use the rates; caching allowed, redistribution not ([documentation](https://www.exchangerate-api.com/docs/free) and [terms](https://www.exchangerate-api.com/terms), read 2026-12-23) |
| Frankfurter | `api.frankfurter.app` (its legacy endpoint), used for price conversion | Free, commercial use allowed ([FAQ](https://frankfurter.dev/), read 2026-12-23); that endpoint serves European Central Bank reference rates, whose reuse terms apply to them |
| Nager.Date | Public holidays API | Its terms: private or non-profit use is free, commercial use requires sponsorship ([terms](https://nagerholidays.com/legal/termsofservice), read 2026-12-23) |
| Geoapify, OpenTripMap | Optional places APIs, used only with the user's own key | Geoapify: OpenStreetMap attribution always, Geoapify attribution on its free plan ([terms](https://www.geoapify.com/terms-and-conditions/), read 2026-12-23). OpenTripMap: its free plan is for non-commercial use ([pricing](https://dev.opentripmap.org/price), read 2026-12-23); its other terms not read |
| Ferryhopper port list | `internal/ground/ferryhopper_ports.txt`, regenerated from Ferryhopper's public MCP `get_ports` tool | Port names only, one call; Ferryhopper's guidance recommends caching ports for up to 24 hours, and permission to redistribute the list in this repository is not verified |
| Trainline station ids | [trainline-eu/stations](https://github.com/trainline-eu/stations) `stations.csv`, source of the ids in `internal/ground/trainline.go` | ODbL 1.0 ([LICENCE.txt](https://github.com/trainline-eu/stations/blob/master/LICENCE.txt)) |
| OurAirports | Airport rows in `internal/models/data/airport_coords.csv` ([data](https://ourairports.com/data/)) | Public domain |
| Uber / Bolt (ride-hail) | Deep-links only (no API call, no scraping) | trvl constructs a booking deep-link with pickup/dropoff; the user opens the app, where the real price/availability is shown. No data is fetched, no ToS engaged. |
| Ticketmaster, Foursquare, etc. | Official APIs with keys | Optional, free tier available |
| Deal feeds | RSS (Secret Flying, Fly4Free, Holiday Pirates, The Points Guy) | Public RSS syndication |

### Optional providers (user-configured, AI-assisted)

trvl includes a generic provider runtime, and the definitions it can run are **reviewed source files shipped inside the binary**. **They are not active by default.** Each must be explicitly enabled by the user, and each requires individual consent.

**Why this system exists:** Some popular travel services (Airbnb, Booking.com's frontend, Hostelworld, VRBO, etc.) do not offer free public APIs. Their websites use internal APIs that could technically be accessed programmatically, but their Terms of Service may restrict automated access. Rather than including service-specific scraping code in trvl's core (which would make trvl's maintainers responsible for potential ToS violations), trvl keeps these as separate, individually-consented definitions that a user opts into one at a time.

**How it works:**

1. The user enables a shipped definition with `trvl providers enable <id>`
2. trvl asks the user **directly** (bypassing any AI assistant) to confirm they accept responsibility for compliance with the target service's Terms of Service
3. The consent and enabled state are recorded locally under `~/.trvl`
4. Future searches include results from enabled providers

**This changed in 1.21.0.** Previously an AI assistant generated a provider configuration and trvl wrote it to `~/.trvl/providers/<id>.json`, from where it was loaded and executed. That made a JSON file on disk into executable request-building instructions, so anything able to write that directory could direct trvl's HTTP client — see the trust-boundary discussion in issue #538. Provider definitions are now source code: they arrive by reviewed change or in a user-maintained fork, and files under `~/.trvl/providers` are left in place for rollback but are **never loaded**. trvl warns once when it finds them.

**Reliability:** Shipped definitions are reviewed before release, but they depend on services trvl does not control. API endpoints, authentication tokens, and response formats change when those services update their websites, and a definition can stop working between releases.

**What to do if a provider stops working:**

1. Check `trvl providers status` for the recorded failure reason
2. Check the reference open-source project (listed in the provider catalog) for updated API details
3. Use `trvl providers status` to see error details
4. Some services may actively block automated access — in that case, the provider may not be configurable

**What trvl provides for optional providers:**

- A general-purpose HTTP client (like curl or Postman) with configurable JSON field mapping
- Template files targeting `example.com` that document common API patterns
- A provider catalog listing available services and pointers to open-source reference projects
- Rate limiting, session management, and modern TLS compatibility

**What trvl does NOT provide:**

- No service-specific scraping code for any optional provider
- No pre-configured provider settings (all generated by the AI at the user's request)
- No guarantee that any optional provider will work or continue working

### User responsibility for optional providers

When a user configures an optional provider, the user is solely responsible for:

1. **Terms of Service compliance** -- The user should review the target service's ToS before enabling the provider. Some services explicitly restrict automated access.
2. **Consent** -- The user explicitly approves every provider via a direct confirmation prompt (not through the AI).
3. **Rate limiting** -- All configurations include rate limits. Users should not increase them.
4. **Data handling** -- Users are responsible for how they use data from configured providers.
5. **Local laws** -- Users should verify that automated API access is lawful in their jurisdiction.

## Disclaimer

This document is an informational analysis, not legal advice. If you have specific legal concerns about using trvl, consult a qualified attorney in your jurisdiction.
