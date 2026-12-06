"use strict";

// MIK-8073: the postinstall must never install a binary it has not verified,
// and must not follow a download anywhere but GitHub's release hosts.
const test = require("node:test");
const assert = require("node:assert");
const crypto = require("node:crypto");
const { EventEmitter } = require("node:events");

const { expectedSha, verifySha, isAllowedUrl, download } = require("./install.js");

const sha = (buf) => crypto.createHash("sha256").update(buf).digest("hex");
const archive = Buffer.from("pretend tarball");
const name = "trvl_9.9.9_linux_amd64.tar.gz";
const checksums = `${sha(Buffer.from("other"))}  trvl_9.9.9_darwin_arm64.tar.gz\n${sha(archive)}  ${name}\n`;

test("expectedSha finds the line for the exact archive name", () => {
  assert.strictEqual(expectedSha(checksums, name), sha(archive));
});

test("expectedSha rejects an archive missing from checksums.txt", () => {
  assert.throws(() => expectedSha(checksums, "trvl_9.9.9_windows_amd64.tar.gz"), /no checksum/i);
});

test("expectedSha does not match a name that only ends with the archive name", () => {
  const sneaky = `${sha(archive)}  evil_${name}\n`;
  assert.throws(() => expectedSha(sneaky, name), /no checksum/i);
});

test("verifySha accepts the matching archive and rejects a tampered one", () => {
  assert.doesNotThrow(() => verifySha(archive, sha(archive)));
  assert.throws(() => verifySha(Buffer.from("tampered"), sha(archive)), /checksum mismatch/i);
});

test("isAllowedUrl allows only https on GitHub's release hosts", () => {
  for (const ok of [
    "https://github.com/MikkoParkkola/trvl/releases/download/v1/x.tar.gz",
    "https://release-assets.githubusercontent.com/github-production-release-asset/1/2?sig=x",
    "https://objects.githubusercontent.com/github-production-release-asset-2e65be/1/2",
  ]) {
    assert.ok(isAllowedUrl(ok), ok);
  }
  for (const bad of [
    "http://github.com/MikkoParkkola/trvl/releases/download/v1/x.tar.gz",
    "https://evil.example/x.tar.gz",
    "https://github.com.evil.example/x",
    "https://evilgithub.com/x",
    "not a url",
  ]) {
    assert.ok(!isAllowedUrl(bad), bad);
  }
});

// fakeGet answers each URL from a table: {status, location} or {status, body}.
function fakeGet(table) {
  const seen = [];
  const get = (url, cb) => {
    seen.push(url);
    const req = new EventEmitter();
    const entry = table[url];
    process.nextTick(() => {
      if (!entry) return req.emit("error", new Error("unexpected request " + url));
      const res = new EventEmitter();
      res.statusCode = entry.status;
      res.headers = entry.location ? { location: entry.location } : {};
      res.resume = () => {};
      cb(res);
      if (entry.body) res.emit("data", Buffer.from(entry.body));
      res.emit("end");
    });
    return req;
  };
  return { get, seen };
}

const start = "https://github.com/MikkoParkkola/trvl/releases/download/v9.9.9/" + name;

test("download follows a redirect to an allowed host", async () => {
  const asset = "https://release-assets.githubusercontent.com/a/b?sig=1";
  const { get } = fakeGet({ [start]: { status: 302, location: asset }, [asset]: { status: 200, body: "bytes" } });
  const buf = await download(start, get);
  assert.strictEqual(buf.toString(), "bytes");
});

test("download refuses a redirect to another host without requesting it", async () => {
  const evil = "https://evil.example/payload";
  const { get, seen } = fakeGet({ [start]: { status: 302, location: evil }, [evil]: { status: 200, body: "bad" } });
  await assert.rejects(download(start, get), /not an allowed download host/i);
  assert.deepStrictEqual(seen, [start], "only the GitHub URL may be requested; the off-host target never");
});

test("download refuses a downgrade to http", async () => {
  const plain = "http://github.com/MikkoParkkola/trvl/x";
  const { get } = fakeGet({ [start]: { status: 302, location: plain } });
  await assert.rejects(download(start, get), /not an allowed download host/i);
});

