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
import { resolve } from "node:path";
import { describe, it } from "node:test";
import { MAX_BUNDLE_BYTES, runSmokeChecks } from "@danicat/mcp-app-kit-ui/smoke";

const APP_HTML_PATH = resolve(import.meta.dirname, "dist/index.html");

describe("Dreams MCP App dist/index.html smoke checks", () => {
  it("passes Tier 1 static audit with zero errors and Tier 2 browser check without false-green", async () => {
    const result = await runSmokeChecks(APP_HTML_PATH, {
      requireSettingsDialog: true,
    });

    assert.equal(
      result.audit.ok,
      true,
      `Static audit failed:\n${JSON.stringify(result.audit.issues, null, 2)}`,
    );
    assert.equal(result.audit.issues.length, 0);
    assert.ok(result.audit.byteSize > 0 && result.audit.byteSize <= MAX_BUNDLE_BYTES);
    assert.equal(result.ok, true);

    assert.ok(
      result.browser.status === "passed" || result.browser.status === "skipped",
      `Expected browser status "passed" or "skipped", got "${result.browser.status}": ${result.browser.details.join("; ")}`,
    );
    if (result.browser.status === "passed") {
      assert.equal(result.browser.executed, true);
      assert.equal(result.browser.kind, "playwright");
    } else {
      assert.equal(result.browser.executed, false);
      assert.equal(result.browser.kind, "none");
      assert.ok(result.browser.reason && result.browser.reason.length > 0);
    }
  });
});
