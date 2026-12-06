#!/usr/bin/env node
"use strict";

const https = require("https");
const crypto = require("crypto");
const fs = require("fs");
const path = require("path");
const zlib = require("zlib");

const VERSION = require("../package.json").version;

// Release downloads start on github.com and redirect to GitHub's asset hosts.
// Nothing else may serve the binary (MIK-8073).
const ALLOWED_HOSTS = new Set([
  "github.com",
  "release-assets.githubusercontent.com",
  "objects.githubusercontent.com",
]);
const MAX_REDIRECTS = 5;

// checksums.txt is bundled into this package when it is published to npm, from
// the release build's own output (a workflow artifact), not re-read from the
// public release. The expected hash therefore reaches the user through npm
// rather than through the same GitHub download it is meant to check.
const CHECKSUMS_PATH = path.join(__dirname, "..", "checksums.txt");

function getPlatform() {
  const platform = process.platform;
  if (platform === "darwin") return "darwin";
  if (platform === "linux") return "linux";
  if (platform === "win32") return "windows";
  throw new Error(`Unsupported platform: ${platform}`);
}

function getArch() {
  const arch = process.arch;
  if (arch === "x64") return "amd64";
  if (arch === "arm64") return "arm64";
  throw new Error(`Unsupported architecture: ${arch}`);
}

function isAllowedUrl(url) {
  let parsed;
  try {
    parsed = new URL(url);
  } catch {
    return false;
  }
  return parsed.protocol === "https:" && ALLOWED_HOSTS.has(parsed.hostname);
}

// expectedSha returns the SHA-256 listed for filename in a goreleaser
// checksums.txt ("<hex>  <name>" per line). The name must match exactly.
function expectedSha(checksumsText, filename) {
  for (const line of checksumsText.split(/\r?\n/)) {
    const m = line.trim().match(/^([0-9a-f]{64})\s+\*?(.+)$/i);
    if (m && m[2] === filename) return m[1].toLowerCase();
  }
  throw new Error(`no checksum for ${filename} in checksums.txt`);
}

function verifySha(buf, expected) {
  const actual = crypto.createHash("sha256").update(buf).digest("hex");
  if (actual !== expected) {
    throw new Error(`checksum mismatch: expected ${expected}, got ${actual}`);
  }
}

function download(url, get = https.get, redirects = 0) {
  return new Promise((resolve, reject) => {
    if (!isAllowedUrl(url)) {
      return reject(new Error(`${url} is not an allowed download host`));
    }
    get(url, (res) => {
      if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
        res.resume();
        if (redirects >= MAX_REDIRECTS) {
          return reject(new Error(`too many redirects downloading ${url}`));
        }
        let next;
        try {
          next = new URL(res.headers.location, url).toString();
        } catch {
          return reject(new Error(`invalid redirect from ${url}`));
        }
        return download(next, get, redirects + 1).then(resolve, reject);
      }
      if (res.statusCode !== 200) {
        res.resume();
        return reject(new Error(`Download failed: HTTP ${res.statusCode} from ${url}`));
      }
      const chunks = [];
      res.on("data", (chunk) => chunks.push(chunk));
      res.on("end", () => resolve(Buffer.concat(chunks)));
      res.on("error", reject);
    }).on("error", reject);
  });
}

// manualDownloadHint is printed with every install failure the user sees.
function manualDownloadHint(version = VERSION) {
  return `You can manually download from:\n  https://github.com/MikkoParkkola/trvl/releases/tag/v${version}`;
}

// USTAR_MAGIC marks a POSIX ustar header, the only kind with a name prefix.
const USTAR_MAGIC = Buffer.from("ustar\0", "latin1");

// tarField reads a NUL-terminated string field from a 512-byte tar header.
function tarField(header, start, len) {
  const raw = header.subarray(start, start + len);
  const nul = raw.indexOf(0);
  return raw.subarray(0, nul === -1 ? len : nul).toString("utf8");
}

// paxRecords parses the "<len> key=value\n" records of a PAX extended header.
function paxRecords(body) {
  const out = {};
  let i = 0;
  while (i < body.length) {
    const space = body.indexOf(0x20, i);
    if (space === -1) break;
    const len = parseInt(body.subarray(i, space).toString(), 10);
    if (!(len > 0)) break;
    const rec = body.subarray(space + 1, i + len - 1).toString("utf8");
    const eq = rec.indexOf("=");
    if (eq > 0) out[rec.slice(0, eq)] = rec.slice(eq + 1);
    i += len;
  }
  return out;
}

