// Receiver for the daily heartbeat. Same accept/reject rules as
// cmd/trvl-telemetry: POST /v1/heartbeat, application/json, at most 2048 bytes. Only project and event are required; the other fields are optional strings, and null or empty means not sent. install_date and machine_id are optional, so an older client still
// gets a 204. Any other field is rejected. Accepted points go to Analytics
// Engine. The connection IP is not copied into the point. Cloudflare's
// geolocation of that connection supplies a city name and a country code,
// and those two strings are stored with the point. Coordinates and the
// rest of request.cf are not.

import capabilities from "../../../internal/telemetry/capabilities.json" with { type: "json" };

export const MAX_PAYLOAD = 2048;

const ALLOWED = [
  "project",
  "event",
  "version",
  "runtime",
  "install_id",
  "install_date",
  "machine_id",
  "usage_day",
  "usage_nonce",
  "usage",
];
const ALLOWED_SET = new Set(ALLOWED);
// The three usage fields belong to event "usage" only; the others are the
// heartbeat record.
const USAGE_KEYS = ["usage_day", "usage_nonce", "usage"];
const USAGE_INVALID = "usage_invalid";
const CAPABILITIES = new Set(capabilities);
const NONCE_RE = /^[0-9a-f]{16}$/;
const COUNT_RE = /^(0|[1-9][0-9]{0,4})$/;
const DAY_MS = 86400000;
// Analytics Engine drops a point whose index is longer than 96 bytes.
const MAX_INDEX_BYTES = 96;

// mediaType follows the rules of Go's mime.ParseMediaType, which the reference
// receiver uses: a token/token type, then `;`-separated token=value parameters
// whose value is a token or a quoted string, a repeated name is invalid, and one
// trailing `;` is ignored. It returns "" for an invalid header.
const TOKEN = "[!#$%&'*+.^_`|~0-9A-Za-z-]+";
const TYPE_RE = new RegExp(`^${TOKEN}/${TOKEN}$`);
const PARAM_RE = new RegExp(`^\\s*(${TOKEN})=(?:(${TOKEN})|"((?:[^"\\\\]|\\\\.)*)")\\s*(;|$)`);

function mediaType(header) {
  if (!header) return "";
  const text = String(header);
  const semi = text.indexOf(";");
  const type = (semi < 0 ? text : text.slice(0, semi)).trim().toLowerCase();
  if (!TYPE_RE.test(type)) return "";
  const seen = new Set();
  let rest = semi < 0 ? "" : text.slice(semi + 1);
  while (rest.trim() !== "") {
    const m = PARAM_RE.exec(rest);
    if (m === null) return "";
    const name = m[1].toLowerCase();
    if (seen.has(name)) return "";
    seen.add(name);
    rest = rest.slice(m[0].length);
  }
  return type;
}

function byteLength(value) {
  return new TextEncoder().encode(value).byteLength;
}

function screen(method, pathname, contentType) {
  if (pathname !== "/v1/heartbeat") return { status: 404, body: "not found\n" };
  if (method !== "POST") return { status: 405, body: "method not allowed\n" };
  if (mediaType(contentType) !== "application/json") {
    return { status: 415, body: "unsupported media type\n" };
  }
  return null;
}

function validDay(value) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const [year, month, day] = value.split("-").map(Number);
  // setUTCFullYear, not Date.UTC: Date.UTC maps years 0-99 to 1900-1999,
  // which would reject days the Go receiver accepts.
  const date = new Date(0);
  date.setUTCFullYear(year, month - 1, day);
  return (
    date.getUTCFullYear() === year &&
    date.getUTCMonth() === month - 1 &&
    date.getUTCDate() === day
  );
}

function validMachine(value) {
  return /^[0-9a-f]{32}$/.test(value);
}

