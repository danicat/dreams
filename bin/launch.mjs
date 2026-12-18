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
import os from "node:os";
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
const IGNORABLE_PRUNE_CODES = new Set(["ENOENT", "EBUSY", "EPERM"]);
const RACE_RENAME_CODES = new Set(["EEXIST", "EPERM", "EBUSY"]);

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
  const name = String(parsed.name || "dreams").trim() || "dreams";
  const version = String(parsed.version || "").trim();
  if (!version) {
    throw new Error(`Missing version in ${manifestPath}`);
  }
  const repoURL = String(parsed.repository || "https://github.com/danicat/dreams").trim();
  const match = repoURL.match(/github\.com[:/]([^/]+\/[^/.]+)(?:\.git)?\/?$/i);
  const repoSlug = match ? match[1] : "danicat/dreams";
  return { name, version, repoSlug, repoURL };
}

function cleanEnvDir(val) {
  const s = String(val || "").trim();
  if (!s || /^\$\{.+\}$/.test(s)) {
    return "";
  }
  return s;
}

export function resolveCacheDir({
  pluginName = "dreams",
  env = process.env,
  platform = process.platform,
  homeDir = os.homedir(),
} = {}) {
  const pluginData = cleanEnvDir(env?.PLUGIN_DATA);
  if (pluginData) {
    return path.join(pluginData, "bin");
  }
  if (platform === "darwin") {
    return path.join(homeDir, "Library", "Caches", pluginName, "bin");
  }
  if (platform === "win32") {
    const localAppData = cleanEnvDir(env?.LOCALAPPDATA) || path.join(homeDir, "AppData", "Local");
    return path.join(localAppData, pluginName, "Cache", "bin");
  }
  const xdgCache = cleanEnvDir(env?.XDG_CACHE_HOME) || path.join(homeDir, ".cache");
  return path.join(xdgCache, pluginName, "bin");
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

export function findDevBinary(pluginRoot, { goos, goarch, ext, platform = process.platform }) {
  const binDir = path.join(pluginRoot, "bin");
  const candidates = [
    path.join(binDir, `dreams${ext}`),
    path.join(binDir, `dreams-${goos}-${goarch}${ext}`),
  ];
  for (const candidate of candidates) {
    if (isRunnableFile(candidate, platform)) {
      return candidate;
    }
  }
  return null;
}

export function pruneOldVersionedBinaries(
  cacheDir,
  keepName,
  { goos, goarch, ext },
  { readdirFn = fs.readdirSync, unlinkFn = fs.unlinkSync } = {}
) {
  const suffix = `-${goos}-${goarch}${ext}`;
  let entries;
  try {
    entries = readdirFn(cacheDir);
  } catch (err) {
    if (err && IGNORABLE_PRUNE_CODES.has(err.code)) return;
    return;
  }
  for (const entry of entries) {
    if (entry !== keepName && entry.startsWith("dreams-v") && entry.endsWith(suffix)) {
      try {
        unlinkFn(path.join(cacheDir, entry));
      } catch (err) {
        if (err && IGNORABLE_PRUNE_CODES.has(err.code)) {
          continue;
        }
        throw err;
      }
    }
  }
}

function fileMatchesHash(filePath, expectedHash) {
  try {
    const bytes = fs.readFileSync(filePath);
    const actualHash = crypto.createHash("sha256").update(bytes).digest("hex");
    return actualHash === expectedHash;
  } catch {
    return false;
  }
}

export async function ensureBinary({
  pluginRoot,
  cacheDir = "",
  env = process.env,
  homeDir = os.homedir(),
  platform = process.platform,
  arch = process.arch,
  fetchImpl = globalThis.fetch,
  stderr = process.stderr,
  releaseBaseURL = "",
  renameFn = fs.renameSync,
} = {}) {
  const plat = resolvePlatform(platform, arch);
  const meta = readPluginMeta(pluginRoot);

  // 1. Local dev override (strictly read-only check under PLUGIN_ROOT/bin).
  const devBin = findDevBinary(pluginRoot, { ...plat, platform });
  if (devBin) {
    return devBin;
  }

  // 2. Writable cache directory (PLUGIN_DATA/bin or OS user cache dir; never PLUGIN_ROOT).
  const resolvedCacheDir =
    cacheDir ||
    resolveCacheDir({
      pluginName: meta.name,
      env,
      platform,
      homeDir,
    });

  // 3. Version-matched cache hit.
  const destName = `dreams-v${meta.version}-${plat.goos}-${plat.goarch}${plat.ext}`;
  const destPath = path.join(resolvedCacheDir, destName);
  if (isRunnableFile(destPath, platform)) {
    pruneOldVersionedBinaries(resolvedCacheDir, destName, plat);
    return destPath;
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

  fs.mkdirSync(resolvedCacheDir, { recursive: true });
  const rand = crypto.randomBytes(6).toString("hex");
  const tmpPath = path.join(resolvedCacheDir, `.${destName}.tmp-${process.pid}-${rand}`);

  try {
    fs.writeFileSync(tmpPath, bytes, { mode: platform === "win32" ? 0o666 : 0o755 });
    if (platform !== "win32") {
      fs.chmodSync(tmpPath, 0o755);
    }
    try {
      renameFn(tmpPath, destPath);
    } catch (renameErr) {
      if (
        renameErr &&
        RACE_RENAME_CODES.has(renameErr.code) &&
        isRunnableFile(destPath, platform) &&
        fileMatchesHash(destPath, expectedHash)
      ) {
        try {
          fs.unlinkSync(tmpPath);
        } catch {
          // Ignore temp cleanup error after verified concurrent win.
        }
      } else {
        throw renameErr;
      }
    }
    if (platform !== "win32") {
      try {
        fs.chmodSync(destPath, 0o755);
      } catch {
        // Ignore if another concurrent process already set mode or owns the file.
      }
    }
  } catch (err) {
    try {
      fs.unlinkSync(tmpPath);
    } catch {
      // Ignore temp cleanup error.
    }
    throw err;
  }

  pruneOldVersionedBinaries(resolvedCacheDir, destName, plat);
  return destPath;
}

async function main() {
  const scriptDir = path.dirname(fileURLToPath(import.meta.url));
  const pluginRoot =
    cleanEnvDir(process.env.DREAMS_PLUGIN_ROOT) ||
    cleanEnvDir(process.env.PLUGIN_ROOT) ||
    path.resolve(scriptDir, "..");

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
