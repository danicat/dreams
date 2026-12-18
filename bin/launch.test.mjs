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

import assert from "node:assert/strict";
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";

import {
  ensureBinary,
  parseChecksums,
  pruneOldVersionedBinaries,
  readPluginMeta,
  resolveCacheDir,
  resolvePlatform,
} from "./launch.mjs";

function makeTempPlugin(version = "0.1.2") {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "dreams-launch-test-"));
  fs.mkdirSync(path.join(dir, "bin"), { recursive: true });
  fs.writeFileSync(
    path.join(dir, "plugin.json"),
    JSON.stringify({
      name: "dreams",
      version,
      repository: "https://github.com/danicat/dreams",
    })
  );
  return dir;
}

function chmodRecursive(dir, dirMode, fileMode) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      chmodRecursive(full, dirMode, fileMode);
    } else {
      fs.chmodSync(full, fileMode);
    }
  }
  fs.chmodSync(dir, dirMode);
}

function cleanupTempDir(dir) {
  if (!dir || !fs.existsSync(dir)) return;
  try {
    chmodRecursive(dir, 0o755, 0o644);
  } catch {
    // Best-effort restore before deletion.
  }
  fs.rmSync(dir, { recursive: true, force: true });
}

function sha256(buf) {
  return crypto.createHash("sha256").update(buf).digest("hex");
}

function nullStderr() {
  const chunks = [];
  return {
    write(chunk) {
      chunks.push(String(chunk));
    },
    text() {
      return chunks.join("");
    },
  };
}

test("resolvePlatform maps darwin, linux, and win32 cleanly", () => {
  assert.deepEqual(resolvePlatform("darwin", "arm64"), {
    goos: "darwin",
    goarch: "arm64",
    ext: "",
    assetName: "dreams-darwin-arm64",
    targetKey: "darwin/arm64",
  });
  assert.deepEqual(resolvePlatform("win32", "x64"), {
    goos: "windows",
    goarch: "amd64",
    ext: ".exe",
    assetName: "dreams-windows-amd64.exe",
    targetKey: "windows/amd64",
  });
});

test("resolveCacheDir prioritizes PLUGIN_DATA and falls back to OS user cache dirs", () => {
  assert.equal(
    resolveCacheDir({
      pluginName: "dreams",
      env: { PLUGIN_DATA: "/data/dreams" },
      platform: "darwin",
      homeDir: "/Users/alice",
    }),
    path.join("/data/dreams", "bin")
  );
  // Unexpanded host placeholder must fall back cleanly.
  assert.equal(
    resolveCacheDir({
      pluginName: "dreams",
      env: { PLUGIN_DATA: "${PLUGIN_DATA}" },
      platform: "darwin",
      homeDir: "/Users/alice",
    }),
    path.join("/Users/alice", "Library", "Caches", "dreams", "bin")
  );
  assert.equal(
    resolveCacheDir({
      pluginName: "dreams",
      env: { XDG_CACHE_HOME: "/home/alice/.xdg-cache" },
      platform: "linux",
      homeDir: "/home/alice",
    }),
    path.join("/home/alice/.xdg-cache", "dreams", "bin")
  );
  assert.equal(
    resolveCacheDir({
      pluginName: "dreams",
      env: {},
      platform: "linux",
      homeDir: "/home/alice",
    }),
    path.join("/home/alice", ".cache", "dreams", "bin")
  );
  assert.equal(
    resolveCacheDir({
      pluginName: "dreams",
      env: { LOCALAPPDATA: "C:\\Users\\alice\\AppData\\Local" },
      platform: "win32",
      homeDir: "C:\\Users\\alice",
    }),
    path.join("C:\\Users\\alice\\AppData\\Local", "dreams", "Cache", "bin")
  );
});

test("parseChecksums parses standard sha256sum lines", () => {
  const hash = "a".repeat(64);
  const map = parseChecksums(`${hash}  dreams-darwin-arm64\n${hash} *dreams-windows-amd64.exe\n`);
  assert.equal(map.get("dreams-darwin-arm64"), hash);
  assert.equal(map.get("dreams-windows-amd64.exe"), hash);
});

test("readPluginMeta extracts name, version, and GitHub slug", () => {
  const dir = makeTempPlugin("0.2.3");
  try {
    const meta = readPluginMeta(dir);
    assert.equal(meta.name, "dreams");
    assert.equal(meta.version, "0.2.3");
    assert.equal(meta.repoSlug, "danicat/dreams");
  } finally {
    cleanupTempDir(dir);
  }
});

