#!/usr/bin/env node
"use strict";

const { spawn } = require("node:child_process");
const path = require("node:path");

const supported = new Set([
  "linux-x64",
  "linux-arm64",
  "darwin-x64",
  "darwin-arm64",
]);

const target = `${process.platform}-${process.arch}`;
if (!supported.has(target)) {
  process.stderr.write(`update-all: unsupported platform ${target}\n`);
  process.exit(1);
}

const packageName = `@mfenderov/update-all-${target}`;
let packageJson;
try {
  packageJson = require.resolve(`${packageName}/package.json`, {
    paths: [__dirname],
  });
} catch {
  process.stderr.write(
    `update-all: platform binary package ${packageName} is not installed\n`
  );
  process.exit(1);
}

const binary = path.join(path.dirname(packageJson), "bin", "update-all");
const child = spawn(binary, process.argv.slice(2), { stdio: "inherit" });

for (const signal of ["SIGINT", "SIGTERM"]) {
  process.on(signal, () => {
    if (!child.killed) {
      child.kill(signal);
    }
  });
}

child.on("error", (err) => {
  process.stderr.write(
    `update-all: failed to execute ${binary}: ${err.message}\n`
  );
  process.exit(1);
});

child.on("exit", (code, signal) => {
  if (signal) {
    process.removeAllListeners(signal);
    process.kill(process.pid, signal);
  } else {
    process.exit(code ?? 1);
  }
});
