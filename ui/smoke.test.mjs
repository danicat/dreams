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
import { mkdirSync, readFileSync } from "node:fs";
import http from "node:http";
import { resolve } from "node:path";
import { describe, it } from "node:test";
import {
  detectChromiumExecutable,
  MAX_BUNDLE_BYTES,
  runSmokeChecks,
} from "@danicat/mcp-app-kit-ui/smoke";

const APP_HTML_PATH = resolve(import.meta.dirname, "dist/index.html");
const REQUIRE_BROWSER = process.env.REQUIRE_BROWSER === "1";
const SCREENSHOTS_DIR = process.env.SMOKE_SCREENSHOTS_DIR
  ? resolve(process.env.SMOKE_SCREENSHOTS_DIR)
  : undefined;

describe("Dreams MCP App dist/index.html smoke checks", () => {
  it("passes Tier 1 static audit and Tier 2 standalone Chromium checks with lazy App AI auth", async () => {
    const result = await runSmokeChecks(APP_HTML_PATH, {
      requireSettingsDialog: true,
      forbidLayeredKit: true,
      requireBrowser: REQUIRE_BROWSER,
      screenshotsDir: SCREENSHOTS_DIR,
      screenshotPrefix: "dreams",
      viewports: [
        { width: 420, height: 780 },
        { width: 1120, height: 820 },
      ],
      themes: ["light", "dark"],
      interactions: [
        {
          name: "frame-1-insights-default-no-auth-wall",
          click: 'button[data-action="tab-insights"]',
          expectVisible: 'button[data-action="tab-insights"][aria-selected="true"]',
          expectHidden: "dialog.kit-auth-dialog",
        },
        {
          name: "switch-to-episodes",
          click: 'button[data-action="tab-episodes"]',
          expectVisible: 'button[data-action="tab-episodes"][aria-selected="true"]',
        },
        {
          name: "switch-to-atlas",
          click: 'button[data-action="tab-atlas"]',
          expectVisible: 'button[data-action="tab-atlas"][aria-selected="true"]',
        },
        {
          name: "switch-to-skills",
          click: 'button[data-action="tab-skills"]',
          expectVisible: 'main.dr-canvas',
          expectText: "Saved Skill Drafts",
        },
        {
          name: "switch-to-routine",
          click: 'button[data-action="tab-routine"]',
          expectVisible: 'button[data-action="run-all"]',
          expectText: "Run routine",
        },
        {
          name: "lazy-auth-on-run-routine",
          click: 'button[data-action="run-all"]',
          expectVisible: "dialog.kit-auth-dialog",
          expectText: "Configure App AI",
        },
        {
          name: "auth-switch-to-api-key-tab",
          click: "#kit-auth-tab-apikey",
          expectVisible: "#kit-auth-panel-apikey",
          expectText: "Credentials file",
        },
        {
          name: "auth-switch-to-enterprise-tab",
          click: "#kit-auth-tab-enterprise",
          expectVisible: "#kit-auth-panel-enterprise",
          expectText: "Project ID",
        },
        {
          name: "auth-dismiss-returns-to-workspace",
          click: "dialog.kit-auth-dialog .kit-auth-header button.kit-btn-ghost",
          expectHidden: "dialog.kit-auth-dialog",
          expectVisible: 'button[data-action="run-all"]',
        },
        {
          name: "open-settings-general-only",
          click: 'button[aria-label="Settings"]',
          expectVisible: "dialog.kit-settings-dialog",
          expectHidden: ".kit-settings-scope-bar",
          expectText: "App AI",
        },
        {
          name: "settings-toggle-dark-appearance",
          click: 'button[data-action="set-theme-pref"][data-theme-pref="dark"]',
          expectVisible:
            'button[data-action="set-theme-pref"][data-theme-pref="dark"][aria-pressed="true"]',
        },
        {
          name: "close-settings-dialog",
          click: 'button[aria-label="Close settings"]',
          expectHidden: "dialog.kit-settings-dialog",
        },
      ],
      captureStates: [
        {
          name: "insights",
          viewport: { width: 1120, height: 820 },
          themes: ["light", "dark"],
        },
        {
          name: "routine",
          click: 'button[data-action="tab-routine"]',
          viewport: { width: 1120, height: 820 },
          themes: ["light", "dark"],
        },
        {
          name: "auth-lazy",
          setupScript: 'document.querySelector(\'button[data-action="tab-routine"]\')?.click();',
          click: 'button[data-action="run-all"]',
          viewport: { width: 1120, height: 820 },
          themes: ["light", "dark"],
        },
        {
          name: "settings",
          click: 'button[aria-label="Settings"]',
          viewport: { width: 1120, height: 820 },
          themes: ["light", "dark"],
        },
      ],
    });

    assert.equal(
      result.audit.ok,
      true,
      `Static audit failed:\n${JSON.stringify(result.audit.issues, null, 2)}`,
    );
    assert.equal(result.audit.issues.length, 0);
    assert.ok(result.audit.byteSize > 0 && result.audit.byteSize <= MAX_BUNDLE_BYTES);
    assert.equal(
      result.ok,
      true,
      `Smoke checks failed:\n${result.browser.details.join("\n")}`,
    );

    if (REQUIRE_BROWSER) {
      assert.equal(result.browser.status, "passed");
      assert.equal(result.browser.executed, true);
      assert.equal(result.browser.kind, "playwright");
    } else {
      assert.ok(
        result.browser.status === "passed" || result.browser.status === "skipped",
        `Expected browser status "passed" or "skipped", got "${result.browser.status}": ${result.browser.details.join("; ")}`,
      );
    }
  });

  it("verifies hosted 5-tab navigation, freshness badges, supporting episodes drill-down, and unhealthy scheduler alert", async (t) => {
    let pw = null;
    try {
      pw = await import("playwright-core");
    } catch {
      if (REQUIRE_BROWSER) {
        assert.fail("playwright-core is required when REQUIRE_BROWSER=1");
      }
      t.skip("playwright-core unavailable");
      return;
    }

    const executablePath = await detectChromiumExecutable(pw);
    if (!executablePath) {
      if (REQUIRE_BROWSER) {
        assert.fail("Chromium executable is required when REQUIRE_BROWSER=1");
      }
      t.skip("Chromium executable unavailable");
      return;
    }

    if (SCREENSHOTS_DIR) {
      mkdirSync(SCREENSHOTS_DIR, { recursive: true });
    }

    const appHtml = readFileSync(APP_HTML_PATH, "utf8");
    const now = Date.now();
    const hoursAgo = (h) => new Date(now - h * 3600 * 1000).toISOString();
    const daysAgo = (d) => new Date(now - d * 86400 * 1000).toISOString();

    const fixtureData = {
      insights: [
        {
          slug: "mcp-app-shadow-isolation",
          kind: "insights",
          origin: "merged",
          rel_path: "insights/mcp-app-shadow-isolation.md",
          title: "Shadow-DOM Isolation for MCP App Modals",
          description:
            "Mount settings and lazy auth dialogs inside open Shadow Roots so host CSS resets cannot collapse padding.",
          score: 118,
          proof_tier: "T1",
          territories: ["dreams", "mcp-app-kit"],
          promotion_eligible: true,
          updated_at: hoursAgo(3),
          episode_count: 2,
          supporting_episodes: [
            {
              slug: "2026-12-19-shadow-dialog-audit",
              rel_path: "episodes/2026-12-19-shadow-dialog-audit.md",
              title: "Fixed collapsed padding in Shadow-DOM Settings modal",
              date: "2026-12-19",
              evidence: "corroborated",
              takeaway:
                "Unlayered host resets stripped dialog spacing until embedded inside Shadow Root.",
              exists: true,
            },
            {
              slug: "2026-12-17-lazy-auth-ux",
              rel_path: "episodes/2026-12-17-lazy-auth-ux.md",
              title: "Removed blocking auth wall on first launch",
              date: "2026-12-17",
              evidence: "direct",
              takeaway:
                "Deferred App AI credentials to explicit consolidation triggers.",
              exists: true,
            },
          ],
        },
        {
          slug: "launchd-exit-78-recovery",
          kind: "insights",
          origin: "internal",
          rel_path: "insights/launchd-exit-78-recovery.md",
          title: "Diagnosing macOS launchd EX_CONFIG (exit 78) Failures",
          description:
            "Surface real launchctl exit codes instead of reporting a green Scheduled badge when the plist fails.",
          score: 84,
          territories: ["dreams"],
          updated_at: daysAgo(2),
          episode_count: 1,
          supporting_episodes: [
            {
              slug: "2026-12-17-lazy-auth-ux",
              rel_path: "episodes/2026-12-17-lazy-auth-ux.md",
              title: "Removed blocking auth wall on first launch",
              date: "2026-12-17",
              evidence: "direct",
              exists: true,
            },
          ],
        },
      ],
      episodes: [
        {
          slug: "2026-12-19-shadow-dialog-audit",
          kind: "episodes",
          rel_path: "episodes/2026-12-19-shadow-dialog-audit.md",
          title: "Fixed collapsed padding in Shadow-DOM Settings modal",
          description:
            "Audited Settings dialog box-model in Chromium across Light and Dark themes.",
          territories: ["dreams"],
          updated_at: hoursAgo(6),
        },
        {
          slug: "2026-12-17-lazy-auth-ux",
          kind: "episodes",
          rel_path: "episodes/2026-12-17-lazy-auth-ux.md",
          title: "Removed blocking auth wall on first launch",
          description:
            "Switched Dreams startup to open directly into Insights with read-only hydration.",
          territories: ["dreams"],
          updated_at: daysAgo(2),
        },
      ],
      atlas: [
        {
          slug: "dreams",
          kind: "atlas",
          rel_path: "atlas/dreams.md",
          title: "Dreams Architecture Guide",
          description:
            "Consolidation pipeline, MCP Apps UI architecture, and macOS launchd scheduler invariants.",
          territories: ["dreams"],
          updated_at: daysAgo(1),
        },
      ],
      graveyard: [
        {
          slug: "old-cron-workaround",
          kind: "graveyard",
          rel_path: "graveyard/old-cron-workaround.md",
          title: "Legacy cron wrapper script",
          description: "Superseded by native launchd plist management.",
          updated_at: daysAgo(9),
        },
      ],
      cardDetails: {
        "insights/mcp-app-shadow-isolation.md": {
          rel_path: "insights/mcp-app-shadow-isolation.md",
          slug: "mcp-app-shadow-isolation",
          kind: "insights",
          title: "Shadow-DOM Isolation for MCP App Modals",
          description:
            "Mount settings and lazy auth dialogs inside open Shadow Roots so host CSS resets cannot collapse padding.",
          updated_at: hoursAgo(3),
          supporting_episodes: [
            {
              slug: "2026-12-19-shadow-dialog-audit",
              rel_path: "episodes/2026-12-19-shadow-dialog-audit.md",
              title: "Fixed collapsed padding in Shadow-DOM Settings modal",
              date: "2026-12-19",
              evidence: "corroborated",
              takeaway:
                "Unlayered host resets stripped dialog spacing until embedded inside Shadow Root.",
              exists: true,
            },
            {
              slug: "2026-12-17-lazy-auth-ux",
              rel_path: "episodes/2026-12-17-lazy-auth-ux.md",
              title: "Removed blocking auth wall on first launch",
              date: "2026-12-17",
              evidence: "direct",
              takeaway:
                "Deferred App AI credentials to explicit consolidation triggers.",
              exists: true,
            },
          ],
          body: "# Shadow-DOM Isolation for MCP App Modals\n\nAlways isolate modal dialogs in an open Shadow Root and sync `data-theme` on the host element.",
          raw: "---\ntitle: Shadow-DOM Isolation for MCP App Modals\n---\n# Shadow-DOM Isolation for MCP App Modals\n\nAlways isolate modal dialogs in an open Shadow Root.",
        },
        "episodes/2026-12-19-shadow-dialog-audit.md": {
          rel_path: "episodes/2026-12-19-shadow-dialog-audit.md",
          slug: "2026-12-19-shadow-dialog-audit",
          kind: "episodes",
          title: "Fixed collapsed padding in Shadow-DOM Settings modal",
          description:
            "Audited Settings dialog box-model in Chromium across Light and Dark themes.",
          updated_at: hoursAgo(6),
          body: "# Fixed collapsed padding in Shadow-DOM Settings modal\n\nVerified `createSettingsDialog` and `createConfigureAISupportDialog` render with full WCAG AA contrast in Chromium.",
          raw: "---\ntitle: Fixed collapsed padding in Shadow-DOM Settings modal\n---\n# Fixed collapsed padding in Shadow-DOM Settings modal\n\nVerified in Chromium.",
        },
      },
      stats: {
        window_days: 30,
        impressions: { total: 42, engaged_sessions: 31, session_pull_rate_pct: 74 },
        reads: { total: 58, pull_rate: 0.74 },
        top_cards: [{ card: "insights/mcp-app-shadow-isolation.md", reads: 14 }],
        unpulled_cards: ["atlas/legacy-demo.md"],
        recall: { zero_hit_queries: [] },
      },
      appConfig: {
        ok: true,
        okf_dir: "/Users/demo/.agents/dreams",
        brain_dir: "/Users/demo/.gemini/antigravity/brain",
        settings_path: "/Users/demo/.agents/dreams/config.json",
        manifest_exists: true,
        schedule_configured: true,
        schedule_hour: 3,
        schedule_minute: 15,
        schedule_status: "installed",
        schedule_backend: "launchd",
        schedule_healthy: false,
        schedule_exit_code: 78,
        schedule_needs_repair: true,
        schedule_health_detail:
          "macOS launchd job exited with status 78 (EX_CONFIG). Reinstall the schedule plist to restore nightly consolidation.",
        legacy_schedule_warning:
          "Legacy scheduler entry detected alongside current plist; select Repair schedule to clean it up.",
        last_run_at: hoursAgo(11),
        last_run_status: "ok",
        last_run_step: "consolidate",
        theme_preference: "host",
        config: {
          default_model: "gemini-4-neon",
          nap_model: "gemini-4-hydrogen",
          default_thinking_level: "medium",
          nap_thinking_level: "low",
          deep_research_agent: "deep-research-preview-04-2026",
          projects_dir: "/Users/demo/projects",
        },
      },
      pipeline: {
        version: 1,
        steps: [
          { id: "map", enabled: true, days: ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"], workers: 4, last_run: { at: hoursAgo(11), status: "ok", duration_ms: 4200, summary: "3 episodes" } },
          { id: "spatial", enabled: true, days: ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"], workers: 4, last_run: { at: hoursAgo(11), status: "ok", duration_ms: 3100, summary: "1 atlas" } },
          { id: "associative", enabled: true, days: ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"], last_run: { at: hoursAgo(11), status: "ok", duration_ms: 2800, summary: "2 insights" } },
          { id: "research_gate", enabled: true, days: ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"], cap: 3, last_run: { at: hoursAgo(11), status: "ok", duration_ms: 900, summary: "0 leads" } },
          { id: "research_search", enabled: true, days: ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"], workers: 2 },
          { id: "research_deep", enabled: false, days: ["Sun"], cap: 1 },
          { id: "consolidate", enabled: true, days: ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"], last_run: { at: hoursAgo(11), status: "ok", duration_ms: 1400, summary: "Index rebuilt" } },
        ],
      },
      skillDrafts: {
        drafts: [
          {
            slug: "mcp-app-shadow-isolation",
            schema_slug: "mcp-app-shadow-isolation",
            skill_name: "mcp-app-shadow-isolation",
            summary: "Isolate MCP App modals in Shadow Roots.",
            skill_markdown: "---\nname: mcp-app-shadow-isolation\n---\n# Shadow Isolation",
            status: "draft",
            updated_at: hoursAgo(2),
          },
        ],
        candidates: [],
        prompt: "",
        default_prompt: "Default skill prompt",
      },
    };

    const hostHtml = (theme) => `<!DOCTYPE html>
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <style>
      html, body { margin: 0; padding: 0; width: 100%; height: 100%; overflow: hidden; }
      iframe { display: block; width: 100%; height: 100%; border: 0; }
    </style>
  </head>
  <body>
    <iframe id="app-frame" src="/app.html"></iframe>
    <script>
      const FIXTURE = ${JSON.stringify(fixtureData)};
      const HOST_THEME = ${JSON.stringify(theme)};

      function reply(source, id, payload) {
        source.postMessage({
          jsonrpc: "2.0",
          id,
          result: {
            content: [{ type: "text", text: JSON.stringify(payload) }],
            structuredContent: payload,
          },
        }, "*");
      }

      window.addEventListener("message", (event) => {
        const msg = event.data;
        if (!msg || typeof msg !== "object" || msg.jsonrpc !== "2.0") return;
        const source = event.source;
        if (!source) return;

        if (msg.method === "ui/initialize") {
          source.postMessage({
            jsonrpc: "2.0",
            id: msg.id,
            result: {
              protocolVersion: msg.params?.protocolVersion || "2026-01-26",
              hostInfo: { name: "DreamsSmokeHost", version: "1.0.0" },
              hostCapabilities: { serverTools: {} },
              hostContext: { theme: HOST_THEME },
            },
          }, "*");
          return;
        }

        if (msg.method === "tools/call") {
          const name = msg.params?.name;
          const args = msg.params?.arguments || {};
          if (name === "app_get_settings") {
            reply(source, msg.id, {
              env_path: "/Users/demo/.gemini/antigravity/plugin_data/dreams/.env",
              env_exists: false,
              auth: {
                configured: false,
                backend: "none",
                detail: "App AI authentication is not configured.",
              },
            });
          } else if (name === "app_get_app_config") {
            reply(source, msg.id, FIXTURE.appConfig);
          } else if (name === "app_get_routine") {
            reply(source, msg.id, {
              pipeline: FIXTURE.pipeline,
              default_prompts: {},
            });
          } else if (name === "app_list_jobs") {
            reply(source, msg.id, { jobs: [] });
          } else if (name === "app_list_memory") {
            const kind = args.kind || "insights";
            reply(source, msg.id, { cards: FIXTURE[kind] || [] });
          } else if (name === "app_get_stats") {
            reply(source, msg.id, FIXTURE.stats);
          } else if (name === "app_list_skill_drafts") {
            reply(source, msg.id, FIXTURE.skillDrafts);
          } else if (name === "app_read_card") {
            const detail = FIXTURE.cardDetails[args.rel_path] || {
              rel_path: args.rel_path,
              title: args.rel_path,
              body: "Card body",
              raw: "Card body",
            };
            reply(source, msg.id, detail);
          } else if (name === "app_save_settings") {
            reply(source, msg.id, FIXTURE.appConfig);
          } else {
            reply(source, msg.id, {});
          }
        }
      });
    </script>
  </body>
</html>`;

    const server = http.createServer((req, res) => {
      const url = new URL(req.url || "/", "http://127.0.0.1");
      if (url.pathname === "/app.html") {
        res.writeHead(200, { "content-type": "text/html; charset=utf-8" });
        res.end(appHtml);
        return;
      }
      const theme = url.searchParams.get("theme") === "dark" ? "dark" : "light";
      res.writeHead(200, { "content-type": "text/html; charset=utf-8" });
      res.end(hostHtml(theme));
    });

    await new Promise((resolveListen) => server.listen(0, "127.0.0.1", resolveListen));
    const addr = server.address();
    assert.ok(addr && typeof addr === "object");
    const baseUrl = `http://127.0.0.1:${addr.port}`;

    const browser = await pw.chromium.launch({ headless: true, executablePath });
    try {
      for (const theme of ["light", "dark"]) {
        const page = await browser.newPage({ viewport: { width: 1120, height: 820 } });
        const runtimeErrors = [];
        page.on("pageerror", (err) => runtimeErrors.push(`pageerror: ${String(err)}`));
        page.on("console", (msg) => {
          if (msg.type() === "error") runtimeErrors.push(`console.error: ${msg.text()}`);
        });

        try {
          await page.emulateMedia({ colorScheme: theme });
          await page.goto(`${baseUrl}/?theme=${theme}`, { waitUntil: "load" });
          const frame = page.frameLocator("#app-frame");

          // Wait for populated Insight cards to render (without credentials!)
          await frame.locator('.dr-list-item[data-rel="insights/mcp-app-shadow-isolation.md"]').waitFor({
            state: "visible",
            timeout: 5000,
          });

          // 1. Exact 5 top-level tabs in exact order + zero upfront auth wall
          const tabLabels = await frame.locator('#dr-app-header [role="tab"]').evaluateAll((els) =>
            els.map((el) => {
              const clone = el.cloneNode(true);
              clone.querySelectorAll(".dr-tab-badge").forEach((b) => b.remove());
              return (clone.textContent || "").trim();
            }),
          );
          assert.deepEqual(tabLabels, ["Insights", "Episodes", "Atlas", "Skills", "Routine"]);

          const authDialogOpen = await frame.locator("dialog.kit-auth-dialog[open]").count();
          assert.equal(authDialogOpen, 0, "Auth dialog must NOT open on startup");

          // 2. Freshness timestamps & episode pill visible on Insight list cards
          const insightFreshnessCount = await frame.locator(".dr-list-item .dr-freshness").count();
          assert.equal(insightFreshnessCount, 2, "Expected freshness badge on every Insight card");
          const insightText = await frame.locator('.dr-list-item[data-rel="insights/mcp-app-shadow-isolation.md"]').textContent();
          assert.ok(insightText?.includes("2 episodes"), `Expected episode count pill, got: ${insightText}`);

          if (SCREENSHOTS_DIR) {
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-insights.png`),
              fullPage: false,
            });
          }

          // 3. Insight -> Supporting Episodes drill-down -> Back to Insight
          await frame.locator('.dr-list-item[data-rel="insights/mcp-app-shadow-isolation.md"]').click();
          await frame.locator("section.dr-supporting-episodes").waitFor({ state: "visible", timeout: 5000 });
          const detailFreshness = await frame.locator("article.dr-card .dr-freshness").first().textContent();
          assert.ok(detailFreshness?.includes("Updated"), `Expected freshness in detail header, got: ${detailFreshness}`);

          if (SCREENSHOTS_DIR) {
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-insight-detail.png`),
              fullPage: false,
            });
          }

          // Click supporting episode
          await frame
            .locator('button[data-action="open-supporting-episode"][data-rel="episodes/2026-12-19-shadow-dialog-audit.md"]')
            .click();
          await frame
            .locator('button[data-action="close-detail"]')
            .waitFor({ state: "visible", timeout: 5000 });
          const backText = (await frame.locator('button[data-action="close-detail"]').textContent())?.trim();
          assert.equal(backText, "← Back to Insight");
          const epTitle = await frame.locator("article.dr-card h3.dr-card-title").textContent();
          assert.ok(
            epTitle?.includes("Fixed collapsed padding in Shadow-DOM Settings modal"),
            `Expected episode title, got: ${epTitle}`,
          );

          // Click Back -> returns cleanly to the Insight card!
          await frame.locator('button[data-action="close-detail"]').click();
          await frame.locator("section.dr-supporting-episodes").waitFor({ state: "visible", timeout: 5000 });
          const returnedTitle = await frame.locator("article.dr-card h3.dr-card-title").textContent();
          assert.ok(
            returnedTitle?.includes("Shadow-DOM Isolation for MCP App Modals"),
            `Expected return to Insight card, got: ${returnedTitle}`,
          );

          // 4. Episodes & Atlas tabs show freshness badges
          await frame.locator('button[data-action="tab-episodes"]').click();
          await frame.locator('.dr-list-item[data-rel="episodes/2026-12-19-shadow-dialog-audit.md"]').waitFor({
            state: "visible",
            timeout: 5000,
          });
          assert.equal(await frame.locator(".dr-list-item .dr-freshness").count(), 2);

          await frame.locator('button[data-action="tab-atlas"]').click();
          await frame.locator('.dr-list-item[data-rel="atlas/dreams.md"]').waitFor({
            state: "visible",
            timeout: 5000,
          });
          assert.equal(await frame.locator(".dr-list-item .dr-freshness").count(), 1);

          // 5. Routine tab shows unhealthy launchd scheduler alert (exit 78) + Repair schedule + Last run
          await frame.locator('button[data-action="tab-routine"]').click();
          await frame.locator(".dr-sched-alert").waitFor({ state: "visible", timeout: 5000 });

          const statusPillText = (await frame.locator(".dr-sched-bar .dr-pill-err").textContent())?.trim();
          assert.equal(statusPillText, "Schedule error");
          assert.equal(await frame.locator(".dr-sched-bar .dr-pill-ok").count(), 0);

          const alertText = (await frame.locator(".dr-sched-alert").textContent()) || "";
          assert.ok(alertText.includes("78"), `Expected exit code 78 in alert, got: ${alertText}`);
          await frame.locator('button[data-action="repair-schedule"]').waitFor({ state: "visible" });

          const lastRunText = (await frame.locator(".dr-last-run-badge").textContent()) || "";
          assert.ok(lastRunText.includes("Last run"), `Expected Last run badge, got: ${lastRunText}`);

          const legacyWarningText = (await frame.locator(".dr-sched-warning").textContent()) || "";
          assert.ok(
            legacyWarningText.includes("Legacy scheduler entry"),
            `Expected legacy schedule warning, got: ${legacyWarningText}`,
          );

          if (SCREENSHOTS_DIR) {
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-routine-unhealthy.png`),
              fullPage: false,
            });
          }

          assert.deepEqual(runtimeErrors, [], `Runtime errors in hosted ${theme} run: ${runtimeErrors.join("; ")}`);
        } finally {
          await page.close();
        }
      }
    } finally {
      await browser.close();
      await new Promise((resolveClose) => server.close(resolveClose));
    }
  });
});
