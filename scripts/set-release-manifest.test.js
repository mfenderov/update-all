"use strict";

const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const crypto = require("node:crypto");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");

const script = path.join(__dirname, "set-release-manifest.js");
const baseUrl =
  "https://github.com/mfenderov/update-all/releases/download/v2.0.0";

const assets = [
  ["linux-x64", "update-all-linux-amd64"],
  ["linux-arm64", "update-all-linux-arm64"],
  ["darwin-x64", "update-all-darwin-amd64"],
  ["darwin-arm64", "update-all-darwin-arm64"],
];

function digest(seed) {
  return crypto.createHash("sha256").update(seed).digest("hex");
}

function makeFixture(t, lines) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "update-all-manifest-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const assetsDir = path.join(dir, "release-assets");
  fs.mkdirSync(assetsDir);
  const manifestPath = path.join(dir, "package.json");
  fs.writeFileSync(
    manifestPath,
    JSON.stringify(
      {
        name: "@mfenderov/update-all",
        version: "0.0.0",
        dependencies: { "proxy-from-env": "1.1.0" },
        archives: {},
      },
      null,
      2
    ) + "\n"
  );
  fs.writeFileSync(path.join(assetsDir, "checksums.txt"), lines);
  return { dir, assetsDir, manifestPath };
}

function checksumLines(entries) {
  return entries
    .map(([target, file]) => `${digest(target)}  ${file}`)
    .join("\n") + "\n";
}

function run(manifestPath, tag, assetsDir) {
  return spawnSync(
    process.execPath,
    [script, manifestPath, tag, assetsDir],
    { encoding: "utf8" }
  );
}

test("writes version and archive URLs with checksums", (t) => {
  const fixture = makeFixture(t, checksumLines(assets));

  const result = run(fixture.manifestPath, "v2.0.0", fixture.assetsDir);

  assert.equal(result.status, 0, result.stderr);
  const manifest = JSON.parse(fs.readFileSync(fixture.manifestPath, "utf8"));
  assert.equal(manifest.version, "2.0.0");
  assert.equal(manifest.name, "@mfenderov/update-all");
  assert.deepEqual(manifest.dependencies, { "proxy-from-env": "1.1.0" });
  const expected = {};
  for (const [target, file] of assets) {
    expected[target] = {
      url: `${baseUrl}/${file}`,
      sha256: digest(target),
    };
  }
  assert.deepEqual(manifest.archives, expected);
});

test("fails when a checksum is missing and leaves the manifest unchanged", (t) => {
  const fixture = makeFixture(t, checksumLines(assets.slice(0, 3)));
  const before = fs.readFileSync(fixture.manifestPath, "utf8");

  const result = run(fixture.manifestPath, "v2.0.0", fixture.assetsDir);

  assert.notEqual(result.status, 0);
  assert.ok(result.stderr.includes("update-all-darwin-arm64"));
  assert.equal(fs.readFileSync(fixture.manifestPath, "utf8"), before);
});

test("fails when a checksum is malformed", (t) => {
  const lines =
    "not-a-sha  update-all-linux-amd64\n" +
    checksumLines(assets.slice(1));
  const fixture = makeFixture(t, lines);
  const before = fs.readFileSync(fixture.manifestPath, "utf8");

  const result = run(fixture.manifestPath, "v2.0.0", fixture.assetsDir);

  assert.notEqual(result.status, 0);
  assert.ok(result.stderr.includes("update-all-linux-amd64"));
  assert.equal(fs.readFileSync(fixture.manifestPath, "utf8"), before);
});
