"use strict";

const assert = require("node:assert/strict");
const { spawn, spawnSync } = require("node:child_process");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const https = require("node:https");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");

const repoRoot = path.resolve(__dirname, "..");
const repoNodeModules = path.join(repoRoot, "node_modules");
const currentTarget = `${process.platform}-${process.arch}`;

const fakeBinary = Buffer.from('#!/bin/sh\nprintf "%s\\n" "$*"\nexit 7\n');
const wrongBinary = Buffer.from("#!/bin/sh\nexit 0\n");

const proxyEnvKeys = [
  "HTTP_PROXY",
  "HTTPS_PROXY",
  "ALL_PROXY",
  "NO_PROXY",
  "http_proxy",
  "https_proxy",
  "all_proxy",
  "no_proxy",
  "NODE_TLS_REJECT_UNAUTHORIZED",
];

function makeTempDir(t) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "update-all-test-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  return dir;
}

function readJson(file) {
  return JSON.parse(fs.readFileSync(file, "utf8"));
}

function sha256(buffer) {
  return crypto.createHash("sha256").update(buffer).digest("hex");
}

function cleanEnv(extra = {}) {
  const env = { ...process.env };
  for (const key of proxyEnvKeys) {
    delete env[key];
  }
  return { ...env, ...extra };
}

function runNode(args, { env = {}, cwd } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, args, {
      cwd,
      env: cleanEnv(env),
      stdio: ["ignore", "pipe", "pipe"],
    });
    let stdout = "";
    let stderr = "";
    child.stdout.on("data", (chunk) => {
      stdout += chunk;
    });
    child.stderr.on("data", (chunk) => {
      stderr += chunk;
    });
    child.on("error", reject);
    child.on("close", (status) => resolve({ status, stdout, stderr }));
  });
}

async function listen(t, server) {
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  t.after(() => {
    server.closeAllConnections?.();
    server.close();
  });
  return server.address().port;
}

function makePackage(t, archives = {}) {
  assert.ok(
    fs.existsSync(repoNodeModules),
    "node_modules missing: run npm install first"
  );
  const dir = makeTempDir(t);
  const binDir = path.join(dir, "bin");
  fs.mkdirSync(binDir, { recursive: true });
  for (const name of ["update-all.js", "lib.js", "install.js"]) {
    fs.copyFileSync(path.join(repoRoot, "bin", name), path.join(binDir, name));
  }
  const manifest = {
    ...readJson(path.join(repoRoot, "package.json")),
    archives,
  };
  fs.writeFileSync(
    path.join(dir, "package.json"),
    JSON.stringify(manifest, null, 2)
  );
  fs.symlinkSync(repoNodeModules, path.join(dir, "node_modules"), "dir");
  return {
    dir,
    binDir,
    launcher: path.join(binDir, "update-all.js"),
    installer: path.join(binDir, "install.js"),
  };
}

function binaryIn(pkg, target = currentTarget) {
  return path.join(pkg.binDir, target, "update-all");
}

function assertNoLeftovers(pkg, target = currentTarget) {
  const dir = path.join(pkg.binDir, target);
  if (fs.existsSync(dir)) {
    assert.deepEqual(fs.readdirSync(dir), []);
  }
}

test("launcher forwards args and exit code for an existing binary", async (t) => {
  const pkg = makePackage(t);
  const binary = binaryIn(pkg);
  fs.mkdirSync(path.dirname(binary), { recursive: true });
  fs.writeFileSync(binary, fakeBinary, { mode: 0o755 });

  const result = await runNode([pkg.launcher, "--help", "extra"]);

  assert.equal(result.status, 7);
  assert.ok(result.stdout.includes("--help extra"));
});

test("launcher downloads the binary on first run and follows redirects", async (t) => {
  let binaryHits = 0;
  const server = http.createServer((req, res) => {
    if (req.url === "/latest") {
      res.writeHead(302, { Location: "/binary" });
      res.end();
    } else if (req.url === "/binary") {
      binaryHits += 1;
      res.writeHead(200, { "Content-Length": fakeBinary.length });
      res.end(fakeBinary);
    } else {
      res.writeHead(404);
      res.end();
    }
  });
  const port = await listen(t, server);
  const pkg = makePackage(t, {
    [currentTarget]: {
      url: `http://127.0.0.1:${port}/latest`,
      sha256: sha256(fakeBinary),
    },
  });

  const result = await runNode([pkg.launcher, "--help", "extra"]);

  assert.equal(result.status, 7);
  assert.ok(result.stdout.includes("--help extra"));
  assert.equal(binaryHits, 1);
  const binary = binaryIn(pkg);
  assert.deepEqual(fs.readFileSync(binary), fakeBinary);
  assert.equal(fs.statSync(binary).mode & 0o777, 0o755);
});

