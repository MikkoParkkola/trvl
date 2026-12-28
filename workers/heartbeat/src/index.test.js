import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import worker, { decide, MAX_PAYLOAD } from "./index.js";

// The clock every test fixes: decide takes it as a required argument, and the
// fetch path reads it from Date.now, which the runners replace with this.
const FIXED_NOW = Date.UTC(2026, 11, 10, 12, 0, 0);

const validBody =
  '{"project":"trvl","event":"heartbeat","version":"1.2.3","runtime":"linux/amd64/go1.26.4","install_id":"deadbeef"}';

const cases = [
  {
    name: "happy path returns 204",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "application/json",
    body: validBody,
    status: 204,
  },
  {
    name: "content type with charset is accepted",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "application/json; charset=utf-8",
    body: validBody,
    status: 204,
  },
  {
    name: "wrong method rejected",
    method: "GET",
    pathname: "/v1/heartbeat",
    contentType: "application/json",
    body: validBody,
    status: 405,
  },
  {
    name: "wrong content type rejected",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "text/plain",
    body: validBody,
    status: 415,
  },
  {
    name: "missing content type rejected",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "",
    body: validBody,
    status: 415,
  },
  {
    name: "oversize body rejected",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "application/json",
    body: `{"project":"trvl","event":"heartbeat","version":"${"x".repeat(MAX_PAYLOAD)}"}`,
    status: 413,
  },
  {
    name: "unknown field rejected as identity leak",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "application/json",
    body: '{"project":"trvl","event":"heartbeat","version":"1.2.3","ip":"203.0.113.7"}',
    status: 400,
  },
  {
    name: "malformed json rejected",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "application/json",
    body: '{"project":"trvl",',
    status: 400,
  },
  {
    name: "missing required field rejected",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "application/json",
    body: '{"version":"1.2.3","runtime":"linux/amd64/go1.26.4"}',
    status: 400,
  },
  {
    name: "non-string field rejected",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "application/json",
    body: '{"project":"trvl","event":1}',
    status: 400,
  },
  {
    name: "json array rejected",
    method: "POST",
    pathname: "/v1/heartbeat",
    contentType: "application/json",
    body: "[]",
    status: 400,
  },
  {
    name: "trailing slash is not the heartbeat path",
    method: "POST",
    pathname: "/v1/heartbeat/",
    contentType: "application/json",
    body: validBody,
    status: 404,
  },
];

for (const tc of cases) {
  test(tc.name, () => {
    const got = decide(tc.method, tc.pathname, tc.contentType, tc.body, FIXED_NOW);
    assert.equal(got.status, tc.status);
    if (tc.status === 204) {
      assert.deepEqual(got.record, {
        project: "trvl",
        event: "heartbeat",
        version: "1.2.3",
        runtime: "linux/amd64/go1.26.4",
        install_id: "deadbeef",
        install_date: "",
        machine_id: "",
      });
    } else {
      assert.equal(got.record, undefined);
    }
  });
}

test("field order in the body does not change the stored record", () => {
  const body =
    '{"install_id":"deadbeef","runtime":"linux/amd64/go1.26.4","version":"1.2.3","event":"heartbeat","project":"trvl"}';
  const got = decide("POST", "/v1/heartbeat", "application/json", body, FIXED_NOW);
  assert.equal(got.status, 204);
  assert.equal(got.record.project, "trvl");
  assert.equal(got.record.install_id, "deadbeef");
});

test("a body of exactly 2048 bytes is accepted", () => {
  const prefix = '{"project":"trvl","event":"heartbeat","version":"';
  const suffix = '"}';
  const pad = "y".repeat(MAX_PAYLOAD - prefix.length - suffix.length);
  const body = prefix + pad + suffix;
  assert.equal(Buffer.byteLength(body), MAX_PAYLOAD);
  const got = decide("POST", "/v1/heartbeat", "application/json", body, FIXED_NOW);
  assert.equal(got.status, 204);
  assert.equal(got.record.version, pad);
});

function request(method, url, { contentType = "application/json", body, headers = {}, cf } = {}) {
  const init = { method, headers: { ...headers } };
  if (contentType) init.headers["content-type"] = contentType;
  if (body !== undefined) init.body = body;
  const req = new Request(url, init);
  if (cf !== undefined) Object.defineProperty(req, "cf", { value: cf });
  return req;
}

function capturingEnv(points) {
  return {
    HEARTBEAT: {
      writeDataPoint(point) {
        points.push(point);
      },
    },
  };
}

