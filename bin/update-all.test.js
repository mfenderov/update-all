"use strict";

const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");

const repoRoot = path.resolve(__dirname, "..");
const launcherSource = path.join(__dirname, "update-all.js");
const currentTarget = `${process.platform}-${process.arch}`;

const platforms = [
  ["linux-x64", "linux", "x64"],
  ["linux-arm64", "linux", "arm64"],
  ["darwin-x64", "darwin", "x64"],
  ["darwin-arm64", "darwin", "arm64"],
];

function makeTempDir(t) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "update-all-test-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  return dir;
}

function copyLauncher(dir) {
  const target = path.join(dir, "update-all.js");
  fs.copyFileSync(launcherSource, target);
  return target;
}

function readJson(file) {
  return JSON.parse(fs.readFileSync(file, "utf8"));
}

test("launcher forwards args and exit code", (t) => {
  const dir = makeTempDir(t);
  const launcher = copyLauncher(dir);

  const pkgDir = path.join(
    dir,
    "node_modules",
    "@mfenderov",
    `update-all-${currentTarget}`
  );
  const fakeBinDir = path.join(pkgDir, "bin");
  fs.mkdirSync(fakeBinDir, { recursive: true });
  fs.writeFileSync(
    path.join(pkgDir, "package.json"),
    JSON.stringify({
      name: `@mfenderov/update-all-${currentTarget}`,
      version: "0.0.0",
    })
  );
  const fakeBin = path.join(fakeBinDir, "update-all");
  fs.writeFileSync(fakeBin, '#!/bin/sh\nprintf "%s\\n" "$*"\nexit 7\n');
  fs.chmodSync(fakeBin, 0o755);

  const result = spawnSync(process.execPath, [launcher, "--help", "extra"], {
    encoding: "utf8",
  });

  assert.equal(result.status, 7);
  assert.ok(result.stdout.includes("--help extra"));
});

test("launcher reports missing platform package", (t) => {
  const dir = makeTempDir(t);
  const launcher = copyLauncher(dir);

  const result = spawnSync(process.execPath, [launcher], {
    encoding: "utf8",
  });

  assert.equal(result.status, 1);
  assert.ok(result.stderr.includes("is not installed"));
  assert.ok(
    result.stderr.includes(
      `@mfenderov/update-all-${currentTarget}`
    )
  );
});

test("manifests are consistent", () => {
  const root = readJson(path.join(repoRoot, "package.json"));

  assert.equal(root.name, "@mfenderov/update-all");
  assert.equal(root.version, "0.0.0");
  assert.equal(
    root.description,
    "One TUI to update everything on macOS and Linux."
  );
  assert.deepEqual(root.repository, {
    type: "git",
    url: "git+https://github.com/mfenderov/update-all.git",
  });
  assert.deepEqual(root.bin, { "update-all": "bin/update-all.js" });
  assert.deepEqual(root.files, ["bin/update-all.js"]);
  assert.deepEqual(root.optionalDependencies, {
    "@mfenderov/update-all-linux-x64": "0.0.0",
    "@mfenderov/update-all-linux-arm64": "0.0.0",
    "@mfenderov/update-all-darwin-x64": "0.0.0",
    "@mfenderov/update-all-darwin-arm64": "0.0.0",
  });

  for (const [target, osName, arch] of platforms) {
    const manifest = readJson(
      path.join(repoRoot, "npm", target, "package.json")
    );
    assert.equal(manifest.name, `@mfenderov/update-all-${target}`);
    assert.equal(manifest.version, "0.0.0");
    assert.equal(
      manifest.description,
      "One TUI to update everything on macOS and Linux."
    );
    assert.deepEqual(manifest.repository, root.repository);
    assert.deepEqual(manifest.os, [osName]);
    assert.deepEqual(manifest.cpu, [arch]);
    assert.deepEqual(manifest.files, ["bin/update-all"]);
    assert.equal(manifest.bin, undefined);
  }
});