test("download stops after too many redirects", async () => {
  const table = {};
  let url = start;
  for (let i = 0; i < 10; i++) {
    const next = `https://github.com/MikkoParkkola/trvl/hop/${i}`;
    table[url] = { status: 302, location: next };
    url = next;
  }
  const { get } = fakeGet(table);
  await assert.rejects(download(start, get), /too many redirects/i);
});

// MIK-9147 + MIK-7608: extraction without a shell, atomic publish, and an
// installer that never writes to stdout (the launcher's stdout is MCP).
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { extractBinary, publishBinary, install } = require("./install.js");

const fixture = (n) => fs.readFileSync(path.join(__dirname, "testdata", n));

test("extractBinary returns the top-level trvl from a Go-written archive", () => {
  // unix.tar.gz holds PAX, GNU long-name, nested sub/trvl and */trvl decoys.
  assert.strictEqual(extractBinary(fixture("unix.tar.gz"), "trvl").toString(), "#!fake-trvl-unix\n");
});

test("extractBinary accepts a ./ prefix and the Windows name", () => {
  assert.strictEqual(extractBinary(fixture("windows.tar.gz"), "trvl.exe").toString(), "MZfake-trvl-windows\n");
});

test("extractBinary throws when the binary is absent", () => {
  assert.throws(() => extractBinary(fixture("missing.tar.gz"), "trvl"), /not found in archive/i);
});

test("extractBinary throws on a truncated archive", () => {
  const zlib = require("node:zlib");
  const raw = zlib.gunzipSync(fixture("unix.tar.gz"));
  // Cut inside the trvl entry's own body, so a reader without size bounds
  // would hand back a short binary instead of failing.
  const at = raw.indexOf("#!fake-trvl-unix");
  assert.ok(at > 0);
  const cut = zlib.gzipSync(raw.subarray(0, at + 5));
  assert.throws(() => extractBinary(cut, "trvl"), /truncated or corrupt/i);
});

test("extractBinary does not read GNU timestamps as a name prefix", () => {
  // gnu.tar.gz: one GNU-format trvl entry with access and change times set,
  // which occupy the bytes where ustar keeps its name prefix.
  assert.strictEqual(extractBinary(fixture("gnu.tar.gz"), "trvl").toString(), "#!fake-trvl-gnu\n");
});

