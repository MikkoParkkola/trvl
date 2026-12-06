#!/usr/bin/env node
"use strict";

const childProcess = require("child_process");
const path = require("path");
const fs = require("fs");

const exeName = process.platform === "win32" ? "trvl.exe" : "trvl";

// main starts `trvl mcp`, installing the binary first when it is missing
// (npm install scripts were disabled, so postinstall never ran). Install
// progress goes to stderr; stdout belongs to the MCP protocol.
async function main({
  binaryPath = path.join(__dirname, exeName),
  exists = (p) => {
    try {
      return fs.statSync(p, { throwIfNoEntry: false })?.size > 0;
    } catch {
      return false; // unreadable: let install report the real error
    }
  },
  install = (...args) => require("./install.js").install(...args),
  spawn = childProcess.spawn,
  exit = process.exit,
} = {}) {
  if (!exists(binaryPath)) {
    try {
      await install();
    } catch (err) {
      console.error(`Failed to install a verified trvl binary: ${err.message}`);
      console.error(require("./install.js").manualDownloadHint());
      return exit(1);
    }
  }

  const child = spawn(binaryPath, ["mcp"], { stdio: "inherit" });
  child.on("error", (err) => {
    console.error(`Could not start trvl: ${err.message}`);
    exit(1);
  });
  // A child killed by a signal has no exit code; report that as a failure.
  child.on("exit", (code) => exit(code ?? 1));
}

if (require.main === module) {
  main();
}

module.exports = { main };
