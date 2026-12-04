# Threat review: surfaces added from v1.28.6 to v1.29.1

Date: 2026-12-04. Scope: what changed between v1.28.6 and v1.29.1, plus #910. Method: STRIDE, which sorts threats into spoofing, tampering, repudiation, information disclosure, denial of service and elevation of privilege, applied per surface against the code at `main`.

## Summary

| # | Finding | Severity | Disposition |
|---|---|---|---|
| F1 | Provider free text (hotel and listing names, descriptions) reaches MCP replies unmarked, so a hostile listing can carry instructions aimed at the assistant (prompt injection) | Medium | Filed as #917; predates v1.29 and applies to every provider |
| F2 | The probe classifier puts provider output inside a fenced code block in a public GitHub issue; output containing ``` closes the fence early | Low | Fixed: the fence is now longer than any backtick run in the output |
| F3 | `live-probes.yml` expands `${{ steps.classify.outputs.title }}` inside a `run:` script | Low | Fixed: the title now passes through an environment variable |
| F4 | The in-memory geocode cache never evicts, so a long-running MCP server grows by one entry per distinct place name | Low | Accepted: entries are a few bytes, and keys come only from the user's own searches |

## Surfaces

### Airbnb built-in definition and opt-in (#878, #910, opt-in work)

| Threat | Analysis |
|---|---|
| Tampering / SSRF (making trvl request an address it shouldn't) | The host is fixed in the embedded definition (`https://www.airbnb.com/s/${location_slug}/homes`). The slug is `url.PathEscape`d (`internal/providers/search_vars.go:83`), so a `/` or `?` in a place name cannot change the path or host. Query values go through `url.Values`. Embedded definitions are validated at load (`internal/providers/registry_source.go:87`). |
| Information disclosure | Requests carry the place name, dates, guest count and currency, nothing else. Cookies are `none`, so no browser session is sent. Place names also go to Nominatim (OpenStreetMap's geocoder) for the map box, under its own User-Agent (`internal/hotels/geocode.go:92`). |
| Repudiation / consent | Off by default. Enabling prints the robots.txt and terms notice and records the choice (`cmd/trvl/providers_notice.go`). The first-search opt-in (CLI prompt, MCP elicitation) keeps consent with the human: the assistant cannot enable it by tool call alone. |
| Data stored | The enable state lives under the trvl config dir, created `0700` (`internal/providers/registry.go:42`). |
| Injection into MCP replies | Listing names are third-party text: see F1. |
| DoS | Rate limited to 0.5 requests per second with burst 1. At most 2 pages per search, and only while 6 s of the search budget remain. |

### Swiss transport provider (#877)

| Threat | Analysis |
|---|---|
| SSRF | Fixed base `https://transport.opendata.ch/v1/` (`internal/ground/swisstransport.go:20`). Station names travel as `url.Values`. |
| Tampering | Responses are parsed as JSON into typed structs; fares come from the ÖBB shop, and timetable rows never set a price. |
| Information disclosure | Station names and the date only. |
| DoS | Up to 8 connections per search, under the shared ground-search timeout. |

### Monthly rentals (#902)

| Threat | Analysis |
|---|---|
| Tampering (misleading prices) | Monthly rents are labelled `monthly`, with the provider's part-month billing rule. A nightly equivalent is shown only where billing is pro rata, so a monthly rent is never shown as a night's price. |
| Injection into MCP replies | Listing titles are third-party text: see F1. |

### MCP reply budget (#901)

| Threat | Analysis |
|---|---|
| Information disclosure / integrity | Only the duplicate JSON text copy is dropped, and only when a reply would pass 48 KB; `structuredContent` keeps every row. No data leaves that would not have before. |
| DoS | The 50 KB cap still holds, now with fewer truncated rows. |

### gosec runner (#897)

| Threat | Analysis |
|---|---|
| Tampering (a blind gate) | The runner keeps gosec's own report, and the gate fails when no files were scanned or packages failed to type-check. This closes the "passes while scanning nothing" hole (#895). |
| Elevation of privilege | Runs on `pull_request` with `contents: read`; it reads only the checked-out tree. |

### Probe classifier (#892)

| Threat | Analysis |
|---|---|
| Tampering of workflow outputs | `failed=` and `title=` are written to `$GITHUB_OUTPUT`. The title is built from package and test names in this repository, not from provider output, so it cannot carry a newline from outside. |
| Injection into a public issue | Failure tails come from live provider responses and are posted into the `provider-drift` issue: see F2. |
| Expression injection | See F3. |
| Information disclosure | Files are written `0600`; inputs are the job's own `go test -json` output. |

## Not in scope

The SNCF retirement (#904) removed network code, which only shrinks the attack surface. The CLI log-level change (#910) affects only what is printed.