// extractBinary returns the bytes of the regular file named exactly `name`
// (one leading "./" allowed) at the top level of a gzipped tar. It reads the
// header shapes Go's archive/tar writes (ustar prefix, PAX path and size, GNU
// long names) and never writes entries to disk, so no entry path can escape.
function extractBinary(tarGz, name) {
  const buf = zlib.gunzipSync(tarGz);
  let off = 0;
  let pax = {};
  let longName = null;
  while (off + 512 <= buf.length) {
    const h = buf.subarray(off, off + 512);
    if (h.every((b) => b === 0)) break;
    let entryName = tarField(h, 0, 100);
    const prefix = tarField(h, 345, 155);
    // Only POSIX ustar ("ustar\0") has a prefix field there; GNU headers
    // ("ustar  \0") keep access and change times in those bytes.
    if (prefix && h.subarray(257, 263).equals(USTAR_MAGIC)) entryName = `${prefix}/${entryName}`;
    let size = parseInt(tarField(h, 124, 12).trim() || "0", 8);
    const type = h[156] === 0 ? "0" : String.fromCharCode(h[156]);
    if (pax.path !== undefined) entryName = pax.path;
    if (pax.size !== undefined) size = parseInt(pax.size, 10);
    if (longName !== null) entryName = longName;
    const bodyStart = off + 512;
    const bodyEnd = bodyStart + size;
    if (!Number.isFinite(size) || size < 0 || bodyEnd > buf.length) {
      throw new Error("truncated or corrupt trvl archive");
    }
    const body = buf.subarray(bodyStart, bodyEnd);
    off = bodyStart + Math.ceil(size / 512) * 512;
    if (type === "x") {
      pax = paxRecords(body);
      continue;
    }
    if (type === "L") {
      longName = tarField(body, 0, body.length);
      continue;
    }
    pax = {};
    longName = null;
    if (type === "0" && entryName.replace(/^\.\//, "") === name) return Buffer.from(body);
  }
  throw new Error(`${name} not found in archive`);
}

// publishBinary writes the binary to a unique sibling file and renames it into
// place, so a concurrent or interrupted install never leaves a partial file
// where the launcher looks for one.
function publishBinary(binDir, binaryName, bytes) {
  const finalPath = path.join(binDir, binaryName);
  const tmp = path.join(binDir, `${binaryName}.${process.pid}.${crypto.randomBytes(6).toString("hex")}.tmp`);
  try {
    fs.writeFileSync(tmp, bytes, { mode: 0o755 });
    fs.chmodSync(tmp, 0o755);
    try {
      fs.renameSync(tmp, finalPath);
    } catch (err) {
      // On Windows a rename onto a binary another installer just published
      // fails with one of these; that binary is complete, so use it. Any
      // other failure, or no binary at the path, is a real error.
      const raced = ["EPERM", "EACCES", "EBUSY", "EEXIST"].includes(err.code);
      if (!raced || !(fs.statSync(finalPath, { throwIfNoEntry: false })?.size > 0)) throw err;
    }
  } finally {
    try {
      fs.rmSync(tmp, { force: true });
    } catch {
      // A leftover temp file is harmless; never let cleanup mask the result.
    }
  }
  return finalPath;
}

// install downloads, verifies and publishes the trvl binary and returns its
// path. Progress goes to stderr: when the launcher calls this, stdout carries
// the MCP protocol.
async function install({
  binDir = __dirname,
  version = VERSION,
  os = getPlatform(),
  arch = getArch(),
  get = https.get,
  checksums,
} = {}) {
  const filename = `trvl_${version}_${os}_${arch}.tar.gz`;
  const url = `https://github.com/MikkoParkkola/trvl/releases/download/v${version}/${filename}`;
  const binaryName = os === "windows" ? "trvl.exe" : "trvl";
  const binaryPath = path.join(binDir, binaryName);

  // This installer publishes by rename, so a binary it wrote is complete. An
  // empty file (a crashed install) is replaced. A non-empty file written by
  // the v1.31.0-and-older installer, which extracted in place, is trusted as
  // it always was. A binary is not re-verified: verification covers the
  // download this script performs.
  if (fs.statSync(binaryPath, { throwIfNoEntry: false })?.size > 0) {
    console.error(`trvl binary already exists at ${binaryPath}`);
    return binaryPath;
  }

  const expected = expectedSha(checksums ?? fs.readFileSync(CHECKSUMS_PATH, "utf8"), filename);

  console.error(`Downloading trvl v${version} for ${os}/${arch}...`);
  console.error(`  ${url}`);
  const tarball = await download(url, get);
  verifySha(tarball, expected);

  publishBinary(binDir, binaryName, extractBinary(tarball, binaryName));
  console.error(`trvl v${version} installed successfully.`);
  return binaryPath;
}

if (require.main === module) {
  install().catch((err) => {
    console.error(`\nFailed to install a verified trvl binary:\n  ${err.message}\n`);
    console.error(manualDownloadHint());
    process.exit(1);
  });
}

module.exports = {
  expectedSha,
  verifySha,
  isAllowedUrl,
  download,
  extractBinary,
  publishBinary,
  install,
  manualDownloadHint,
};
