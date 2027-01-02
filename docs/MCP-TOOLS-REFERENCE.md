# trvl — MCP Tools & Filters Reference

> Moved out of the README to keep it readable. The smart `travel` router and its 66 legacy-compatible capabilities, the search-filter matrices, and the MCP protocol feature set.

Dates in the compact examples are illustrative; use future dates for live provider calls.

## MCP Tool + Callable Capabilities

| Tool | What it does | Example |
|------|-------------|---------|
| **travel** | Smart MCP router for natural or structured requests; forwards to the right callable capability | "find hotels in Tokyo" / `intent=search_flights` |
| **search_flights** | Search flights on a specific date | HEL -> NRT, 2026-06-15, business class, nonstop |
| **search_dates** | Find cheapest day to fly across a date range | HEL -> BCN, June-August 2026 |
| **search_accommodations** | Traveller-first room/apartment search; verifies matched offers before ranking | Paris, Jul 1-5, apartment with kitchen, refundable |
| **search_hotels** | Discover hotel candidates in any city; prices are lead-in until verified | Tokyo, June 15-18, 4+ stars |
| **search_hotels_with_details** | Search hotels and verify top picks with rooms, rates, cancellation, board, fees, and amenities | Paris, Jul 1-5, top 3 detailed |
| **hotel_prices** | Compare exposed Google booking-provider prices for a hotel with a Google hotel id (other sources' ids are refused; use hotel_rooms with hotel_name); optional `location` (hotel name or city) lets the search-page fallback run; use room/detail totals for final booking decisions |
| **hotel_reviews** | Get reviews for a specific hotel | Top reviews, sorted by rating or recency |
| **hotel_rooms** | Fetch room-level availability, board, and cancellation details | Hotel place ID, Jul 1-5 |
| **destination_info** | Travel intelligence for any city | Tokyo: weather, safety, holidays, currency |
| **calculate_trip_cost** | Estimate total trip cost (flights + hotel) | HEL -> BCN, Jul 1-8, 2 guests |
| **weekend_getaway** | Find cheap weekend destinations | From HEL in July, budget EUR 500 |
| **suggest_dates** | Smart date suggestions around a target date | HEL -> BCN around Jul 15, +/- 7 days |
| **optimize_booking** | Cheapest way to make one trip: dates, nearby airports, trains, bags and transfers counted together | HEL -> BCN, Jul 10-17, +/- 3 days |
| **optimize_multi_city** | Find cheapest routing for multi-city trips | HEL -> BCN, ROM, PAR -> HEL |
| **nearby_places** | Find points of interest near a location | Restaurants, attractions near hotel |
| **travel_guide** | Wikivoyage travel guide for a city | Neighbourhoods, getting around, safety |
| **local_events** | Find events during your trip dates | Concerts, festivals, exhibitions |
| **search_ground** | Search buses, trains and ferries (22 providers, API-first with optional browser fallbacks) | Prague -> Vienna, May 3rd, trains only |
| **search_airport_transfers** | Door-to-door comparison card: every mode (transit, airport express, taxi, ride-hail) with time, price, pros/cons, grounded steps, and cheapest/fastest/best-value labels | CDG -> Hotel Lutetia Paris, after 14:30 |
| **plan_journey** | Leave-By Scheduler: when to leave home to reach the gate comfortably (check-in + security buffer, conservative, never optimistic). Pass `origin` to auto-stitch the home→airport leg; `as_ics` returns a calendar event with a leave-home alarm | "when do I leave for my 09:40 HEL flight?" |
| **search_cars** | Search rental cars with provider statuses when optional credentials are missing | HEL, Jul 1-4, compact |
| **search_restaurants** | List restaurants near a place, nearest first (OpenStreetMap) | Barcelona, italian cuisine |
| **search_deals** | Priced travel offers from Fly4Free and Holiday Pirates | Deals from HEL under EUR 400 |
| **plan_trip** | Plan a complete trip — flights + hotel in one parallel search | AMS→PRG, Jun 15–18, EUR |
| **search_route** | Multi-modal routing combining flights, trains, buses and ferries | Helsinki → Dubrovnik, arrive by 2026-04-10 |
| **get_weather** | Get a weather forecast for any city (Open-Meteo, up to 14 days). Pass `city` or its alias `location`, plus optional `from_date` and `to_date` | Prague, weekend forecast |
| **get_preferences** | Read user travel preferences (FF status, bag rules, seat preferences) | — |
| **provider_health** | Diagnose configured providers with success rate, freshness, result counts, error class, circuit state, next retry, and fix hints | "why is Booking.com failing?" |
| **detect_travel_hacks** | Run 36 parallel detectors for flight and ground savings opportunities | HEL → AMS, Apr 13, carry-on only |
| **detect_accommodation_hacks** | Find hotel split savings (e.g. 2-city stay cheaper than 1 hotel) | Prague, Jun 15-22 |
| **search_natural** | Natural language search using keyword heuristics — dispatches to the right tool automatically | "cheapest weekend in July from Helsinki" |
| **find_trip_window** | Find optimal travel windows by intersecting price calendars with your busy intervals (pass from your calendar tool) | "best week for Prague, May-Aug" |
| **search_lounges** | Lounges Priority Pass lists at an airport, with terminal, opening hours, source and time read | HEL lounges with a Priority Pass |
| **check_visa** | Check visa and entry requirements for a passport→destination country pair | FI passport → TH |
| **calculate_points_value** | Compare cash price vs points required for a redemption | EUR 450 vs 20k Finnair Plus points |
| **search_awards** | Rank award-seat sweet spots across points balances and transfer partners | VS seat + MR/UR/Bilt balances |
| **list_trips** | List saved trips from ~/.trvl/trips.json | — |
| **get_trip** | Get details of a saved trip | Trip ID |
| **create_trip** | Create a new trip record | "Helsinki court + Prague + Amsterdam" |
| **add_trip_leg** | Add a flight, hotel, or ground leg to a saved trip | Trip ID, type, details |
| **mark_trip_booked** | Mark a trip leg as booked | Trip ID, leg index |
| **trip_workspace** | Import confirmations, export workspaces, save booking candidates, run itinerary checks, and get fare intelligence | `action=import_reservation` / `action=booking_ready` |
| **get_baggage_rules** | Look up carry-on and checked baggage allowances for airlines | AY carry-on + checked bag rules |
| **build_profile** | Build a traveller profile from booking history (email parsing + LLM) | Scans emails for past bookings |
| **add_booking** | Add a booking to the traveller profile | Flight, hotel, ground, or ride |
| **interview_trip** | Generate pre-search interview questions based on profile knowledge | Skip questions the profile already answers |

## Search Filters

### Flight Filters (`search_flights`)

| Filter | Parameter | Notes |
|--------|-----------|-------|
| Cabin class | `cabin_class` | `economy`, `premium_economy`, `business`, `first` |
| Max stops | `max_stops` | `nonstop`, `one_stop`, `two_plus`, or `any` |
| Alliance | `alliances` | `STAR_ALLIANCE`, `ONEWORLD`, `SKYTEAM` — server-side |
| Departure time window | `depart_after` / `depart_before` | `HH:MM` format — server-side |
| Lower emissions | `less_emissions` | Only flights with below-average CO2 — server-side |
| Carry-on bags | `carry_on_bags` | Require N carry-on bags included — server-side price recalculation |
| Checked bags | `checked_bags` | **Hidden Google feature** — require N checked bags included, server-side. Google's own UI only exposes carry-on; trvl also wires the checked-bag slot in the same filter array. |
| Require checked bag | `require_checked_bag` | Client-side post-filter: keeps only flights known to include ≥1 free checked bag, as the fare states it or else by the confirmed rules of every airline on the trip |
| Max price | `max_price` | Integer, whole units of the ranking currency (`currency`; when not given, your display currency, EUR by default); each fare is converted first, and a fare that cannot be converted is listed apart |
| Max duration | `max_duration` | Minutes — server-side |
| Exclude basic economy | `exclude_basic` | Drops BE fares — server-side |
| Sort | `sort_by` | `cheapest`, `duration`, `departure`, `arrival` |
| Airlines | `airlines` | Comma-separated IATA codes (e.g. `AY,LH`) |

### Accommodation Filters (`search_accommodations`, `search_hotels`)

| Filter | Parameter | Notes |
|--------|-----------|-------|
| Free cancellation | `free_cancellation` | `?fc=1` server-side Google Hotels param |
| Property type | `property_type` | `hotel`, `apartment`, `hostel`, `resort`, `bnb`, `villa` — server-side `?ptype=N` |
| Brand / chain | `brand` | Case-insensitive substring match (e.g. `hilton`, `marriott`) — client-side |
| Star rating | `stars` | Minimum 1-5 — server-side `?class=N` |
| Guest rating | `min_rating` | e.g. `4.0` — server-side `?rating=N` and client-side guard |
| Distance from center | `max_distance` | Kilometres, default 25 (`0` = no limit). A tighter cap is also sent to Google as `?lrad=N` (metres), and Google then withholds farther hotels, so `farther_omitted` counts only what trvl removed (the summary says so); at 25 km or wider trvl filters and counts every farther hotel. Hotels left out are counted in `farther_omitted` and the summary; hotels without coordinates stay |
| Amenities | `amenities` | Comma-separated required amenities — client-side |
| Price range | `min_price` / `max_price` | Per night — server-side `?min_price` / `?max_price` and client-side guard |
| Sort | `sort` | `price`, `rating`, `distance`, `stars` |

`search_hotels` and `search_hotels_with_details` list nightly prices for stays shorter than a calendar month. Monthly rentals (Uniplaces, Wunderflats, Spotahome, Blueground, HousingAnywhere, Landing, and Flatio) are then left out and counted in `monthly_omitted` and in the summary.

For a stay of a calendar month or more (Jan 31 to Feb 28 counts), the two tools also list monthly rentals whose own minimum stay fits. `price` stays the monthly rent with `price_basis: "monthly"`. `monthly_billing` says how a part-month is charged: `prorated_daily` for Wunderflats, Blueground and Landing; `per_listing` for HousingAnywhere, Uniplaces and Spotahome, whose listings pick daily, fortnightly or whole-month billing; `not_stated` for Flatio. `nightly_equivalent` (rent x 12 / 365) appears only for `prorated_daily`. A Spotahome figure is the first month's rent (`price_warnings: first_month_rent`), and a listing with no published minimum stay carries `min_stay_unknown`. The per-night price filter and the cheapest sort compare a monthly rental by its rent spread over the stay, and the summary's cheapest-per-night line never names one. Trip costs, watches and the other searches that multiply a price by nights never receive monthly rentals.

`search_accommodations` searches monthly rentals for any stay, labelled the same way, but it shows only its top candidates (5 by default, at most 8), so they may not appear in its reply. A quote worth less than one unit of the requested currency (EUR 1 in a EUR search) counts as no price.

### Ground Transport Filters (`search_ground`)

| Filter | Parameter | Notes |
|--------|-----------|-------|
| Mode | `type` | `bus`, `train`, `ferry` — client-side |
| Max price | `max_price` | Currency units — client-side |
| Provider | `provider` | Restrict to one provider (e.g. `flixbus`, `db`, `regiojet`) |

A misspelled `provider` is a tool error (`isError`) that lists the valid names.

### Ground Transport Results (`search_ground`)

trvl sizes the result itself; there is no limit argument.

- **Cap.** At most 20 routes per direction (outbound and inbound on a round trip), in ranking order: live fares first, then estimates, then routes without a fare. If the whole result would still pass 50 KB, the lowest-ranked rows of the longest direction go first until it fits, and the summary says the 50 KB budget trimmed it.
- **Counts.** `count` is the number of routes returned; `total_count` is the number found. When rows were left out, the summary says so, for example `Showing 20 of 53 routes; narrow with type, provider or max_price.` (per direction on a round trip).
- **Round trips.** The text summary puts an `Outbound:` header before the outbound rows and an `Inbound:` header before the inbound rows.
- **Price labels.** Each route and each price source carries `price_provenance`: `live`, `estimated` or `unavailable`. In the text summary a live fare is unmarked (`EUR 25.00`), an estimate reads `~€22 (est.)`, and a route without a fare reads `price unavailable`. `search_airport_transfers` uses the same labels, so taxi fares read as estimates.
- **Fields left out of each route** because they repeat it: a `sources` array with one entry, a single leg with the route's own type, provider, stops and times, a leg stop's `city` when the route or the previous leg already names it, and the confidence `rated` and `freshness` fields (`label`, `score`, `basis` and `signals` stay). Routes without legs omit `legs`.

### Result Size (every list tool)

Every tool that returns a list keeps its whole `tools/call` result under 50 KB. trvl picks the size itself; there is no limit argument. A reply that fits is unchanged: a summary text block, a JSON text block that repeats `structuredContent` (as the MCP spec recommends for clients that only read text), and `structuredContent`.

When the tool's own reply would reach 48,000 bytes (2 KB under the 50 KB cap, leaving room for the resource link and the `travel` router's envelope), trvl first replaces the repeated JSON text block with a one-line pointer to `structuredContent`, and sends the summary to both the user and the assistant. That step keeps every row and roughly doubles how many fit. Clients that read only text then get the summary, which names the lead rows, not every row. If the reply still reaches 48,000 bytes, trvl leaves out the fewest lowest-ranked rows that make it fit. `count` is the rows in this response, and the summary says `Showing 19 of 120 hotels; narrow with ...`. `budget_omitted` counts the rows left out on every list tool except `search_ground`, which reports the cut through `count` and `total_count` as described above. The summary still describes everything found (`Found 120 hotels`, the cheapest, the highest rated, failed detail lookups). Fields computed from rows, such as readiness, verified rates, match counts and comparison labels, describe the rows in the reply. Where the cut starts, by tool:

