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
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, it } from "node:test";
import { auditHtmlBundle, MAX_BUNDLE_BYTES } from "@danicat/mcp-app-kit-ui/smoke";

const APP_HTML_PATH = resolve(import.meta.dirname, "dist/index.html");

describe("Dreams MCP App static bundle audit", () => {
  it("passes zero-browser Tier 1 HTML bundle audit within size budget", () => {
    const html = readFileSync(APP_HTML_PATH, "utf8");
    const report = auditHtmlBundle(html, {
      requireSettingsDialog: true,
      forbidLayeredKit: true,
    });
    assert.equal(
      report.ok,
      true,
      `Static audit failed:\n${JSON.stringify(report.issues, null, 2)}`,
    );
    assert.equal(report.issues.length, 0);
    assert.ok(report.byteSize > 0 && report.byteSize <= MAX_BUNDLE_BYTES);
  });
});