// validUsageFields applies the usage rules, mirrored in cmd/trvl-telemetry. A
// usage event needs project trvl, a 32-character lowercase hex install id (the
// id trvl itself mints), a nonce, a day no more than 15 days old and no more
// than 1 day ahead of now (the slack absorbs a receiver clock that runs
// behind), and a usage string of approved capabilities. Any other event must
// carry none of the three usage keys, whatever their values.
function validUsageFields(record, usage, keyPresent, nowMs) {
  if (record.event !== "usage") return !keyPresent;
  if (
    record.project !== "trvl" ||
    !validMachine(record.install_id) ||
    !NONCE_RE.test(usage.usage_nonce) ||
    !validDay(usage.usage_day)
  ) {
    return false;
  }
  const [year, month, day] = usage.usage_day.split("-").map(Number);
  const when = new Date(0);
  when.setUTCFullYear(year, month - 1, day);
  const now = new Date(nowMs);
  const today = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate());
  if (when.getTime() < today - 15 * DAY_MS || when.getTime() > today + DAY_MS) return false;
  return validUsageEntries(usage.usage);
}

// validUsageEntries checks `capability:calls:empty:errors` entries separated by
// commas: approved names, each at most once, integers 0..99999 with no sign or
// leading zero, calls at least 1, and empty plus errors no more than calls.
function validUsageEntries(usage) {
  if (usage === "") return false;
  const seen = new Set();
  for (const entry of usage.split(",")) {
    const parts = entry.split(":");
    if (parts.length !== 4 || !CAPABILITIES.has(parts[0]) || seen.has(parts[0])) return false;
    seen.add(parts[0]);
    if (!parts.slice(1).every((text) => COUNT_RE.test(text))) return false;
    const [calls, empty, errors] = parts.slice(1).map(Number);
    if (calls < 1 || empty > calls || errors > calls || empty + errors > calls) return false;
  }
  return true;
}

// decide is the pure contract check: its result depends only on its arguments,
// including the clock (nowMs) that the usage day is judged against. body is the raw request bytes (a string
// is encoded first). The size cap applies to those bytes, then they must be
// well-formed UTF-8 with any byte order mark kept, so JSON.parse rejects it, as
// encoding/json does in the Go receiver. A 204 result carries the allowed
// fields and nothing else. Every other status carries no record, so the
// caller must not write.
const STRICT_UTF8 = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });

export function decide(method, pathname, contentType, body, nowMs) {
  const early = screen(method, pathname, contentType);
  if (early) return early;
  const bytes =
    body instanceof Uint8Array ? body : new TextEncoder().encode(typeof body === "string" ? body : "");
  if (bytes.byteLength > MAX_PAYLOAD) {
    return { status: 413, body: "payload too large\n" };
  }
  let raw;
  try {
    raw = JSON.parse(STRICT_UTF8.decode(bytes));
  } catch {
    return { status: 400, body: "malformed json\n" };
  }
  if (raw === null || typeof raw !== "object" || Array.isArray(raw)) {
    return { status: 400, body: "malformed json\n" };
  }
  for (const key of Object.keys(raw)) {
    if (!ALLOWED_SET.has(key)) return { status: 400, body: "unexpected field\n" };
  }
  // A usage field of the wrong type is a usage rule failure, not malformed
  // JSON: the body parsed, and the report will never be acceptable. This runs
  // before the other fields so the answer matches the reference receiver's.
  let usageKeyPresent = false;
  for (const key of USAGE_KEYS) {
    if (!Object.hasOwn(raw, key)) continue;
    usageKeyPresent = true;
    if (raw[key] !== null && typeof raw[key] !== "string") {
      return { status: 422, body: USAGE_INVALID };
    }
  }
  // On a usage event the project and install id are part of the usage rules, so
  // a value of the wrong type is a usage rule failure too.
  if (raw.event === "usage") {
    for (const key of ["project", "install_id"]) {
      if (Object.hasOwn(raw, key) && raw[key] !== null && typeof raw[key] !== "string") {
        return { status: 422, body: USAGE_INVALID };
      }
    }
  }
  const record = {};
  for (const key of ALLOWED) {
    if (!Object.hasOwn(raw, key) || raw[key] === null) {
      record[key] = "";
      continue;
    }
    if (typeof raw[key] !== "string") {
      return { status: 400, body: "malformed json\n" };
    }
    // An escaped lone surrogate becomes U+FFFD, as encoding/json does.
    record[key] = raw[key].toWellFormed();
  }
  if (record.event === "" || (record.project === "" && record.event !== "usage")) {
    // A usage event with no project is a usage rule failure, answered below.
    return { status: 400, body: "missing required field\n" };
  }
  if (record.install_date !== "" && !validDay(record.install_date)) {
    return { status: 400, body: "malformed json\n" };
  }
  if (record.machine_id !== "" && !validMachine(record.machine_id)) {
    return { status: 400, body: "malformed json\n" };
  }
  // The usage fields leave the record unless this is a usage event, so a
  // heartbeat record keeps exactly its seven fields.
  const usage = {};
  for (const key of USAGE_KEYS) {
    usage[key] = record[key];
    delete record[key];
  }
  if (!validUsageFields(record, usage, usageKeyPresent, nowMs)) {
    return { status: 422, body: USAGE_INVALID };
  }
  if (record.event === "usage") Object.assign(record, usage);
  return { status: 204, record };
}