test("an accepted request writes the body fields and an empty place when geolocation is absent", async () => {
  const points = [];
  const res = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat?x=1", {
      body: validBody,
      headers: {
        "cf-connecting-ip": "203.0.113.7",
        "x-forwarded-for": "203.0.113.7",
      },
    }),
    capturingEnv(points),
  );
  assert.equal(res.status, 204);
  assert.equal(await res.text(), "");
  assert.equal(points.length, 1);
  assert.deepEqual(points[0], {
    indexes: ["deadbeef"],
    blobs: ["trvl", "heartbeat", "1.2.3", "linux/amd64/go1.26.4", "deadbeef", "", "", "", ""],
  });
  assert.equal(JSON.stringify(points[0]).includes("203.0.113"), false);
});

test("geolocation stores the city and country and drops coordinates and the caller address", async () => {
  const points = [];
  const res = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", {
      body: validBody,
      headers: {
        "cf-connecting-ip": "203.0.113.7",
        "x-forwarded-for": "203.0.113.7",
      },
      cf: {
        city: "Prague",
        country: "CZ",
        latitude: "50.0755",
        longitude: "14.4378",
        postalCode: "110 00",
        region: "Hlavni mesto Praha",
        colo: "PRG",
      },
    }),
    capturingEnv(points),
  );
  assert.equal(res.status, 204);
  assert.equal(points.length, 1);
  assert.deepEqual(Object.keys(points[0]).sort(), ["blobs", "indexes"]);
  assert.deepEqual(points[0].blobs, [
    "trvl",
    "heartbeat",
    "1.2.3",
    "linux/amd64/go1.26.4",
    "deadbeef",
    "Prague",
    "CZ",
    "",
    "",
  ]);
  const stored = JSON.stringify(points[0]);
  assert.equal(stored.includes("203.0.113"), false);
  assert.equal(stored.includes("50.0755"), false);
  assert.equal(stored.includes("14.4378"), false);
  assert.equal(stored.includes("110 00"), false);
  assert.equal(stored.includes("PRG"), false);
  assert.equal(stored.includes("Hlavni mesto Praha"), false);
});

test("a non-string city or country is stored empty", async () => {
  const points = [];
  const res = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", {
      body: validBody,
      cf: { city: 50, country: null, latitude: "50.0755" },
    }),
    capturingEnv(points),
  );
  assert.equal(res.status, 204);
  assert.deepEqual(points[0].blobs.slice(5, 7), ["", ""]);
  assert.deepEqual(points[0].blobs.slice(7), ["", ""]);
  assert.equal(JSON.stringify(points[0]).includes("50.0755"), false);
});

test("a city field in the JSON body is rejected and writes nothing", async () => {
  const points = [];
  const res = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", {
      body: '{"project":"trvl","event":"heartbeat","city":"Prague","country":"CZ"}',
    }),
    capturingEnv(points),
  );
  assert.equal(res.status, 400);
  assert.equal(points.length, 0);
});

test("a rejected request writes nothing", async () => {
  const points = [];
  const res = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", {
      body: '{"project":"trvl","event":"heartbeat","ip":"203.0.113.7"}',
    }),
    capturingEnv(points),
  );
  assert.equal(res.status, 400);
  assert.equal(points.length, 0);
});

test("an empty install id is stored under the trvl index", async () => {
  const points = [];
  const res = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", {
      body: '{"project":"trvl","event":"heartbeat"}',
    }),
    capturingEnv(points),
  );
  assert.equal(res.status, 204);
  assert.deepEqual(points[0].indexes, ["trvl"]);
  assert.equal(points[0].blobs[4], "");
});

test("an install id longer than the index limit still stores the id as a blob", async () => {
  const points = [];
  const id = "p".repeat(97);
  const res = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", {
      body: JSON.stringify({
        project: "trvl",
        event: "heartbeat",
        install_id: id,
      }),
    }),
    capturingEnv(points),
  );
  assert.equal(res.status, 204);
  assert.deepEqual(points[0].indexes, ["trvl"]);
  assert.equal(points[0].blobs[4], id);
});

