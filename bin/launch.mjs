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
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const scriptDir = path.dirname(fileURLToPath(import.meta.url));
const pluginRoot = process.env.DREAMS_PLUGIN_ROOT || process.env.PLUGIN_ROOT || path.resolve(scriptDir, "..");

const osMap = { darwin: "darwin", linux: "linux", win32: "windows" };
const archMap = { arm64: "arm64", x64: "amd64" };
const goos = osMap[process.platform] || process.platform;
const goarch = archMap[process.arch] || process.arch;
const ext = process.platform === "win32" ? ".exe" : "";

const candidates = [
  path.join(pluginRoot, "bin", `dreams-${goos}-${goarch}${ext}`),
  path.join(pluginRoot, "bin", `dreams${ext}`),
];

let target = candidates.find((p) => {
  try {
    fs.accessSync(p, fs.constants.X_OK);
    return true;
  } catch {
    return false;
  }
});

if (!target) {
  target = `dreams${ext}`;
}

const result = spawnSync(target, process.argv.slice(2), { stdio: "inherit" });
if (result.error) {
  if (result.error.code === "ENOENT") {
    process.stderr.write(
      `Dreams binary not found.\nChecked:\n` +
        candidates.map((c) => `  - ${c}\n`).join("") +
        `  - ${target} on PATH\n\n` +
        `Install with:\n  go install github.com/danicat/dreams/cmd/dreams@latest\n` +
        `Or build into the plugin directory:\n  go build -o "${candidates[1]}" ./cmd/dreams\n`
    );
  } else {
    process.stderr.write(`Failed to launch Dreams (${target}): ${result.error.message}\n`);
  }
  process.exit(1);
}

process.exit(result.status ?? 1);
