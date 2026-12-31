# trvl — Providers & Internals

> Moved out of the README. Travel-hack detectors, the full flight/ground provider rosters, and how trvl talks to each source.

## Reviewed optional provider definitions

Provider definitions are reviewed JSON under `internal/providers/definitions` and
embedded in the binary. `trvl providers list` shows what the installed binary ships;
`trvl providers enable <id>` records consent and enables one. Runtime files can store
enabled state and health, but cannot replace endpoints, headers, authentication,
request templates, or response mappings. Older `~/.trvl/providers/*.json` files are
preserved for rollback or manual migration and are not executed. Additions therefore
arrive through a pull request, or through a user-maintained fork.

The first shipped definition is `openstreetmap-hotels`, a keyless Overpass/OpenStreetMap
accommodation-discovery source. It returns map candidates, not bookable room prices, and
is disabled until the user explicitly enables it.

`airbnb` fetches Airbnb's public search page with no key and reads the listing data the
page embeds. It is off by default because Airbnb's robots.txt disallows automated search;
`trvl providers enable airbnb` turns it on and records that you accept responsibility for
Airbnb's terms. You don't have to find that command: the first hotel search asks once.
In a terminal, `trvl hotels` shows the notice and asks `[y/N]`; a yes applies to that same
search. Through MCP, a client that supports elicitation shows the same question to you,
not to the assistant; other clients get a note telling the assistant to ask you and name
the command. A script or piped run is never prompted and only prints a one-line hint. Your
answer is remembered, and `trvl providers disable airbnb` counts as a no. It searches the place's map area from OpenStreetMap's geocoder, never
smaller than ±0.15° around the centre and never more than ±1°, clipped at the poles and
the date line. It reads a second results page when Airbnb lists one and the caller has
not asked for a single page, provided at least 6 seconds of the search budget remain. It
reports nightly prices (Airbnb shows a stay total, or from 28 nights a monthly rate, spread here as rent × 12 ÷ 365). Listing descriptions
are fetched only within the same 0.5 requests-per-second limit. Being off by default, it is
not counted among the keyless providers in the README badge.

Any provider that takes a map box (`${ne_lat}` and friends) now gets the geocoded place
extent rather than a fixed box around the centre, capped at about 1° each way.

## Hotel Sources

A default hotel search needs no key or setup and draws on 13 sources: Google Hotels first,
then Trivago, Booking.com (with your browser session), Agoda, HomeToGo, and the mid-term rental
sites Anyplace, Uniplaces, Wunderflats, HousingAnywhere, Landing, Spotahome, Flatio and
Blueground. Airbnb joins once you run `trvl providers enable airbnb` (see above). With
`SERPAPI_KEY` set, `trvl serpapi` and the room-detail lookups can add detail-verified
prices; a plain search still shows discovery prices.

## Travel Hack Detectors

`detect_travel_hacks` and `trvl hacks` run 36 detectors in parallel. Each one is independent and has a 20-second timeout:

| Detector | What it finds |
|----------|--------------|
| **throwaway** | Book a longer itinerary and skip the final leg (when the add-on is free) |
| **hidden_city** | Fly to a hub when a connecting flight through your real destination is cheaper |
| **positioning** | Fly from a nearby airport to unlock lower fares |
| **split** | Split one ticket into two one-ways across different airlines |
| **night_transport** | Take an overnight train/ferry to save a hotel night |
| **stopover** | Add a free multi-day stopover (Finnair/Icelandair/TAP/Turkish/Qatar/Emirates/Singapore/Etihad) |
| **date_flex** | Fly a day earlier or later for significant savings |
| **open_jaw** | Fly into one city and out of another |
| **ferry_positioning** | Take a ferry to a hub with cheaper flights (e.g. HEL→TLL ferry + TLL flight) |
| **multi_stop** | Break the journey into two cheaper segments |
| **currency_arbitrage** | Book in the destination currency to avoid dynamic pricing |
| **calendar_conflict** | Flag public holidays or peak seasons on your travel dates |
| **tuesday_booking** | Identify cheaper booking windows (off-peak weekdays) |
| **low_cost_carrier** | Find low-cost carrier alternatives not shown in aggregators |
| **multimodal_skip_flight** | Replace a short flight with a train or bus leg |
| **multimodal_positioning** | Ground transport to a hub + cheaper flight (train/ferry/bus) |
| **multimodal_open_jaw_ground** | Mix ground and air for open-jaw itineraries |
| **multimodal_return_split** | Different modes for outbound vs. return leg |
| **advance_purchase** | Identify routes where booking 14-21+ days ahead drops the fare significantly |
| **group_split** | Split a group across separate bookings for lower per-person fares |
| **rail_fly_arbitrage** | Train to a hub + flight cheaper than direct flight |
| **fare_breakpoint** | Move date by 1-2 days to cross a fare-class boundary |
| **destination_airport** | Fly to a secondary airport in the same city |
| **throwaway_ground** | Book a throwaway ground leg to unlock a cheaper bundle |
| **eurostar_return** | Eurostar return tickets cheaper than two one-ways |
| **cross_border_rail** | Cross-border rail cheaper than domestic + domestic |
| **ferry_cabin** | Overnight ferry with cabin saves a hotel night |
| **eu261** | Long connection triggers EU261 compensation rights |
| **self_transfer** | Build your own connection via two separate tickets |
| **regional_pass** | Day/week rail pass cheaper than point-to-point tickets |
| **departure_tax** | Avoid high departure taxes by originating from a different country |
| **rail_competition** | Competitive rail route cheaper than flying |
| **back_to_back** | Two overlapping round-trips cheaper than flexible one-ways |
| **mileage_run** | Cheap fare earns disproportionate frequent-flyer miles |
| **day_use** | Day-use hotel for long layovers instead of a full night |
| **error_fare** | Flag abnormally cheap fares (potential error fares or flash sales) |

