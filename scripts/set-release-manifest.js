#!/usr/bin/env node
"use strict";

const fs = require("node:fs");
const path = require("node:path");

const RELEASE_BASE =
  "https://github.com/mfenderov/update-all/releases/download";
const ASSETS = {
  "update-all-linux-amd64": "linux-x64",
  "update-all-linux-arm64": "linux-arm64",
  "update-all-darwin-amd64": "darwin-x64",
  "update-all-darwin-arm64": "darwin-arm64",
};
const SHA256_HEX = /^[0-9a-f]{64}$/;

function fail(message) {
  process.stderr.write(`set-release-manifest: ${message}\n`);
  process.exit(1);
}

function parseChecksums(text) {
  const archives = {};
  for (const rawLine of text.trim().split("\n")) {
    const line = rawLine.trim();
    const match = /^([0-9a-f]+)\s+\*?(\S+)$/.exec(line);
    if (!match) {
      fail(`malformed checksum line: ${line}`);
    }
    const [, sha256, file] = match;
    const target = ASSETS[file];
    if (!target) {
      fail(`unknown release asset: ${file}`);
    }
    if (!SHA256_HEX.test(sha256)) {
      fail(`malformed sha256 for ${file}: ${sha256}`);
    }
    archives[target] = { file, sha256 };
  }
  const missing = Object.keys(ASSETS).filter(
    (file) => !archives[ASSETS[file]]
  );
  if (missing.length > 0) {
    fail(`missing checksums for: ${missing.join(", ")}`);
  }
  return archives;
}

function main() {
  const [manifestPath, tag, assetsDir] = process.argv.slice(2);
  if (!manifestPath || !tag || !assetsDir) {
    fail(
      "usage: set-release-manifest.js <package.json> <tag> <release-assets-dir>"
    );
  }
  const checksums = fs.readFileSync(
    path.join(assetsDir, "checksums.txt"),
    "utf8"
  );
  const archives = {};
  for (const [target, { file, sha256 }] of Object.entries(
    parseChecksums(checksums)
  )) {
    archives[target] = {
      url: `${RELEASE_BASE}/${tag}/${file}`,
      sha256,
    };
  }
  const manifest = JSON.parse(fs.readFileSync(manifestPath, "utf8"));
  manifest.version = tag.replace(/^v/, "");
  manifest.archives = archives;
  fs.writeFileSync(manifestPath, JSON.stringify(manifest, null, 2) + "\n");
}

main();