test("ensureBinary prefers local dev binary in read-only PLUGIN_ROOT without network", async () => {
  const rootDir = makeTempPlugin("0.1.2");
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), "dreams-data-test-"));
  try {
    const devBin = path.join(rootDir, "bin", "dreams");
    fs.writeFileSync(devBin, "#!/bin/sh\necho ok\n", { mode: 0o755 });
    chmodRecursive(rootDir, 0o555, 0o555);

    let fetched = false;
    const resolved = await ensureBinary({
      pluginRoot: rootDir,
      env: { PLUGIN_DATA: dataDir },
      platform: "darwin",
      arch: "arm64",
      fetchImpl: async () => {
        fetched = true;
        throw new Error("should not fetch");
      },
      stderr: nullStderr(),
    });
    assert.equal(resolved, devBin);
    assert.equal(fetched, false);
    assert.equal(fs.existsSync(path.join(dataDir, "bin")), false);
  } finally {
    cleanupTempDir(rootDir);
    cleanupTempDir(dataDir);
  }
});

test("ensureBinary downloads into PLUGIN_DATA/bin while PLUGIN_ROOT is strictly read-only, caches, and prunes old versions", async () => {
  const rootDir = makeTempPlugin("0.1.3");
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), "dreams-data-test-"));
  try {
    // Seed an older versioned binary in PLUGIN_DATA/bin and lock PLUGIN_ROOT read-only.
    fs.mkdirSync(path.join(dataDir, "bin"), { recursive: true });
    const stalePath = path.join(dataDir, "bin", "dreams-v0.0.0-linux-amd64");
    fs.writeFileSync(stalePath, "old", { mode: 0o755 });
    chmodRecursive(rootDir, 0o555, 0o444);

    const payload = Buffer.from("#!/bin/sh\necho v0.1.3\n");
    const digest = sha256(payload);
    const stderr = nullStderr();
    const calls = [];

    const resolved = await ensureBinary({
      pluginRoot: rootDir,
      env: { PLUGIN_DATA: dataDir },
      platform: "linux",
      arch: "x64",
      stderr,
      fetchImpl: async (url) => {
        calls.push(url);
        if (url.endsWith("/checksums.txt")) {
          return new Response(`${digest}  dreams-linux-amd64\n`, { status: 200 });
        }
        if (url.endsWith("/dreams-linux-amd64")) {
          return new Response(payload, { status: 200 });
        }
        return new Response("not found", { status: 404 });
      },
    });

    const expectedDest = path.join(dataDir, "bin", "dreams-v0.1.3-linux-amd64");
    assert.equal(resolved, expectedDest);
    assert.deepEqual(fs.readFileSync(expectedDest), payload);
    assert.equal(fs.existsSync(stalePath), false, "older versioned binary in PLUGIN_DATA/bin should be pruned");
    assert.deepEqual(fs.readdirSync(path.join(rootDir, "bin")), [], "PLUGIN_ROOT/bin must remain untouched");
    assert.match(stderr.text(), /downloading dreams-linux-amd64 \(v0\.1\.3\)/);
    assert.deepEqual(calls, [
      "https://github.com/danicat/dreams/releases/download/v0.1.3/checksums.txt",
      "https://github.com/danicat/dreams/releases/download/v0.1.3/dreams-linux-amd64",
    ]);

    // Second call uses cached versioned binary with zero network calls.
    const resolvedCached = await ensureBinary({
      pluginRoot: rootDir,
      env: { PLUGIN_DATA: dataDir },
      platform: "linux",
      arch: "x64",
      stderr,
      fetchImpl: async () => {
        throw new Error("should use cache");
      },
    });
    assert.equal(resolvedCached, expectedDest);
  } finally {
    cleanupTempDir(rootDir);
    cleanupTempDir(dataDir);
  }
});

test("ensureBinary falls back to OS user cache dir when PLUGIN_DATA is unset and PLUGIN_ROOT is read-only", async () => {
  const rootDir = makeTempPlugin("0.1.3");
  const fakeHome = fs.mkdtempSync(path.join(os.tmpdir(), "dreams-home-test-"));
  try {
    chmodRecursive(rootDir, 0o555, 0o444);
    const payload = Buffer.from("#!/bin/sh\necho fallback\n");
    const digest = sha256(payload);

    const resolved = await ensureBinary({
      pluginRoot: rootDir,
      env: {},
      homeDir: fakeHome,
      platform: "darwin",
      arch: "arm64",
      stderr: nullStderr(),
      fetchImpl: async (url) => {
        if (url.endsWith("/checksums.txt")) {
          return new Response(`${digest}  dreams-darwin-arm64\n`, { status: 200 });
        }
        return new Response(payload, { status: 200 });
      },
    });

    const expectedDest = path.join(fakeHome, "Library", "Caches", "dreams", "bin", "dreams-v0.1.3-darwin-arm64");
    assert.equal(resolved, expectedDest);
    assert.deepEqual(fs.readFileSync(expectedDest), payload);
    assert.deepEqual(fs.readdirSync(path.join(rootDir, "bin")), []);
  } finally {
    cleanupTempDir(rootDir);
    cleanupTempDir(fakeHome);
  }
});