| Tool | What goes first | Always kept |
|---|---|---|
| `search_hotels` | hotels from the end of the `sort` order | the lead-in hotel and the highest rated, both named in the summary |
| `search_flights` | flights from the end of the `sort_by` order | the cheapest flight and the cheapest nonstop |
| `search_hotels_with_details` | the priciest room per night of the hotel listing the most rooms, then hotels from the end; `rooms_omitted` counts each hotel's cut rooms, and `room_types`, `accommodation_offers` and `verified_rate` are rebuilt from the rooms kept | one hotel with one room |
| `search_accommodations` | rejected offers, then matched offers from the end, then the evidence rows that repeat `provider_statuses` or a candidate's `detail_errors` | the best matched offer and the candidates |
| `hotel_rooms` | the priciest room per night, with every price put on one basis (nightly, or the stay total divided by the nights) and in one currency; `booking_readiness` is judged on the rooms kept | the cheapest room, named in the summary |
| `search_airport_transfers` | routes from the end; `exact_matches`, `city_matches` and the comparison card cover the routes listed | the cheapest and the fastest route |
| `hotel_reviews` | reviews from the end | the first review |
| `search_ground` | as described above | one route |

`search_accommodations` sends evidence only for the offers in its reply. If a reply is still over 50 KB once only the rows above are left, the tool returns an error that names the 50 KB limit, never an oversized result.