test("publishBinary rethrows a failed rename and leaves no temp file", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "trvl-pubfail-"));
  try {
    // A non-empty directory at the final path makes the rename fail with an
    // error that is not a publish race.
    fs.mkdirSync(path.join(dir, "trvl"));
    fs.writeFileSync(path.join(dir, "trvl", "keep"), "x");
    assert.throws(() => publishBinary(dir, "trvl", Buffer.from("new")));
    assert.deepStrictEqual(fs.readdirSync(dir), ["trvl"]);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("installer source has no child_process", () => {
  const src = fs.readFileSync(path.join(__dirname, "install.js"), "utf8");
  assert.ok(!/child_process/.test(src), "install.js must not shell out");
});

test("publishBinary replaces the target atomically and leaves no temp files", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "trvl-pub-"));
  try {
    const p = publishBinary(dir, "trvl", Buffer.from("one"));
    assert.strictEqual(fs.readFileSync(p, "utf8"), "one");
    publishBinary(dir, "trvl", Buffer.from("two"));
    assert.strictEqual(fs.readFileSync(p, "utf8"), "two");
    assert.deepStrictEqual(fs.readdirSync(dir), ["trvl"]);
    if (process.platform !== "win32") assert.strictEqual(fs.statSync(p).mode & 0o111, 0o111);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

// captureStdout records every write to stdout while fn runs.
async function captureStdout(fn) {
  const orig = process.stdout.write;
  let out = "";
  process.stdout.write = (chunk, ...rest) => {
    out += chunk;
    return true;
  };
  try {
    await fn();
  } finally {
    process.stdout.write = orig;
  }
  return out;
}

test("install success and already-present paths write nothing to stdout", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "trvl-inst-"));
  try {
    const archive = fixture("unix.tar.gz");
    const file = "trvl_9.9.9_linux_amd64.tar.gz";
    const url = `https://github.com/MikkoParkkola/trvl/releases/download/v9.9.9/${file}`;
    const { get } = fakeGet({ [url]: { status: 200, body: archive } });
    const opts = { binDir: dir, version: "9.9.9", os: "linux", arch: "amd64", get, checksums: `${sha(archive)}  ${file}\n` };
    let p;
    const out1 = await captureStdout(async () => {
      p = await install(opts);
    });
    assert.strictEqual(fs.readFileSync(p, "utf8"), "#!fake-trvl-unix\n");
    const out2 = await captureStdout(() => install(opts));
    assert.strictEqual(out1 + out2, "", "stdout is the MCP channel");
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("install rejects a tampered download without writing the binary or stdout", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "trvl-bad-"));
  try {
    const file = "trvl_9.9.9_linux_amd64.tar.gz";
    const url = `https://github.com/MikkoParkkola/trvl/releases/download/v9.9.9/${file}`;
    const { get } = fakeGet({ [url]: { status: 200, body: Buffer.from("tampered") } });
    const opts = { binDir: dir, version: "9.9.9", os: "linux", arch: "amd64", get, checksums: `${sha(fixture("unix.tar.gz"))}  ${file}\n` };
    const out = await captureStdout(() => assert.rejects(install(opts), /checksum mismatch/i));
    assert.strictEqual(out, "");
    assert.deepStrictEqual(fs.readdirSync(dir), []);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

// withRenameError makes fs.renameSync throw an error with the given code while
// fn runs; install.js shares this fs module object.
function withRenameError(code, fn) {
  const orig = fs.renameSync;
  fs.renameSync = () => {
    const err = new Error(`stubbed ${code}`);
    err.code = code;
    throw err;
  };
  try {
    return fn();
  } finally {
    fs.renameSync = orig;
  }
}

test("publishBinary accepts a binary a racing installer published, and nothing else", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "trvl-race-"));
  try {
    fs.writeFileSync(path.join(dir, "trvl"), "winner");
    const p = withRenameError("EPERM", () => publishBinary(dir, "trvl", Buffer.from("loser")));
    assert.strictEqual(fs.readFileSync(p, "utf8"), "winner");
    assert.throws(() => withRenameError("EXDEV", () => publishBinary(dir, "trvl", Buffer.from("x"))), /stubbed EXDEV/);
    assert.deepStrictEqual(fs.readdirSync(dir), ["trvl"]);
    // A race error only counts when the winner's binary is really there.
    fs.writeFileSync(path.join(dir, "trvl"), "");
    assert.throws(() => withRenameError("EPERM", () => publishBinary(dir, "trvl", Buffer.from("x"))), /stubbed EPERM/);
    fs.rmSync(path.join(dir, "trvl"));
    assert.throws(() => withRenameError("EPERM", () => publishBinary(dir, "trvl", Buffer.from("x"))), /stubbed EPERM/);
    assert.deepStrictEqual(fs.readdirSync(dir), []);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("download rejects an unparseable redirect instead of crashing", async () => {
  const { get } = fakeGet({ [start]: { status: 302, location: "http://[bad" } });
  await assert.rejects(download(start, get), /invalid redirect/i);
});

test("install replaces an empty binary left by a crashed install", async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "trvl-empty-"));
  try {
    fs.writeFileSync(path.join(dir, "trvl"), "");
    const archive = fixture("unix.tar.gz");
    const file = "trvl_9.9.9_linux_amd64.tar.gz";
    const url = `https://github.com/MikkoParkkola/trvl/releases/download/v9.9.9/${file}`;
    const { get } = fakeGet({ [url]: { status: 200, body: archive } });
    const p = await install({ binDir: dir, version: "9.9.9", os: "linux", arch: "amd64", get, checksums: `${sha(archive)}  ${file}\n` });
    assert.strictEqual(fs.readFileSync(p, "utf8"), "#!fake-trvl-unix\n");
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
