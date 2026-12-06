"use strict";

// MIK-7608: the plugin starts trvl through `npx trvl-mcp@<version>`. When npm
// install scripts are disabled the postinstall never downloaded the binary,
// so the launcher must install it itself before starting the MCP server.
const test = require("node:test");
const assert = require("node:assert");
const { EventEmitter } = require("node:events");

const { main } = require("./trvl-mcp.js");

function fakeSpawn(calls) {
  return (bin, args, opts) => {
    calls.push(["spawn", bin, args, opts.stdio]);
    return new EventEmitter();
  };
}

test("launcher installs the binary when it is missing, then starts it", async () => {
  const calls = [];
  await main({
    binaryPath: "/x/trvl",
    exists: () => false,
    install: async () => {
      calls.push(["install"]);
      return "/x/trvl";
    },
    spawn: fakeSpawn(calls),
  });
  assert.deepStrictEqual(calls, [["install"], ["spawn", "/x/trvl", ["mcp"], "inherit"]]);
});

test("launcher starts an existing binary without installing", async () => {
  const calls = [];
  await main({
    binaryPath: "/x/trvl",
    exists: () => true,
    install: async () => calls.push(["install"]),
    spawn: fakeSpawn(calls),
  });
  assert.deepStrictEqual(calls, [["spawn", "/x/trvl", ["mcp"], "inherit"]]);
});

test("launcher starts the binary only after install finishes", async () => {
  const calls = [];
  let finish;
  const done = main({
    binaryPath: "/x/trvl",
    exists: () => false,
    install: () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
    spawn: fakeSpawn(calls),
  });
  await new Promise((r) => setImmediate(r));
  assert.deepStrictEqual(calls, [], "spawn must wait for the install");
  finish("/x/trvl");
  await done;
  assert.strictEqual(calls.length, 1);
});

test("launcher exits non-zero when the server is killed by a signal", async () => {
  let code;
  let child;
  await main({
    binaryPath: "/x/trvl",
    exists: () => true,
    spawn: () => (child = new EventEmitter()),
    exit: (c) => {
      code = c;
    },
  });
  child.emit("exit", null, "SIGKILL");
  assert.strictEqual(code, 1);
  child.emit("exit", 3, null);
  assert.strictEqual(code, 3);
});

test("launcher exits 1 with the reason on stderr when install fails", async () => {
  let code;
  const errs = [];
  const origErr = console.error;
  console.error = (...a) => errs.push(a.join(" "));
  try {
    await main({
      binaryPath: "/x/trvl",
      exists: () => false,
      install: async () => {
        throw new Error("checksum mismatch: boom");
      },
      spawn: () => assert.fail("must not start a binary it could not install"),
      exit: (c) => {
        code = c;
      },
    });
  } finally {
    console.error = origErr;
  }
  assert.strictEqual(code, 1);
  assert.match(errs.join("\n"), /checksum mismatch: boom/);
});