test("launcher rejects a checksum mismatch and leaves no binary", async (t) => {
  const server = http.createServer((req, res) => {
    res.writeHead(200, { "Content-Length": wrongBinary.length });
    res.end(wrongBinary);
  });
  const port = await listen(t, server);
  const pkg = makePackage(t, {
    [currentTarget]: {
      url: `http://127.0.0.1:${port}/binary`,
      sha256: sha256(fakeBinary),
    },
  });

  const result = await runNode([pkg.launcher]);

  assert.equal(result.status, 1);
  assert.ok(result.stderr.includes("checksum mismatch"));
  assert.equal(fs.existsSync(binaryIn(pkg)), false);
  assertNoLeftovers(pkg);
});

test("launcher reports an HTTP error", async (t) => {
  const server = http.createServer((req, res) => {
    res.writeHead(404);
    res.end();
  });
  const port = await listen(t, server);
  const pkg = makePackage(t, {
    [currentTarget]: {
      url: `http://127.0.0.1:${port}/missing`,
      sha256: sha256(fakeBinary),
    },
  });

  const result = await runNode([pkg.launcher]);

  assert.equal(result.status, 1);
  assert.ok(result.stderr.includes("HTTP 404"));
  assert.equal(fs.existsSync(binaryIn(pkg)), false);
});

test("launcher reports missing archive metadata", async (t) => {
  const pkg = makePackage(t);

  const result = await runNode([pkg.launcher]);

  assert.equal(result.status, 1);
  assert.ok(result.stderr.includes(`no release archive for ${currentTarget}`));
});

test("launcher reports an unsupported platform", async (t) => {
  const pkg = makePackage(t);
  const script = `
    Object.defineProperty(process, "platform", { value: "win32" });
    require(${JSON.stringify(pkg.launcher)});
  `;

  const result = await runNode(["-e", script]);

  assert.equal(result.status, 1);
  assert.ok(result.stderr.includes(`unsupported platform win32-${process.arch}`));
});

test("install.js downloads once and is idempotent", async (t) => {
  let hits = 0;
  const server = http.createServer((req, res) => {
    hits += 1;
    res.writeHead(200, { "Content-Length": fakeBinary.length });
    res.end(fakeBinary);
  });
  const port = await listen(t, server);
  const pkg = makePackage(t, {
    [currentTarget]: {
      url: `http://127.0.0.1:${port}/binary`,
      sha256: sha256(fakeBinary),
    },
  });

  const first = await runNode([pkg.installer]);
  assert.equal(first.status, 0, first.stderr);
  assert.equal(hits, 1);
  const binary = binaryIn(pkg);
  assert.deepEqual(fs.readFileSync(binary), fakeBinary);
  assert.equal(fs.statSync(binary).mode & 0o777, 0o755);

  const second = await runNode([pkg.installer]);
  assert.equal(second.status, 0, second.stderr);
  assert.equal(hits, 1);

  const run = await runNode([pkg.launcher, "arg"]);
  assert.equal(run.status, 7);
  assert.equal(run.stdout, "arg\n");
});

test("install.js fails on checksum mismatch", async (t) => {
  const server = http.createServer((req, res) => {
    res.writeHead(200, { "Content-Length": wrongBinary.length });
    res.end(wrongBinary);
  });
  const port = await listen(t, server);
  const pkg = makePackage(t, {
    [currentTarget]: {
      url: `http://127.0.0.1:${port}/binary`,
      sha256: sha256(fakeBinary),
    },
  });

  const result = await runNode([pkg.installer]);

  assert.equal(result.status, 1);
  assert.ok(result.stderr.includes("install failed"));
  assert.ok(result.stderr.includes("checksum mismatch"));
  assert.equal(fs.existsSync(binaryIn(pkg)), false);
  assertNoLeftovers(pkg);
});

test("install.js skips download when package has no archives", async (t) => {
  const pkg = makePackage(t);

  const result = await runNode([pkg.installer]);

  assert.equal(result.status, 0, result.stderr);
  assert.equal(fs.existsSync(path.join(pkg.binDir, currentTarget)), false);
});