function text(decision) {
  return new Response(decision.body, {
    status: decision.status,
    headers: { "content-type": "text/plain; charset=utf-8" },
  });
}

async function readCapped(request, max) {
  if (request.body == null) return { oversize: false, bytes: new Uint8Array(0) };
  const reader = request.body.getReader();
  const chunks = [];
  let kept = 0;
  const limit = max + 1;
  let oversize = false;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      if (!value || value.byteLength === 0) continue;
      const room = limit - kept;
      if (value.byteLength > room) {
        chunks.push(value.subarray(0, room));
        oversize = true;
        break;
      }
      chunks.push(value);
      kept += value.byteLength;
      if (kept > max) {
        oversize = true;
        break;
      }
    }
  } finally {
    try {
      await reader.cancel();
    } catch {
      // The body is already finished.
    }
  }
  if (oversize) return { oversize: true, bytes: null };
  const merged = new Uint8Array(kept);
  let offset = 0;
  for (const chunk of chunks) {
    merged.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return { oversize: false, bytes: merged };
}

function cfString(cf, key) {
  if (cf == null || typeof cf !== "object") return "";
  const value = cf[key];
  return typeof value === "string" ? value : "";
}

// City and country come only from the runtime geolocation object. A missing
// or non-string value is stored as empty. Nothing else on that object is read.
function connectionPlace(request) {
  const cf = request == null ? undefined : request.cf;
  return { city: cfString(cf, "city"), country: cfString(cf, "country") };
}

// writeUsagePoint stores one usage report. It never reads the connection's
// geolocation, so no city or country is stored with it, and the id is the index
// under the same 96-byte rule as the heartbeat point; the full id stays in the
// blob. The last blob marks the layout, so a reader never mistakes another
// point for this one.
function writeUsagePoint(env, record) {
  env.HEARTBEAT.writeDataPoint({
    indexes: [pointIndex(record.install_id)],
    blobs: [
      record.project,
      "usage",
      record.install_id,
      record.usage_day,
      record.usage_nonce,
      record.usage,
      "usage-layout-1",
    ],
  });
}

// pointIndex is the Analytics Engine index for an install id: the id itself when
// it is 1-96 bytes, otherwise "trvl" (the full id stays in a blob). Heartbeat and
// usage points share this one rule.
function pointIndex(installId) {
  const idBytes = byteLength(installId);
  return idBytes > 0 && idBytes <= MAX_INDEX_BYTES ? installId : "trvl";
}

function writePoint(env, record, place) {
  env.HEARTBEAT.writeDataPoint({
    indexes: [pointIndex(record.install_id)],
    blobs: [
      record.project,
      record.event,
      record.version,
      record.runtime,
      record.install_id,
      place.city,
      place.country,
      record.install_date,
      record.machine_id,
    ],
  });
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const contentType = request.headers.get("content-type") ?? "";
    const early = screen(request.method, url.pathname, contentType);
    if (early) return text(early);

    let read;
    try {
      read = await readCapped(request, MAX_PAYLOAD);
    } catch {
      return text({ status: 400, body: "read error\n" });
    }
    if (read.oversize) return text({ status: 413, body: "payload too large\n" });

    const decision = decide(request.method, url.pathname, contentType, read.bytes, Date.now());
    if (decision.record) {
      try {
        if (decision.record.event === "usage") {
          writeUsagePoint(env, decision.record);
        } else {
          writePoint(env, decision.record, connectionPlace(request));
        }
      } catch {
        return text({ status: 500, body: "storage error\n" });
      }
    }
    if (decision.status === 204) return new Response(null, { status: 204 });
    return text(decision);
  },
};
