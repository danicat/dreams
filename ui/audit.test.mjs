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
import { readdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { describe, it } from "node:test";

const APP_HTML_PATH = resolve(import.meta.dirname, "dist/index.html");
const SRC_DIR = resolve(import.meta.dirname, "src");
const MAX_BUNDLE_BYTES = 2 * 1024 * 1024;
const BANNED_UI_PATTERNS = [
  /\bpresets\s*:(?!\s*\[\s*\])/s,
  /\bkit-model-preset-btn\b/,
  /\bgemini-(?:[123]\.\d+-[a-z0-9-]+|4-(?:arg|hydro)[a-z0-9-]*)\b/i,
];

describe("Dreams MCP App static bundle audit", () => {
  it("passes browser-free single-file HTML bundle audit within size budget", () => {
    const html = readFileSync(APP_HTML_PATH, "utf8");
    const byteSize = Buffer.byteLength(html, "utf8");
    assert.ok(
      byteSize > 0 && byteSize <= MAX_BUNDLE_BYTES,
      `Expected bundle size in (0, ${MAX_BUNDLE_BYTES}], got ${byteSize} bytes`,
    );
    assert.match(html, /<!doctype html>/i, "Bundle must start with HTML5 doctype");
    assert.match(html, /<style\b/i, "Bundle must inline CSS");
    assert.match(html, /<script\b/i, "Bundle must inline JS");
    assert.doesNotMatch(
      html,
      /<script[^>]+src=/i,
      "Bundle must not reference external scripts under default-src 'none' CSP",
    );
    assert.doesNotMatch(
      html,
      /<link[^>]+rel=["']stylesheet["'][^>]+href=/i,
      "Bundle must not reference external stylesheets under default-src 'none' CSP",
    );
    assert.match(html, /kit-settings-dialog/, "Bundle must include Settings dialog");
    assert.doesNotMatch(
      html,
      /@layer\s+kit\b/,
      "Kit CSS must not be wrapped in @layer kit",
    );
  });

  it("enforces design-language rules: explicit toast tones, opaque tooltips, wordmark header, and zero legacy presets", () => {
    const mainTs = readFileSync(join(SRC_DIR, "main.ts"), "utf8");
    assert.match(mainTs, /function showToast\([^,]+,\s*\w+:\s*AppToastTone\s*[,)]/);
    assert.match(mainTs, /class="dr-wordmark"/, "Zone 1 must render bespoke wordmark");
    assert.doesNotMatch(
      mainTs,
      /class="dr-title"/,
      "Zone 1 must not repeat [App icon] <App Name> beneath host tab bar",
    );

    for (const rel of readdirSync(SRC_DIR, { recursive: true })) {
      if (!/\.(?:ts|css)$/.test(String(rel))) continue;
      const src = readFileSync(join(SRC_DIR, String(rel)), "utf8");
      for (const re of BANNED_UI_PATTERNS) {
        assert.doesNotMatch(src, re, `ui/src/${rel} matched banned pattern ${re}`);
      }
      if (String(rel).endsWith(".ts")) {
        assert.doesNotMatch(
          src,
          /\stitle="/,
          `ui/src/${rel} must use opaque data-kit-tooltip instead of native title="..."`,
        );
      }
    }
  });
});