test("HTTPS_PROXY is honored and NO_PROXY bypasses it", async (t) => {
  if (spawnSync("openssl", ["version"], { stdio: "ignore" }).status !== 0) {
    t.skip("openssl not available");
    return;
  }
  const certDir = makeTempDir(t);
  const keyPath = path.join(certDir, "key.pem");
  const certPath = path.join(certDir, "cert.pem");
  const generated = spawnSync(
    "openssl",
    [
      "req",
      "-x509",
      "-newkey",
      "rsa:2048",
      "-nodes",
      "-keyout",
      keyPath,
      "-out",
      certPath,
      "-days",
      "1",
      "-subj",
      "/CN=127.0.0.1",
      "-addext",
      "subjectAltName=IP:127.0.0.1",
    ],
    { stdio: "ignore" }
  );
  assert.equal(generated.status, 0, "openssl failed to create test certificate");

  let originHits = 0;
  const origin = https.createServer(
    { key: fs.readFileSync(keyPath), cert: fs.readFileSync(certPath) },
    (req, res) => {
      originHits += 1;
      res.writeHead(200, { "Content-Length": fakeBinary.length });
      res.end(fakeBinary);
    }
  );
  const originPort = await listen(t, origin);

  let proxyHits = 0;
  const proxy = http.createServer((req, res) => {
    res.writeHead(405);
    res.end();
  });
  proxy.on("connect", (req, clientSocket, head) => {
    proxyHits += 1;
    const [host, port] = req.url.split(":");
    const upstream = net.connect(Number(port), host, () => {
      clientSocket.write("HTTP/1.1 200 Connection Established\r\n\r\n");
      if (head.length > 0) {
        upstream.write(head);
      }
      upstream.pipe(clientSocket);
      clientSocket.pipe(upstream);
    });
    upstream.on("error", () => clientSocket.destroy());
    clientSocket.on("error", () => upstream.destroy());
  });
  const proxyPort = await listen(t, proxy);

  const archives = {
    [currentTarget]: {
      url: `https://127.0.0.1:${originPort}/binary`,
      sha256: sha256(fakeBinary),
    },
  };
  const proxyUrl = `http://127.0.0.1:${proxyPort}`;

  const viaProxy = makePackage(t, archives);
  const proxied = await runNode([viaProxy.launcher, "one"], {
    env: {
      HTTPS_PROXY: proxyUrl,
      NO_PROXY: "",
      NODE_TLS_REJECT_UNAUTHORIZED: "0",
    },
  });
  assert.equal(proxied.status, 7, proxied.stderr);
  assert.equal(proxied.stdout, "one\n");
  assert.equal(proxyHits, 1);
  assert.equal(originHits, 1);

  const direct = makePackage(t, archives);
  const bypassed = await runNode([direct.launcher, "two"], {
    env: {
      HTTPS_PROXY: proxyUrl,
      NO_PROXY: "127.0.0.1",
      NODE_TLS_REJECT_UNAUTHORIZED: "0",
    },
  });
  assert.equal(bypassed.status, 7, bypassed.stderr);
  assert.equal(bypassed.stdout, "two\n");
  assert.equal(proxyHits, 1);
  assert.equal(originHits, 2);
});

test("targetFor maps supported platforms and rejects others", () => {
  const { targetFor } = require("./lib");

  assert.equal(targetFor("linux", "x64"), "linux-x64");
  assert.equal(targetFor("linux", "arm64"), "linux-arm64");
  assert.equal(targetFor("darwin", "x64"), "darwin-x64");
  assert.equal(targetFor("darwin", "arm64"), "darwin-arm64");
  assert.equal(targetFor("win32", "x64"), undefined);
  assert.equal(targetFor("linux", "ia32"), undefined);
});

test("package manifest is consistent", () => {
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
  assert.deepEqual(root.files, [
    "bin/update-all.js",
    "bin/install.js",
    "bin/lib.js",
  ]);
  assert.deepEqual(root.scripts, { postinstall: "node bin/install.js" });
  assert.deepEqual(root.os, ["linux", "darwin"]);
  assert.deepEqual(root.cpu, ["x64", "arm64"]);
  assert.deepEqual(root.engines, { node: ">=20" });
  assert.deepEqual(root.dependencies, {
    "https-proxy-agent": "7.0.6",
    "proxy-from-env": "1.1.0",
  });
  assert.equal(root.optionalDependencies, undefined);
  assert.deepEqual(root.archives, {});
  assert.equal(fs.existsSync(path.join(repoRoot, "npm")), false);
});