test("install date and machine id are stored, and a bad value is rejected", async () => {
  const points = [];
  const machine = "0123456789abcdef0123456789abcdef";
  const ok = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", {
      body: JSON.stringify({
        project: "nab",
        event: "heartbeat",
        version: "0.12.3",
        runtime: "darwin/arm64/v22.0.0",
        install_id: machine,
        install_date: "2024-02-29",
        machine_id: machine,
      }),
    }),
    capturingEnv(points),
  );
  assert.equal(ok.status, 204);
  assert.equal(points[0].blobs[7], "2024-02-29");
  assert.equal(points[0].blobs[8], machine);
  for (const body of [
    '{"project":"nab","event":"heartbeat","install_date":"2026-02-31"}',
    '{"project":"nab","event":"heartbeat","machine_id":"not-a-machine"}',
    '{"project":"nab","event":"heartbeat","hostname":"laptop"}',
  ]) {
    const rejected = [];
    const res = await worker.fetch(
      request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", { body }),
      capturingEnv(rejected),
    );
    assert.equal(res.status, 400);
    assert.equal(rejected.length, 0);
  }
});

test("null install date and machine id count as not sent", () => {
  const res = decide(
    "POST",
    "/v1/heartbeat",
    "application/json",
    '{"project":"trvl","event":"heartbeat","install_date":null,"machine_id":null}',
    FIXED_NOW,
  );
  assert.equal(res.status, 204);
});

// The Go receiver (cmd/trvl-telemetry) runs this same file. Each row goes
// through worker.fetch, so body decoding and the Analytics Engine write are in
// the contract too; `hex` rows carry raw body bytes.
const corpus = JSON.parse(readFileSync(new URL("../contract.json", import.meta.url), "utf8"));
// `{{unit*N}}` in a body or hex string stands for unit repeated N times, and
// `{{today}}`, `{{today-3}}`, `{{today+1}}` for a UTC day relative to a fixed
// clock that the runner also installs as Date.now.
const expand = (s) =>
  s
    .replace(/\{\{([^{}]+?)\*(\d+)\}\}/g, (_, unit, n) => unit.repeat(Number(n)))
    .replace(/\{\{today([+-]\d+)?\}\}/g, (_, off) =>
      new Date(FIXED_NOW + Number(off ?? 0) * 86400000).toISOString().slice(0, 10),
    );
for (const row of corpus) {
  test(`shared contract: ${row.name}`, async () => {
    const bytes =
      row.hex !== undefined ? Buffer.from(expand(row.hex), "hex") : Buffer.from(expand(row.body), "utf8");
    const contentType = row.content_type ?? "application/json";
    const points = [];
    const realNow = Date.now;
    Date.now = () => FIXED_NOW;
    let res;
    try {
      res = await worker.fetch(
        request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", { body: bytes, contentType }),
        capturingEnv(points),
      );
    } finally {
      Date.now = realNow;
    }
    assert.equal(res.status, row.status);
    if (row.body_code !== undefined) {
      // The whole body, byte for byte: extra text or a missing newline is a mismatch.
      assert.equal(await res.text(), row.body_code);
    }
    if (row.status !== 204) {
      assert.equal(points.length, 0);
      return;
    }
    assert.equal(points.length, 1);
    if (row.stored !== undefined) {
      // The stored point must be exactly these six fields in this layout, so a
      // store that kept extra strings or reordered the blobs fails here.
      const s = Object.fromEntries(Object.entries(row.stored).map(([key, value]) => [key, expand(value)]));
      assert.deepEqual(points[0], {
        indexes: [s.install_id],
        blobs: [s.project, s.event, s.install_id, s.usage_day, s.usage_nonce, s.usage, "usage-layout-1"],
      });
    }
    const r = row.record;
    if (r === undefined) return;
    assert.deepEqual(points[0].blobs, [
      r.project, r.event, r.version, r.runtime, r.install_id, "", "", r.install_date, r.machine_id,
    ]);
    if (row.hex === undefined) {
      assert.deepEqual(decide("POST", "/v1/heartbeat", contentType, expand(row.body), FIXED_NOW).record, r);
    }
  });
}

test("malformed UTF-8 under the size cap is a 400, not a 413", async () => {
  // 700 raw bytes would grow to 2100 once each is decoded as U+FFFD.
  const prefix = Buffer.from('{"project":"trvl","event":"heartbeat","version":"');
  const body = Buffer.concat([prefix, Buffer.alloc(700, 0xff), Buffer.from('"}')]);
  assert.ok(body.length < MAX_PAYLOAD);
  const points = [];
  const res = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", { body }),
    capturingEnv(points),
  );
  assert.equal(res.status, 400);
  assert.equal(points.length, 0);
});