### Rental Car Filters (`search_cars`)

| Filter | Parameter | Notes |
|--------|-----------|-------|
| Dropoff location | `dropoff_location` | Defaults to `pickup_location` |
| Pickup/dropoff time | `pickup_time` / `dropoff_time` | Local `HH:MM`, default `10:00` |
| Traveller count | `passengers` | Defaults from profile companions + user where available |
| Driver age | `driver_age` | Default 30 |
| Vehicle class | `vehicle_class` | `economy`, `compact`, `SUV`, `van`, etc. |
| Max price | `max_price` | Total rental price filter |
| Provider | `provider` | `skyscanner` when `SKYSCANNER_API_KEY` is configured; otherwise a typed setup status is returned |

> **Unique feature:** The `checked_bags` filter on `search_flights` directly sets the checked-bags slot in Google's internal `batchexecute` filter array — the same wire position as carry-on bags. Google's own Flights UI only exposes the carry-on filter; the checked-bag slot works server-side but is undocumented and not surfaced in the UI. trvl is the only client that exposes it.

### MCP Protocol Features (2026-07-28 and 2025-11-25)

| Feature | Details |
|---------|---------|
| **Structured content** | Typed JSON (`structuredContent`) alongside human-readable summaries |
| **Content annotations** | `audience: ["user"]` for summaries, `audience: ["assistant"]` for data |
| **Output schemas** | Full JSON Schema validation for the `travel` smart router and all 66 legacy-compatible capability tool responses |
| **Prompts** | `plan-trip`, `find-cheapest-dates`, `compare-hotels`, `where-should-i-go`, `packing-list`, `setup_profile`, `setup_providers` |
| **Resources** | Airport codes (50 major hubs), flight/hotel usage guides, price-watch subscriptions |
| **Tool description orchestration** | `find_trip_window` instructs the LLM to fetch calendar data first, then pass busy intervals in — works on every MCP client. See [MCP-ORCHESTRATION.md](MCP-ORCHESTRATION.md) |
| **Progress notifications** | Long-running searches stream progress tokens to the client |
| **Resource subscriptions** | 2026 clients opt in with `subscriptions/listen`. 2025 clients still use `resources/subscribe`. Price-watch resources notify subscribers on price changes |
| **Price-drop events** | 2026 clients that declare `io.modelcontextprotocol/events` (Beta) can `events/list` and `events/poll` the `price_drop` event. Poll only, no public URL; a drop appears once a watch check has recorded it |
| **Progressive disclosure** | Suggestions for follow-up searches in every response |
| **Booking links** | Direct Google Flights/Hotels links in results |
