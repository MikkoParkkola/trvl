# trvl Claude Code Plugin

This plugin bundles trvl as a Claude Code travel companion: MCP registration,
three travel skills, a `/trvl` command router, and a `trip-coordinator` agent
for complex itineraries.

## Install From Local Path

From a local clone of this repository (run from the repo root):

```bash
claude plugin validate ./plugin
claude plugin marketplace add ./plugin --scope user
claude plugin install trvl --scope user
```

The plugin starts the MCP server with `npx trvl-mcp@<version>`, pinned to the
plugin's release, so it needs Node.js (with npx) and npm's install scripts
enabled, which is npm's default. The first
start downloads the matching trvl binary (about 40 MB) from GitHub releases and
checks it against the release checksums. On a slow connection that first start
can exceed Claude Code's 30-second MCP startup limit; if it does, start Claude
Code once with `MCP_TIMEOUT=120000`.

## Privacy

A search sends the route, dates, and traveller count to the travel sites you are searching. A released build also sends one anonymous heartbeat per day. Switch that off with `TRVL_NO_TELEMETRY=1`. The policy is [PRIVACY.md](PRIVACY.md) (https://github.com/MikkoParkkola/trvl/blob/main/plugin/PRIVACY.md). Support is GitHub issues: https://github.com/MikkoParkkola/trvl/issues

## Components

- Skill: `trvl-trip-planner`
- Skill: `trvl-price-watch`
- Skill: `trvl-destination-research`
- Command: `/trvl`
- Agent: `trip-coordinator`
- MCP server: `trvl`

## Worked Examples

### 1. Plan A Trip

```text
/trvl plan a weekend getaway from HEL to Prague in July for two people under 900 EUR
```

The command routes to `trvl-trip-planner`, loads the traveller profile through
the `travel` smart tool, then dispatches to `plan_trip`, `search_flights`,
`search_accommodations`, and `search_hotels` legacy-compatible capabilities when useful.
It runs `assess_trip` and
reports the itinerary with travel hack savings.

For hotels, the plugin must use `search_accommodations` for traveller-facing
stay recommendations and treat `search_hotels` prices as discovery lead-ins.
Before a final recommendation, use criteria-matched offers or verify shortlisted
properties with `search_hotels_with_details`, `hotel_rooms`, or `trvl serpapi`
when the user has `SERPAPI_KEY`, then rank on room-level totals or
tax-inclusive provider totals.
Do not present a hotel rate as booked, held, locked, or guaranteed.

### 2. Watch A Flight Or Hotel Deal

```text
/trvl price-watch HEL to NRT for September, alert me under 700 EUR with one checked bag
```

The command routes to `trvl-price-watch`, creates a durable `watch_price`
record, and returns a /loop-compatible `check_watches` cadence. For hotels it
can also use `watch_room_availability`; for rolling inspiration windows it uses
`watch_opportunities`.

### 3. Research A Destination

```text
/trvl destination-research Barcelona for 2027-07-01 to 2027-07-08, food, museums, and local events
```

The command routes to `trvl-destination-research`, composing
`destination_info`, `travel_guide`, `local_events`, `nearby_places`, and
`check_visa` into one research packet.

## Underlying Tool Surface

The current trvl MCP server advertises 1 smart MCP tool plus 66 legacy-compatible capabilities,
and this plugin is wired for the full current surface.

Flights:
`search_flights`, `search_dates`, `suggest_dates`, `optimize_trip_dates`,
`find_trip_window`, `plan_flight_bundle`, `find_interactive`,
`search_natural`, `search_hidden_city`, `search_awards`, `plan_trip`,
`optimize_booking`.

Hotels (6 sources, including HomeToGo vacation rentals):
`search_accommodations`, `search_hotels`, `search_hotels_with_details`, `search_hotel_by_name`,
`hotel_prices`, `hotel_reviews`, `hotel_rooms`, `watch_room_availability`,
`detect_accommodation_hacks`.

Ground and multimodal:
`search_ground`, `search_route`, `search_airport_transfers`,
`optimize_multi_city`.

The default flight merge uses Google Flights, Kiwi, and Skiplagged. Google
Flights currently refuses automated searches; its status then reads `blocked`
and fares come from the other sources that serve the search and answer. AFKLM and
the low-cost-carrier integrations are solo or opt-in paths; see
[`docs/PROVIDERS.md`](../docs/PROVIDERS.md) for their current requirements.

Destination context:
`destination_info`, `get_weather`, `travel_guide`, `local_events`,
`nearby_places`, `search_restaurants`, `search_lounges`, `weekend_getaway`.

Hacks and viability:
`detect_travel_hacks`, `assess_trip`, `search_deals`.

Reference:
`get_baggage_rules`, `check_visa`, `calculate_points_value`.

Profile and preferences:
`get_preferences`, `update_preferences`, `onboard_profile`, `interview_trip`,
`build_profile`, `add_booking`.

Trips and calendar:
`create_trip`, `add_trip_leg`, `mark_trip_booked`, `get_trip`, `list_trips`,
`export_ics`, `trip_workspace`.

Watches and opportunities:
`watch_price`, `list_watches`, `check_watches`, `watch_opportunities`,
`list_opportunity_watches`.

Providers:
`list_providers`, `provider_health`, `suggest_providers`, `test_provider`,
`remove_provider`, plus provider status blocks returned by search tools.

Provider definitions are reviewed source shipped in the binary; `trvl providers
enable <id>` turns one on. `configure_provider` still exists but refuses with an
error — runtime JSON definitions were removed in 1.21.0 (#538), and new
providers arrive by pull request or in a fork.

Awards and points:
`calculate_points_value`, `search_awards`, and miles earning annotations on
flight searches.

## Notes

- The plugin stays stateless; durable trip and watch state lives in trvl's own
  preference, trip, and watch stores.
- The command and skills never book travel or save preference changes without
  explicit user confirmation.
- Optional provider configuration still requires user consent through trvl.
