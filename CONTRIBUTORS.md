# Contributors

trvl is built with contributions from the community. Thank you to everyone who reports bugs, submits fixes, proposes improvements, or flags missing providers.

Contributions follow the rules in [`CONTRIBUTING.md`](CONTRIBUTING.md) — in particular the **upstream-first rule** for changes that belong in a dependency.

## External Contributors

- **@Alorse** — *Alfredo Ortegón Sepúlveda*
  - #33 — original native batchexec integration for flight search
  - #34 — wired `Currency` + `returnDate` through `FlightSearchOptions` and into MCP booking deep links
  - #42 — search-by-city flight expansion: when origin or destination is a city name, expands to all member airports automatically so deals on EIN, ANR, TKU, TLL, etc. are not missed
  - #43 (landed via #49) — `--first` CLI flag and `first_result` MCP parameter for single-best-priced flight results, enabling low-token price-calendar and quick-estimate workflows

- **@marcello-russo** — *Marcello Russo*
  - #122 — reported missing data from the `hotel_rooms` / `hotel_prices` MCP tools for Google Hotels results, which drove the hotel-price verification work
  - #142 — Booking.com integration, SerpAPI selected-property price verification, rate limiting, and coordinate/currency fixes
  - #149 — hermetic tests for 10 previously untested MCP tool handlers
  - earlier iterations (#123, #146, #147, #148) reworked into the landed versions above

- **@RobertoReale** — *Roberto Reale*
  - Feedback across several releases helped improve hotel matching, price verification, booking-readiness evidence, and the island / unindexed-destination workflow documented in [`docs/CLI.md`](docs/CLI.md).

- **@gillesforli**
  - #796 — Google Flights and Hotels connections now honour the proxy environment (`HTTPS_PROXY`, `NO_PROXY`)

- **@gerardo**
  - #1015 — reported Google Flights refusals with a reproduction and a comparison against fli, which reads Google's public results page; trvl's Google flight search now reads that page
  - same issue: found that a round-trip fare priced for the outbound flight alone could be shown with a return flight that belonged to another pair; such a fare now shows only its outbound flight

- **@lawswit**
  - reported that watch-alert text could run as a command in the Windows desktop notifier; alert text is now passed to the notifier as data on macOS, Linux and Windows

- **@orzechow**
  - #44 — reported that v0.9.1 was tagged but never released on GitHub, which led to the tag-triggered release workflow
  - #73 — reported outdated Homebrew and Docker releases, which led to fixes in the release automation

- **@mat33-2024**
  - #187, #188 — reported hotel providers degraded on 1.10.0 (Trivago tool rename, Booking.com retry); Trivago and Booking.com results restored in v1.13.2
  - #277 — reported room-level offers rejected for currency and missing room inventory, and `min_stars` ignored, which led to #279 to #302, including a monthly rent no longer shown as a nightly room rate

- **@YoMamasNerd**
  - #198 — reported `search_flights` failing with "unexpected flight data format"; led to a parser regression fixture (#208) and round-trip support (#210)

- **@gurubrix**
  - #452 — found MCP flight results truncated by a price ceiling taken from the saved profile; fixed in #453

- **@JoshTristram**
  - #507 — reported the 1Password CLI prompt leaking into the terminal when it has no account; fixed in #515

- **@krzysztofgos-pixel**
  - #632 — reported `deals --from` aborting the whole search when one RSS source was down; fixed in #634

---

Want to help? Good entry points:

- Issues labelled `good first issue` or `help wanted`
- Missing or broken providers — see the provider list in [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)
- CI flakes — look for the `flaky-ci` label so you do not waste effort chasing environmental noise
