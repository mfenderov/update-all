#!/usr/bin/env node
"use strict";

const { spawn } = require("node:child_process");
const { ensureBinary } = require("./lib");

ensureBinary()
  .then((binary) => {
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
  })
  .catch((err) => {
    process.stderr.write(`update-all: ${err.message}\n`);
    process.exit(1);
  });
