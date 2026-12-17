#!/usr/bin/env node
// Copyright 2026 Daniela Petruzalek
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

import { spawnSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const SUPPORTED_TARGETS = new Set([
  "darwin/arm64",
  "darwin/amd64",
  "linux/amd64",
  "linux/arm64",
  "windows/amd64",
]);

const DOWNLOAD_TIMEOUT_MS = 60_000;

export function resolvePlatform(platform = process.platform, arch = process.arch) {
  const osMap = { darwin: "darwin", linux: "linux", win32: "windows" };
  const archMap = { arm64: "arm64", x64: "amd64" };
  const goos = osMap[platform] || platform;
  const goarch = archMap[arch] || arch;
  const ext = platform === "win32" ? ".exe" : "";
  const assetName = `dreams-${goos}-${goarch}${ext}`;
  return { goos, goarch, ext, assetName, targetKey: `${goos}/${goarch}` };
}

export function readPluginMeta(pluginRoot) {
  const manifestPath = path.join(pluginRoot, "plugin.json");
  const raw = fs.readFileSync(manifestPath, "utf8");
  const parsed = JSON.parse(raw);
  const version = String(parsed.version || "").trim();
  if (!version) {
    throw new Error(`Missing version in ${manifestPath}`);
  }
  const repoURL = String(parsed.repository || "https://github.com/danicat/dreams").trim();
  const match = repoURL.match(/github\.com[:/]([^/]+\/[^/.]+)(?:\.git)?\/?$/i);
  const repoSlug = match ? match[1] : "danicat/dreams";
  return { version, repoSlug, repoURL };
}

export function parseChecksums(text) {
  const map = new Map();
  for (const line of String(text || "").split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    const match = trimmed.match(/^([0-9a-fA-F]{64})\s+\*?(.+)$/);
    if (match) {
      map.set(path.basename(match[2].trim()), match[1].toLowerCase());
    }
  }
  return map;
}

function isRunnableFile(filePath, platform = process.platform) {
  try {
    const st = fs.statSync(filePath);
    if (!st.isFile()) return false;
    fs.accessSync(filePath, platform === "win32" ? fs.constants.F_OK : fs.constants.X_OK);
    return true;
  } catch {
    return false;
  }
}

export function findExistingBinary(pluginRoot, { goos, goarch, ext, version, platform = process.platform }) {
  const binDir = path.join(pluginRoot, "bin");
  const candidates = [
    path.join(binDir, `dreams${ext}`),
    path.join(binDir, `dreams-v${version}-${goos}-${goarch}${ext}`),
    path.join(binDir, `dreams-${goos}-${goarch}${ext}`),
  ];
  for (const candidate of candidates) {
    if (isRunnableFile(candidate, platform)) {
      return candidate;
    }
  }
  return null;
}

function pruneOldVersionedBinaries(binDir, keepName, { goos, goarch, ext }) {
  const suffix = `-${goos}-${goarch}${ext}`;
  try {
    for (const entry of fs.readdirSync(binDir)) {
      if (entry !== keepName && entry.startsWith("dreams-v") && entry.endsWith(suffix)) {
        try {
          fs.unlinkSync(path.join(binDir, entry));
        } catch {
          // Best-effort cleanup of stale versioned binaries.
        }
      }
    }
  } catch {
    // Ignore read errors during cleanup.
  }
}

export async function ensureBinary({
  pluginRoot,
  platform = process.platform,
  arch = process.arch,
  fetchImpl = globalThis.fetch,
  stderr = process.stderr,
  releaseBaseURL = "",
} = {}) {
  const plat = resolvePlatform(platform, arch);
  const meta = readPluginMeta(pluginRoot);

  const existing = findExistingBinary(pluginRoot, {
    ...plat,
    version: meta.version,
    platform,
  });
  if (existing) {
    return existing;
  }

  if (!SUPPORTED_TARGETS.has(plat.targetKey)) {
    throw new Error(
      `No prebuilt Dreams binary for ${plat.targetKey}. ` +
        `Build from source with: go build -o "${path.join(pluginRoot, "bin", `dreams${plat.ext}`)}" ./cmd/dreams`
    );
  }

  if (typeof fetchImpl !== "function") {
    throw new Error("Node.js 18+ with built-in fetch is required to download the Dreams binary.");
  }

  const baseURL = (
    releaseBaseURL || `https://github.com/${meta.repoSlug}/releases/download/v${meta.version}`
  ).replace(/\/+$/, "");

  const checksumsURL = `${baseURL}/checksums.txt`;
  const checksumsRes = await fetchImpl(checksumsURL, {
    redirect: "follow",
    signal: AbortSignal.timeout(DOWNLOAD_TIMEOUT_MS),
  });
  if (!checksumsRes.ok) {
    throw new Error(
      `Failed to fetch ${checksumsURL} (HTTP ${checksumsRes.status}). ` +
        `Verify release v${meta.version} exists or build locally with: go build -o "${path.join(pluginRoot, "bin", `dreams${plat.ext}`)}" ./cmd/dreams`
    );
  }
  const checksums = parseChecksums(await checksumsRes.text());
  const expectedHash = checksums.get(plat.assetName);
  if (!expectedHash) {
    throw new Error(`Checksum entry for ${plat.assetName} not found in ${checksumsURL}.`);
  }

  stderr.write(`Dreams: downloading ${plat.assetName} (v${meta.version})...\n`);
  const assetURL = `${baseURL}/${plat.assetName}`;
  const assetRes = await fetchImpl(assetURL, {
    redirect: "follow",
    signal: AbortSignal.timeout(DOWNLOAD_TIMEOUT_MS),
  });
  if (!assetRes.ok) {
    throw new Error(`Failed to download ${assetURL} (HTTP ${assetRes.status}).`);
  }

  const bytes = Buffer.from(await assetRes.arrayBuffer());
  const actualHash = crypto.createHash("sha256").update(bytes).digest("hex");
  if (actualHash !== expectedHash) {
    throw new Error(
      `SHA-256 mismatch for ${plat.assetName}: expected ${expectedHash}, got ${actualHash}. Refusing to install unverified binary.`
    );
  }

  const binDir = path.join(pluginRoot, "bin");
  fs.mkdirSync(binDir, { recursive: true });
  const destName = `dreams-v${meta.version}-${plat.goos}-${plat.goarch}${plat.ext}`;
  const destPath = path.join(binDir, destName);
  const tmpPath = path.join(binDir, `.${destName}.tmp-${process.pid}-${Date.now()}`);

  try {
    fs.writeFileSync(tmpPath, bytes, { mode: platform === "win32" ? 0o666 : 0o755 });
    if (platform !== "win32") {
      fs.chmodSync(tmpPath, 0o755);
    }
    fs.renameSync(tmpPath, destPath);
  } catch (err) {
    try {
      fs.unlinkSync(tmpPath);
    } catch {
      // Ignore temp cleanup error.
    }
    throw err;
  }

  pruneOldVersionedBinaries(binDir, destName, plat);
  return destPath;
}

async function main() {
  const scriptDir = path.dirname(fileURLToPath(import.meta.url));
  const pluginRoot =
    process.env.DREAMS_PLUGIN_ROOT || process.env.PLUGIN_ROOT || path.resolve(scriptDir, "..");

  let target;
  try {
    target = await ensureBinary({ pluginRoot });
  } catch (err) {
    process.stderr.write(`Dreams bootstrap failed: ${err instanceof Error ? err.message : String(err)}\n`);
    process.exit(1);
  }

  const result = spawnSync(target, process.argv.slice(2), { stdio: "inherit" });
  if (result.error) {
    process.stderr.write(`Failed to launch Dreams (${target}): ${result.error.message}\n`);
    process.exit(1);
  }
  process.exit(result.status ?? 1);
}

function isDirectExecution() {
  if (!process.argv[1]) return false;
  try {
    return (
      fs.realpathSync(fileURLToPath(import.meta.url)) ===
      fs.realpathSync(path.resolve(process.argv[1]))
    );
  } catch {
    return path.resolve(fileURLToPath(import.meta.url)) === path.resolve(process.argv[1]);
  }
}

if (isDirectExecution()) {
  await main();
}
