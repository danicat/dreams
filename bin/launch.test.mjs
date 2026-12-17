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

import { ensureBinary, parseChecksums, readPluginMeta, resolvePlatform } from "./launch.mjs";

function makeTempPlugin(version = "0.1.1") {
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

test("parseChecksums parses standard sha256sum lines", () => {
  const hash = "a".repeat(64);
  const map = parseChecksums(`${hash}  dreams-darwin-arm64\n${hash} *dreams-windows-amd64.exe\n`);
  assert.equal(map.get("dreams-darwin-arm64"), hash);
  assert.equal(map.get("dreams-windows-amd64.exe"), hash);
});

test("readPluginMeta extracts version and GitHub slug", () => {
  const dir = makeTempPlugin("0.2.3");
  try {
    const meta = readPluginMeta(dir);
    assert.equal(meta.version, "0.2.3");
    assert.equal(meta.repoSlug, "danicat/dreams");
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("ensureBinary prefers local dev binary without hitting network", async () => {
  const dir = makeTempPlugin("0.1.1");
  try {
    const devBin = path.join(dir, "bin", "dreams");
    fs.writeFileSync(devBin, "#!/bin/sh\necho ok\n", { mode: 0o755 });
    let fetched = false;
    const resolved = await ensureBinary({
      pluginRoot: dir,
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
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("ensureBinary downloads, verifies SHA-256, installs atomically, and prunes older cached version", async () => {
  const dir = makeTempPlugin("0.1.2");
  try {
    const stalePath = path.join(dir, "bin", "dreams-v0.1.1-linux-amd64");
    fs.writeFileSync(stalePath, "old", { mode: 0o755 });

    const payload = Buffer.from("#!/bin/sh\necho v0.1.2\n");
    const digest = sha256(payload);
    const stderr = nullStderr();
    const calls = [];

    const resolved = await ensureBinary({
      pluginRoot: dir,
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

    const expectedDest = path.join(dir, "bin", "dreams-v0.1.2-linux-amd64");
    assert.equal(resolved, expectedDest);
    assert.deepEqual(fs.readFileSync(expectedDest), payload);
    assert.equal(fs.existsSync(stalePath), false, "older versioned binary should be pruned");
    assert.match(stderr.text(), /downloading dreams-linux-amd64 \(v0\.1\.2\)/);
    assert.deepEqual(calls, [
      "https://github.com/danicat/dreams/releases/download/v0.1.2/checksums.txt",
      "https://github.com/danicat/dreams/releases/download/v0.1.2/dreams-linux-amd64",
    ]);

    // Second call uses cached versioned binary with zero network calls.
    const resolvedCached = await ensureBinary({
      pluginRoot: dir,
      platform: "linux",
      arch: "x64",
      stderr,
      fetchImpl: async () => {
        throw new Error("should use cache");
      },
    });
    assert.equal(resolvedCached, expectedDest);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("ensureBinary fails fast on SHA-256 mismatch and leaves no binary behind", async () => {
  const dir = makeTempPlugin("0.1.2");
  try {
    await assert.rejects(
      () =>
        ensureBinary({
          pluginRoot: dir,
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
    assert.deepEqual(fs.readdirSync(path.join(dir, "bin")), []);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("ensureBinary fails fast on HTTP error from checksums.txt", async () => {
  const dir = makeTempPlugin("9.9.9");
  try {
    await assert.rejects(
      () =>
        ensureBinary({
          pluginRoot: dir,
          platform: "darwin",
          arch: "arm64",
          stderr: nullStderr(),
          fetchImpl: async () => new Response("not found", { status: 404 }),
        }),
      /HTTP 404/
    );
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("ensureBinary fails fast on unsupported OS/arch", async () => {
  const dir = makeTempPlugin("0.1.1");
  try {
    await assert.rejects(
      () =>
        ensureBinary({
          pluginRoot: dir,
          platform: "freebsd",
          arch: "riscv64",
          stderr: nullStderr(),
        }),
      /No prebuilt Dreams binary for freebsd\/riscv64/
    );
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