## Flight Providers

trvl ships with **Google Flights** (read from its public results page) on the default code path, augmented by **Kiwi** (virtual-interlining merge) and **Skiplagged** (hidden-city) for compatible one-way searches. Several additional providers are available as opt-ins for specific use cases — **AFKLM Flying Blue** for award scans, plus the low-cost carriers **Ryanair**, **Wizz Air**, **Transavia**, **easyJet**, **Vueling**, and **Norwegian** via `--provider`:

| Provider | Protocol | Strength | Activation | Auth |
|----------|----------|----------|------------|------|
| **Google Flights** | public results page | Broadest coverage; one page every 25 seconds, and Google sometimes refuses (see below) | default | None |
| **Kiwi** | REST | Virtual-interlining + self-connect candidates | default (one-way merge) | None |
| **AFKLM Flying Blue** | Offers API v3 + Award API | Cash + miles cabin search on KL/AF metal; native round-trip fares (both legs, one ticket) | `--provider afklm` (cash) / `--award` (miles), both opt-in | API credential (cash) / Flying Blue session cookie (award). `AFKLM_KEY` env only on the default merge; Keychain and 1Password (`AFKLM_OP_REF`) under `--provider afklm` only — see [#507](https://github.com/MikkoParkkola/trvl/issues/507) |
| **Skiplagged** | Streamable HTTP MCP (`@skiplagged/mcp` v0.0.4, protocol 2025-06-18) | Genre-defining hidden-city + virtual-interlining defaults | default (one-way merge) / `--provider skiplagged` for solo | None |
| **Ryanair** | Public API | Largest European low-cost network | `--provider ryanair` | None |
| **Wizz Air** | Public API | Central/Eastern European low-cost routes | `--provider wizzair` | None |
| **Transavia** | Official API | KLM-group low-cost (NL/FR bases) | `--provider transavia`, opt-in | `TRANSAVIA_API_KEY` (free developer key) |
| **easyJet** | Availability API | Western European low-cost | `--provider easyjet`, opt-in (`EASYJET_API_BASE`) | None (public path is Akamai bot-defended) |
| **Vueling** | Availability API | Spanish/European low-cost | `--provider vueling`, opt-in (`VUELING_API_BASE`) | None (public path is Akamai bot-defended) |
| **Norwegian** | Availability API | Scandinavian low-cost | `--provider norwegian`, opt-in (`NORWEGIAN_API_BASE`) | None (public path is Cloudflare bot-defended) |

The default flight search merges results from Google Flights, Kiwi, and Skiplagged into a single sorted list, so plain `trvl flights HEL BCN 2027-07-01` already includes hidden-city / virtual-interlining options. Use `--provider skiplagged` to query Skiplagged on its own when you want to cross-validate or see only the hidden-city candidates.

Skiplagged often needs more than 8 seconds. Once another source has a price, the terminal table and the MCP flight tool wait 5 seconds for it and then show the other prices first: the terminal adds cheaper Skiplagged fares when they arrive, and the MCP reply says to ask again with `provider=skiplagged`, which reads the answer to the same request.

Google sometimes turns away automated flight searches (status 9 or 13, HTTP 403, or its bot check) while it still answers a person's browser and trvl's Google Hotels requests. When it does, the Google Flights status reads `blocked`, trvl pauses Google Flights for up to 15 minutes on that machine (other trvl processes on it included), and any fares come from the other sources that serve the search and answer. Google Hotels is not paused by a flights refusal. To avoid refusals, trvl sends at most one Google Flights results page every 25 seconds, across all trvl processes of one user: a later search waits up to 25 seconds for its turn, and one that cannot wait that long is `skipped` with the reason and `retry_after`. The next Google Flights call after the pause asks again, so results come back without a new release when Google answers again.

trvl never signs in, books or pays on an airline's site, and makes no automated use of united.com. It reads fares from the sources above and hands the traveller a link to book themselves. The nightly live check `TestUnitedCanaryProbe` runs one New York (EWR)–San Francisco search and fails if no itinerary includes a United flight.

```bash
# Default (Google Flights + Kiwi + Skiplagged merge):
trvl flights HEL BCN 2027-07-01

# Skiplagged hidden-city / virtual-interlining only:
trvl flights HEL BCN 2027-07-01 --provider skiplagged

# AFKLM Flying Blue award availability:
trvl flights AMS NRT 2027-09-15 --award

# AFKLM cash fares only, with native round-trip tickets (both legs, one fare):
trvl flights AMS BCN 2027-07-01 --return 2027-07-08 --provider afklm

# A single low-cost carrier only (Ryanair, Wizz Air, Transavia, easyJet, Vueling, or Norwegian).
# Low-cost carriers have no discounted return fare, so a --return request is
# composed honestly as two one-way tickets (both legs, booked separately):
trvl flights STN DUB 2027-07-01 --return 2027-07-08 --provider ryanair
```

## Ground Transport Providers

trvl searches 22 ground transport providers in parallel, covering most of Europe. Airport transfers add taxi estimates and rental cars add optional Skyscanner Car Hire, so trvl exposes 24 transport providers overall:

| Provider | Protocol | Coverage | Starting price | Auth |
|----------|----------|----------|----------------|------|
| **Eurostar** | GraphQL | London ↔ Paris/Brussels/Amsterdam/Cologne | GBP 39+ | Browser cookies (Datadome) |
| **Deutsche Bahn** | REST (Vendo) | All European rail connections | EUR 37+ | None |
| **ÖBB** | REST (shop + HAFAS) | Austrian Railjet + cross-border (AT/DE/HU/IT/CH), plus Swiss domestic fares for 32 stations | EUR 38+ | None |
| **VR (via Digitransit)** | GraphQL | Finnish rail network | EUR 14+ | Public API key (embedded) |
| **NS** | REST | Dutch rail network | EUR 5+ | Public subscription key (embedded) |
| **Renfe** | REST price calendar | Spanish AVE high-speed + regional; one estimated day-minimum fare per date, no train times | EUR 32+ | None |
| **Trenitalia** | REST/BFF JSON | Italian high-speed + regional rail (Frecciarossa, Frecciargento, Intercity) | EUR 19+ | None |
| **Italo (NTV)** | REST/BFF JSON | Italian high-speed rail (AGV/EVO; Milano/Torino/Venezia ↔ Roma/Napoli ↔ Salerno) | EUR 20+ | None (anonymous session token) |
| **Trainline** | REST | Aggregated: SNCF, DB, Eurostar, Trenitalia, … | Varies | None by default; optional browser/curl fallback |
| **European Sleeper** | REST (booking site JSON API) | Night trains Brussels ↔ Amsterdam ↔ Berlin ↔ Prague, Paris ↔ Berlin, Brussels ↔ Milan | EUR 59.99+ (seat, live per departure) | None |
| **Snälltåget** | Booking app API (`apiv2.snalltaget.se`) | Stockholm ↔ Malmö ↔ Copenhagen ↔ Hamburg ↔ Berlin, Stockholm ↔ Åre night train; live per-departure fares in SEK | SEK 499+ | Anonymous guest token (auto) |
| **FlixBus** | REST | Buses in 40+ countries, also the US, Brazil and Australia (measured 2026-12-22) | EUR 5+ | None |
| **RegioJet** | REST | CZ/SK/AT/HU/DE/PL buses + trains | EUR 5+ | None |
| **Transitous** | MOTIS2 REST | Open [transit timetables](https://transitous.org/sources/), no fares: any city pair its data reaches (schedule-based fallback) | — | None |
| **Swiss transport** | transport.opendata.ch REST | Swiss timetables (SBB, BLS, RhB, MGB, PostBus); fares come from ÖBB rows for the same train | — | None |
| **Tallink** | Booking SPA API | Baltic Sea ferries (Helsinki, Tallinn, Stockholm, Riga) — future dates | EUR 16+ | Session cookie (auto) |
| **Viking Line** | Reference schedule | Baltic Sea ferries (Helsinki, Tallinn, Stockholm, Turku) | EUR 22+ | None |
| **Eckerö Line** | Magento AJAX API | Helsinki ↔ Tallinn (M/S Finlandia) | EUR 19+ | None |
| **Stena Line** | Reference schedule | North Sea + Baltic (Gothenburg, Kiel, Karlskrona, Gdynia, …) | EUR 25+ | None |
| **Finnlines** | GraphQL (AppSync) | Helsinki ↔ Travemünde, Naantali ↔ Kapellskär, Malmö ↔ Świnoujście | EUR 27+ | Public API key (embedded) |
| **DFDS** | REST API | North Sea + Baltic (Kiel, Amsterdam, Newcastle, Copenhagen, …) | EUR 49+ | None |
| **Ferryhopper** | REST API | Mediterranean ferries (Greece, Italy, Spain, Croatia, …) | EUR 10+ | None |

**Baolau** (MCP endpoint, trains, buses and ferries in Japan, China, Vietnam, Thailand, Laos, Malaysia, Cambodia and Myanmar; currency per fare, no key) runs only when a search names it (`--provider baolau`) and is not counted above. Its prices come from its last check of the operator, so they show as estimates with the check date, and a check older than 30 days shows as a schedule only.

Two providers (NS, Digitransit/VR) use public API keys that are embedded in the binary — no signup or personal key is required from the user.


## How It Works

Google's travel frontend uses an internal gRPC-over-HTTP protocol called **batchexecute**. `trvl` speaks this protocol natively:

1. **Chrome TLS fingerprint** — [utls](https://github.com/refraction-networking/utls) impersonates Chrome's exact TLS ClientHello
2. **Flights** — `FlightsFrontendService/GetShoppingResults` with encoded filter arrays
3. **Hotels** — `TravelFrontendUi` embedded JSON parsing from `AF_initDataCallback` blocks
4. **Hotel prices** — `TravelFrontendUi/data/batchexecute` with rpcid `yY52ce`
5. **Explore** — `GetExploreDestinations` for destination discovery
6. **Destination info** — Country facts from a table inside trvl (made from Wikidata), and four free sources asked at the same time: Open-Meteo (weather), Nager.Date (holidays), the US State Department's travel advisories (level 1 to 4) and ExchangeRate-API
7. **Buses** — FlixBus public API (`global.api.flixbus.com`) with city autocomplete + search
8. **Trains (RegioJet)** — RegioJet public API (`brn-ybus-pubapi.sa.cz`) with route search + pricing
9. **Trains (Eurostar)** — `site-api.eurostar.com/gateway` GraphQL for London↔Paris/Brussels/Amsterdam/Cologne
10. **Trains (Deutsche Bahn)** — DB Vendo API (`int.bahn.de/web/api`) for all European rail connections
11. **Trains (ÖBB)** — Austrian Federal Railways via shop/HAFAS APIs; live Railjet fares (EUR 38+)
12. **Trains (NS)** — NS Dutch Railways public API (`gateway.apiportal.ns.nl`) with embedded subscription key
13. **Trains (VR)** — Finnish Railways via Digitransit GraphQL API (`api.digitransit.fi`); fixed fares from Matka.fi
14. **Trains (SNCF)** — not queried since December 2026: SNCF Connect retired the calendar and search endpoints trvl used, and its remaining search sits behind DataDome bot protection, which refuses automated clients. A French pair reports SNCF as `disabled` with reason `blocked`; Trainline, DB and Transitous still cover French trains
15. **Trains (Trainline)** — Trainline aggregated rail API across major European operators; optional browser/curl fallback for protected sessions
16. **Transit (Transitous)** — `api.transitous.org` MOTIS2 API for transit routing wherever its open data reaches
17. **Trains (Renfe)** — Spanish AVE high-speed and regional rail via the REST price calendar; one estimated day-minimum fare per date, without train times
18. **Rate limiting** — per-provider token buckets (10 req/s FlixBus/RegioJet; 1 req/2s DB; 1 req/6s Transitous; 1 req/20s Eurostar) with exponential backoff on 429/5xx

Most providers use pure HTTP/JSON APIs. Optional browser/curl-assisted fallbacks exist only for protected providers that sometimes require live cookies or verification (currently Trainline); the default path stays API-first.
