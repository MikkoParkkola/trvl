# trvl heartbeat receiver

Accepts `POST /v1/heartbeat` on `https://telemetry.revaluator.ai/v1/heartbeat`.

The body may contain `project`, `event`, `version`, `runtime`, and `install_id`. `install_date` and `machine_id` are optional. `install_date` is a UTC day written `YYYY-MM-DD`. `machine_id` is 32 hex characters. An empty value for either is accepted. A bad value is rejected. Any other field is rejected. A body with the original five fields still returns 204. A valid body returns 204 and writes one Analytics Engine point. The five body strings are blobs, followed by the city name and the country code Cloudflare’s geolocation attaches to the connection, then `install_date` and `machine_id`. `install_id` is the index when it is 1–96 bytes. An empty or longer id is indexed as `trvl` and the id itself stays in the blob.

A second event, `usage`, carries one day of per-capability counts from one trvl process. It adds three fields, `usage_day` (a UTC day no more than 15 days old and no more than 1 day ahead), `usage_nonce` (16 lowercase hex characters, one per counting process) and `usage` (`capability:calls:empty:errors` entries separated by commas), and needs `project` `trvl` and an `install_id` of 32 lowercase hex characters, the id trvl itself mints. The capability must be one of the names in `internal/telemetry/capabilities.json` (the one list: the trvl client checks against it, the reference receiver reads it through the telemetry package, and this Worker imports it), each at most once; each count is an integer from 0 to 99999 with calls at least 1 and empty plus errors no more than calls. These three fields are rejected on any other event, whatever their value, and a usage field that is not a string is rejected too. A usage report that breaks a rule gets HTTP 422 with exactly the body `usage_invalid`, no newline. The whole request, usage included, stays within the 2048-byte limit: a sender splits a day into reports that fit, and a larger one gets 413. A usage report writes one point whose blobs are the project, `usage`, the install id, the day, the nonce, the usage string and the marker `usage-layout-1`. It does not read the connection's geolocation, so no city or country is stored with it. Any query over the dataset must filter on the second blob (`heartbeat` or `usage`), and on the marker for usage, before reading any other blob.

A sender may send the same usage entries again: a request that timed out after the Worker stored it, or a day whose upload stopped partway, is retried whole. So any sum over usage points must first keep one reported entry per install id, usage day, nonce and capability (blobs 3, 4 and 5, plus the capability name inside the usage blob). Pick the single entry with the most calls, then the most empty, then the most errors, and keep its three numbers together. Never take each number's maximum on its own, which can build a count no client sent. Only then add up. A capability is never split across two reports of one day from one process, so this key always names one complete count.

The Worker does not read the client IP, coordinates, postal code, region, colo, or request headers into that point. A missing or non-string city or country is stored as an empty string. Invocation logs are off, so the dataset is the only store this Worker writes. Cloudflare still terminates TLS, so Cloudflare can see the connection IP. The city is that lookup, not a GPS fix: a VPN, a relay, or a mobile network can place it at the network exit, and some connections have no city.

`workers.dev` and preview hostnames are disabled. A released build dials `https://telemetry.revaluator.ai/v1/heartbeat`. `TRVL_TELEMETRY_ENDPOINT` replaces that URL.

```sh
node --test
wrangler deploy
```

Wrangler 4.111.0. Deploy uses the logged-in account in the config. It creates the DNS record and certificate for `telemetry.revaluator.ai`.