test("ensureBinary fails fast on SHA-256 mismatch and leaves no temp file or binary behind", async () => {
  const rootDir = makeTempPlugin("0.1.3");
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), "dreams-data-test-"));
  try {
    chmodRecursive(rootDir, 0o555, 0o444);
    await assert.rejects(
      () =>
        ensureBinary({
          pluginRoot: rootDir,
          env: { PLUGIN_DATA: dataDir },
          platform: "darwin",
          arch: "arm64",
          stderr: nullStderr(),
          fetchImpl: async (url) => {
            if (url.endsWith("/checksums.txt")) {
              return new Response(`${"0".repeat(64)}  dreams-darwin-arm64\n`, { status: 200 });
            }
            return new Response(Buffer.from("tampered"), { status: 200 });
          },
        }),
      /SHA-256 mismatch/
    );
    assert.equal(fs.existsSync(path.join(dataDir, "bin")), false);
  } finally {
    cleanupTempDir(rootDir);
    cleanupTempDir(dataDir);
  }
});

test("ensureBinary tolerates concurrent rename EBUSY/EEXIST when verified target already exists", async () => {
  const rootDir = makeTempPlugin("0.1.3");
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), "dreams-data-test-"));
  try {
    const payload = Buffer.from("#!/bin/sh\necho winner\n");
    const digest = sha256(payload);
    const cacheBin = path.join(dataDir, "bin");
    const expectedDest = path.join(cacheBin, "dreams-v0.1.3-darwin-arm64");

    const resolved = await ensureBinary({
      pluginRoot: rootDir,
      env: { PLUGIN_DATA: dataDir },
      platform: "darwin",
      arch: "arm64",
      stderr: nullStderr(),
      fetchImpl: async (url) => {
        if (url.endsWith("/checksums.txt")) {
          return new Response(`${digest}  dreams-darwin-arm64\n`, { status: 200 });
        }
        return new Response(payload, { status: 200 });
      },
      renameFn: (_tmp, dest) => {
        // Simulate another concurrent process winning the rename right before us.
        fs.writeFileSync(dest, payload, { mode: 0o755 });
        const err = new Error("resource busy");
        err.code = "EBUSY";
        throw err;
      },
    });

    assert.equal(resolved, expectedDest);
    // Temp file must have been cleaned up.
    assert.deepEqual(fs.readdirSync(cacheBin), ["dreams-v0.1.3-darwin-arm64"]);
  } finally {
    cleanupTempDir(rootDir);
    cleanupTempDir(dataDir);
  }
});

test("pruneOldVersionedBinaries ignores ENOENT, EBUSY, and EPERM without throwing", () => {
  const attempted = [];
  const codes = ["ENOENT", "EBUSY", "EPERM"];
  let idx = 0;

  assert.doesNotThrow(() => {
    pruneOldVersionedBinaries(
      "/fake/cache/bin",
      "dreams-v0.1.3-darwin-arm64",
      { goos: "darwin", goarch: "arm64", ext: "" },
      {
        readdirFn: () => [
          "dreams-v0.0.1-darwin-arm64",
          "dreams-v0.1.0-darwin-arm64",
          "dreams-v0.1.2-darwin-arm64",
          "dreams-v0.1.3-darwin-arm64",
          "unrelated.txt",
        ],
        unlinkFn: (p) => {
          attempted.push(path.basename(p));
          const err = new Error("busy");
          err.code = codes[idx++];
          throw err;
        },
      }
    );
  });

  assert.deepEqual(attempted, [
    "dreams-v0.0.1-darwin-arm64",
    "dreams-v0.1.0-darwin-arm64",
    "dreams-v0.1.2-darwin-arm64",
  ]);
});

test("ensureBinary fails fast on HTTP error from checksums.txt", async () => {
  const rootDir = makeTempPlugin("9.9.9");
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), "dreams-data-test-"));
  try {
    await assert.rejects(
      () =>
        ensureBinary({
          pluginRoot: rootDir,
          env: { PLUGIN_DATA: dataDir },
          platform: "darwin",
          arch: "arm64",
          stderr: nullStderr(),
          fetchImpl: async () => new Response("not found", { status: 404 }),
        }),
      /HTTP 404/
    );
  } finally {
    cleanupTempDir(rootDir);
    cleanupTempDir(dataDir);
  }
});

test("ensureBinary fails fast on unsupported OS/arch", async () => {
  const rootDir = makeTempPlugin("0.1.2");
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), "dreams-data-test-"));
  try {
    await assert.rejects(
      () =>
        ensureBinary({
          pluginRoot: rootDir,
          env: { PLUGIN_DATA: dataDir },
          platform: "freebsd",
          arch: "riscv64",
          stderr: nullStderr(),
        }),
      /No prebuilt Dreams binary for freebsd\/riscv64/
    );
  } finally {
    cleanupTempDir(rootDir);
    cleanupTempDir(dataDir);
  }
});
