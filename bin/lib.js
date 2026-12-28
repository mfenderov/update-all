"use strict";

const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const https = require("node:https");
const path = require("node:path");
const { pipeline } = require("node:stream/promises");
const { HttpsProxyAgent } = require("https-proxy-agent");
const { getProxyForUrl } = require("proxy-from-env");
const pkg = require("../package.json");

const TARGETS = new Set([
  "linux-x64",
  "linux-arm64",
  "darwin-x64",
  "darwin-arm64",
]);
const MAX_REDIRECTS = 10;
const TIMEOUT_MS = 300000;

function targetFor(platform, arch) {
  const target = `${platform}-${arch}`;
  return TARGETS.has(target) ? target : undefined;
}

function agentFor(url) {
  const proxy = getProxyForUrl(url);
  if (!proxy) {
    return undefined;
  }
  const { protocol } = new URL(proxy);
  if (protocol !== "http:" && protocol !== "https:") {
    throw new Error(`unsupported proxy protocol ${protocol}`);
  }
  return new HttpsProxyAgent(proxy);
}

function open(url, redirectsLeft = MAX_REDIRECTS) {
  return new Promise((resolve, reject) => {
    const parsed = new URL(url);
    const mod = parsed.protocol === "https:" ? https : http;
    const options = {
      headers: { "User-Agent": `${pkg.name}/${pkg.version}` },
    };
    if (parsed.protocol === "https:") {
      try {
        options.agent = agentFor(parsed);
      } catch (err) {
        reject(new Error(`download failed: ${err.message}`));
        return;
      }
    }

    const req = mod.get(parsed, options, (res) => {
      const { statusCode, headers } = res;
      if (statusCode >= 300 && statusCode < 400 && headers.location) {
        res.resume();
        if (redirectsLeft <= 0) {
          reject(new Error(`download failed: too many redirects for ${url}`));
          return;
        }
        const next = new URL(headers.location, parsed).toString();
        open(next, redirectsLeft - 1).then(resolve, reject);
        return;
      }
      if (statusCode !== 200) {
        res.resume();
        reject(
          new Error(
            `download failed: HTTP ${statusCode} ${res.statusMessage} for ${url}`
          )
        );
        return;
      }
      resolve(res);
    });
    req.setTimeout(TIMEOUT_MS, () => {
      req.destroy(new Error(`timed out fetching ${url}`));
    });
    req.on("error", (err) => {
      reject(new Error(`download failed: ${err.message}`));
    });
  });
}

async function download(url, dest) {
  const res = await open(url);
  try {
    await pipeline(res, fs.createWriteStream(dest));
  } catch (err) {
    throw new Error(`download failed: ${err.message}`);
  }
}

function verifyChecksum(file, archive) {
  const actual = crypto
    .createHash("sha256")
    .update(fs.readFileSync(file))
    .digest("hex");
  if (actual !== archive.sha256.toLowerCase()) {
    throw new Error(
      `checksum mismatch for ${archive.url}: expected ${archive.sha256}, got ${actual}`
    );
  }
}

async function downloadVerified(archive, dest) {
  const dir = path.dirname(dest);
  fs.mkdirSync(dir, { recursive: true });
  const tmp = path.join(dir, `.update-all-${process.pid}-${Date.now()}.tmp`);
  try {
    await download(archive.url, tmp);
    verifyChecksum(tmp, archive);
    fs.chmodSync(tmp, 0o755);
    fs.renameSync(tmp, dest);
  } finally {
    fs.rmSync(tmp, { force: true });
  }
}

async function ensureBinary() {
  const target = targetFor(process.platform, process.arch);
  if (!target) {
    throw new Error(`unsupported platform ${process.platform}-${process.arch}`);
  }
  const dest = path.join(__dirname, target, "update-all");
  if (fs.existsSync(dest)) {
    return dest;
  }
  const archive = pkg.archives && pkg.archives[target];
  if (!archive || !archive.url || !archive.sha256) {
    throw new Error(`no release archive for ${target} in package.json`);
  }
  await downloadVerified(archive, dest);
  return dest;
}

async function install() {
  if (!pkg.archives || Object.keys(pkg.archives).length === 0) {
    return null;
  }
  return ensureBinary();
}

module.exports = { ensureBinary, install, targetFor };