const USAGE_ID = "0123456789abcdef0123456789abcdef";

// postUsage sends one usage report at the fixed clock and returns the response
// and the points written.
async function postUsage(fields, cf, configure) {
  const body = JSON.stringify({
    project: "trvl",
    event: "usage",
    install_id: USAGE_ID,
    usage_day: "2026-12-09",
    usage_nonce: "0123456789abcdef",
    usage: "search_flights:3:1:1",
    ...fields,
  });
  const points = [];
  const realNow = Date.now;
  Date.now = () => FIXED_NOW;
  try {
    const req = request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", { body, cf });
    if (configure) configure(req);
    const res = await worker.fetch(req, capturingEnv(points));
    return { res, points };
  } finally {
    Date.now = realNow;
  }
}

test("usage: one point holds the fixed layout, no place, and no read of request.cf at all", async () => {
  let reads = 0;
  const { res, points } = await postUsage({ version: "9.9.9", runtime: "linux/amd64/go1" }, undefined, (req) => {
    // Any read of the property, not only of a field on it, counts.
    Object.defineProperty(req, "cf", {
      get() {
        reads += 1;
        return { city: "Prague", country: "CZ" };
      },
    });
  });
  assert.equal(res.status, 204);
  assert.equal(points.length, 1);
  assert.deepEqual(points[0], {
    indexes: [USAGE_ID],
    blobs: ["trvl", "usage", USAGE_ID, "2026-12-09", "0123456789abcdef", "search_flights:3:1:1", "usage-layout-1"],
  });
  const stored = JSON.stringify(points[0]);
  assert.equal(stored.includes("Prague"), false);
  assert.equal(stored.includes("9.9.9"), false);
  assert.equal(reads, 0, "the usage path must not read request.cf at all");
});

test("usage: the index is the install id, chosen by the same rule as a heartbeat", async () => {
  const { points } = await postUsage({});
  assert.deepEqual(points[0].indexes, [USAGE_ID]);
  const heartbeat = [];
  await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", {
      body: JSON.stringify({ project: "trvl", event: "heartbeat", install_id: USAGE_ID }),
    }),
    capturingEnv(heartbeat),
  );
  assert.deepEqual(heartbeat[0].indexes, points[0].indexes);
});

test("usage: the approved set is the 73 capabilities plus other, and the Worker accepts each", async () => {
  const names = JSON.parse(
    readFileSync(new URL("../../../internal/telemetry/capabilities.json", import.meta.url), "utf8"),
  );
  assert.equal(names.length, 74);
  assert.equal(new Set(names).size, 74);
  assert.ok(names.includes("other"));
  for (const name of names) {
    const { res } = await postUsage({ usage: `${name}:1:0:0` });
    assert.equal(res.status, 204, name);
  }
});

test("usage: the nowifi approved set is the 47 technique ids, and the Worker accepts each", async () => {
  const techniques = JSON.parse(
    readFileSync(new URL("../../../internal/telemetry/nowifi-techniques.json", import.meta.url), "utf8"),
  );
  assert.equal(techniques.length, 47);
  assert.equal(new Set(techniques).size, 47);
  assert.ok(techniques.includes("ipv6_bypass"));
  assert.ok(techniques.includes("smart_crack"));
  assert.ok(!techniques.includes("search_flights"));
  for (const name of techniques) {
    const { res } = await postUsage({ project: "nowifi", usage: `${name}:1:0:0` });
    assert.equal(res.status, 204, name);
  }
  // A trvl capability is not approved for nowifi, and a nowifi technique is
  // not approved for trvl: the sets are per project.
  let cross = await postUsage({ project: "nowifi", usage: "search_flights:1:0:0" });
  assert.equal(cross.res.status, 422);
  cross = await postUsage({ project: "trvl", usage: "ipv6_bypass:1:0:0" });
  assert.equal(cross.res.status, 422);
});

test("a storage failure returns 500 and does not echo the payload", async () => {
  const env = {
    HEARTBEAT: {
      writeDataPoint() {
        throw new Error("dataset full");
      },
    },
  };
  const res = await worker.fetch(
    request("POST", "https://telemetry.revaluator.ai/v1/heartbeat", {
      body: validBody,
    }),
    env,
  );
  assert.equal(res.status, 500);
  const text = await res.text();
  assert.equal(text.includes("deadbeef"), false);
  assert.equal(text.includes("dataset full"), false);
});
