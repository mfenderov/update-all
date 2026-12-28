#!/usr/bin/env node
"use strict";

const { install } = require("./lib");

install().catch((err) => {
  process.stderr.write(`update-all: install failed: ${err.message}\n`);
  process.exit(1);
});
