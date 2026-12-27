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
  parseCssColor,
  runContrastAudit,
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
          expectVisible: '#dr-standalone-banner-slot .kit-notice-banner',
          expectHidden: "dialog.kit-auth-dialog",
          expectText: "Standalone preview",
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
          name: "switch-to-routine",
          click: 'button[data-action="tab-routine"]',
          expectVisible: 'button[data-action="run-all"]',
        },
        {
          name: "lazy-auth-on-run-routine",
          click: 'button[data-action="run-all"]',
          expectVisible: "dialog.kit-auth-dialog",
        },
        {
          name: "auth-switch-to-api-key-tab",
          click: "#kit-auth-tab-apikey",
          expectVisible: "#kit-auth-panel-apikey",
        },
        {
          name: "auth-switch-to-enterprise-tab",
          click: "#kit-auth-tab-enterprise",
          expectVisible: "#kit-auth-panel-enterprise",
        },
        {
          name: "auth-dismiss-returns-to-workspace",
          click: "dialog.kit-auth-dialog .kit-auth-header button.kit-btn-ghost",
          expectHidden: "dialog.kit-auth-dialog",
          expectVisible: 'button[data-action="run-all"]',
        },
        {
          name: "open-settings-general-only-with-model-picker",
          click: 'button[aria-label="Settings"]',
          expectVisible: '[data-dr-step-model="consolidation"].kit-model-picker',
          expectHidden: ".kit-settings-scope-bar",
        },
        {
          name: "settings-toggle-dark-appearance",
          click: 'button[data-action="set-theme-pref"][data-theme-pref="dark"]',
          expectVisible:
            'button[data-action="set-theme-pref"][data-theme-pref="dark"][aria-pressed="true"]',
        },
        {
          name: "dirty-close-prompts-unsaved-changes",
          click: 'button[aria-label="Close settings"]',
          expectVisible: "dialog.dr-confirm-dialog[open]",
        },
        {
          name: "discard-unsaved-changes-closes-settings",
          click: 'button[data-action="confirm-discard-changes"]',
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

  it("verifies hosted 4-tab navigation, freshness badges, supporting episodes drill-down, and unhealthy scheduler alert", async (t) => {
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
        settings_path: "/Users/demo/.gemini/antigravity/plugin_data/dreams/settings.json",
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
        last_run_at: hoursAgo(11),
        last_run_status: "ok",
        last_run_step: "consolidate",
        theme_preference: "system",
        config: {
          default_model: "fake-model-alpha",
          nap_model: "fake-model-fast",
          default_thinking_level: "medium",
          nap_thinking_level: "low",
          deep_research_agent: "fake-agent-deep",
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
      memoryGraph: {
        projects_dir: "/Users/demo/projects",
        projects: [
          {
            slug: "dreams",
            title: "Dreams",
            description: "Memory consolidation engine and Global MCP App.",
            rel_path: "atlas/dreams.md",
            episode_count: 2,
            adr_count: 3,
          },
        ],
        episodes: [
          {
            id: "2026-12-19-shadow-dialog-audit",
            rel_path: "episodes/2026-12-19-shadow-dialog-audit.md",
            title: "Fixed collapsed padding in Shadow-DOM Settings modal",
            date: "2026-12-19",
            salience: "landmark",
            territories: ["dreams"],
          },
          {
            id: "2026-12-17-lazy-auth-ux",
            rel_path: "episodes/2026-12-17-lazy-auth-ux.md",
            title: "Removed blocking auth wall on first launch",
            date: "2026-12-17",
            salience: "notable",
            territories: ["dreams"],
          },
        ],
        schemas: [
          {
            slug: "mcp-app-shadow-isolation",
            title: "Shadow-DOM Isolation for MCP App Modals",
            description: "Mount modals inside open Shadow Roots.",
            rel_path: "insights/mcp-app-shadow-isolation.md",
            score: 118,
            promotion_eligible: true,
            territories: ["dreams"],
            episode_ids: ["2026-12-19-shadow-dialog-audit", "2026-12-17-lazy-auth-ux"],
          },
        ],
        discoveries: [],
        graveyard: [],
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
      window.__graphToolCalls = 0;
      window.__configSaveCalls = [];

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
          } else if (name === "dreams_config") {
            const action = args.action;
            if (action === "get") {
              reply(source, msg.id, { action, config: FIXTURE.appConfig });
            } else if (action === "save") {
              window.__configSaveCalls.push(args);
              if (typeof args.default_model === "string" && args.default_model.trim()) {
                FIXTURE.appConfig.config.default_model = args.default_model.trim();
              }
              if (typeof args.nap_model === "string") {
                FIXTURE.appConfig.config.nap_model = args.nap_model.trim();
              }
              if (typeof args.default_thinking_level === "string") {
                FIXTURE.appConfig.config.default_thinking_level = args.default_thinking_level;
              }
              if (typeof args.nap_thinking_level === "string") {
                FIXTURE.appConfig.config.nap_thinking_level = args.nap_thinking_level;
              }
              if (typeof args.deep_research_agent === "string") {
                FIXTURE.appConfig.config.deep_research_agent = args.deep_research_agent.trim();
              }
              if (typeof args.projects_dir === "string") {
                FIXTURE.appConfig.config.projects_dir = args.projects_dir.trim();
              }
              if (typeof args.theme_preference === "string") {
                FIXTURE.appConfig.theme_preference = args.theme_preference;
              }
              reply(source, msg.id, { action, config: FIXTURE.appConfig });
            } else if (action === "list_models") {
              reply(source, msg.id, {
                action,
                models: {
                  models: [
                    { id: "fake-model-alpha", display_name: "Fake Model Alpha" },
                    { id: "fake-model-beta", display_name: "Fake Model Beta" },
                    { id: "fake-model-fast", display_name: "Fake Model Fast" },
                  ],
                },
              });
            } else if (action === "test_model") {
              const model = typeof args.model === "string" ? args.model.trim() : "";
              if (!model || model === "nonexistent-model-404") {
                source.postMessage({
                  jsonrpc: "2.0",
                  id: msg.id,
                  result: {
                    isError: true,
                    content: [
                      {
                        type: "text",
                        text: \`Model "\${model || "(empty)"}" not found (404). Verify the model ID and permissions.\`,
                      },
                    ],
                  },
                }, "*");
              } else {
                reply(source, msg.id, {
                  action,
                  test_model: {
                    ok: true,
                    model,
                    latency_ms: 42,
                    message: \`Model "\${model}" is accessible via Gemini Enterprise\`,
                  },
                });
              }
            } else {
              reply(source, msg.id, { action });
            }
          } else if (name === "dreams_routine") {
            const action = args.action;
            if (action === "get") {
              reply(source, msg.id, {
                action,
                routine: {
                  pipeline: FIXTURE.pipeline,
                  default_prompts: {},
                },
              });
            } else if (action === "jobs") {
              reply(source, msg.id, { action, jobs: { jobs: [] } });
            } else {
              reply(source, msg.id, { action });
            }
          } else if (name === "dreams_memory") {
            const action = args.action;
            if (action === "list") {
              const kind = args.kind || "insights";
              reply(source, msg.id, { action, list: { cards: FIXTURE[kind] || [] } });
            } else if (action === "graph") {
              window.__graphToolCalls += 1;
              reply(source, msg.id, { action, graph: FIXTURE.memoryGraph });
            } else if (action === "stats") {
              reply(source, msg.id, { action, stats: FIXTURE.stats });
            } else if (action === "read") {
              const detail = FIXTURE.cardDetails[args.rel_path] || {
                rel_path: args.rel_path,
                title: args.rel_path,
                body: "Card body",
                raw: "Card body",
              };
              reply(source, msg.id, { action, card: detail });
            } else {
              reply(source, msg.id, { action });
            }
          } else {
            source.postMessage({
              jsonrpc: "2.0",
              id: msg.id,
              result: {
                isError: true,
                content: [{ type: "text", text: \`Unexpected retired or unknown tool call: \${name}\` }],
              },
            }, "*");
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
        await page.addInitScript(() => {
          window.__rafTotal = 0;
          window.__rafPending = 0;
          const origRaf = window.requestAnimationFrame.bind(window);
          const origCancel = window.cancelAnimationFrame.bind(window);
          const active = new Set();
          window.requestAnimationFrame = (cb) => {
            window.__rafTotal += 1;
            let id = 0;
            id = origRaf((ts) => {
              active.delete(id);
              window.__rafPending = active.size;
              cb(ts);
            });
            active.add(id);
            window.__rafPending = active.size;
            return id;
          };
          window.cancelAnimationFrame = (id) => {
            active.delete(id);
            window.__rafPending = active.size;
            origCancel(id);
          };
        });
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

          // 1. Exact 4 top-level tabs in exact order (zero Skills tab) + zero upfront auth wall
          const tabLabels = await frame.locator('#dr-app-header [role="tab"]').evaluateAll((els) =>
            els.map((el) => (el.textContent || "").trim()),
          );
          assert.deepEqual(tabLabels, ["Insights", "Episodes", "Atlas", "Routine"]);
          assert.equal(await frame.locator('button[data-action="tab-skills"]').count(), 0, "Skills tab must be removed");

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

          // 3b. Explicit-tone error toast on Card Detail Copy Markdown failure (actionable recovery, zero dead-end "Copy failed")
          const detailAppFrame = page.frame({ url: /\/app\.html$/ });
          assert.ok(detailAppFrame, "Expected iframe app frame");
          await detailAppFrame.evaluate(() => {
            Object.defineProperty(navigator, "clipboard", {
              configurable: true,
              value: {
                writeText: () => Promise.reject(new Error("Clipboard permission denied")),
              },
            });
          });
          await frame.locator('button[data-action="copy-card-md"]').click();
          const dangerToast = frame.locator('.kit-toast-host .kit-toast[data-kit-toast-tone="danger"]').first();
          await dangerToast.waitFor({ state: "visible", timeout: 5000 });
          const dangerToastText = (await dangerToast.textContent()) || "";
          assert.ok(
            dangerToastText.includes("Clipboard unavailable") &&
              dangerToastText.includes("Select and copy the card text directly") &&
              !dangerToastText.includes("Copy failed"),
            `Expected actionable explicit-tone clipboard error toast, got: ${dangerToastText}`,
          );
          if (SCREENSHOTS_DIR) {
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-error-toast-clipboard.png`),
              fullPage: false,
            });
          }
          await dangerToast.locator('button[aria-label="Dismiss notification"]').click();
          await dangerToast.waitFor({ state: "hidden", timeout: 5000 });

          // 4. Episodes & Atlas tabs show freshness badges; Tree & Cosmos are strictly confined to Atlas
          // Verify Insights never renders Tree/Cosmos controls or fetches graph data
          assert.equal(await frame.locator('[data-action="view-mode"]').count(), 0, "Insights must NOT render Tree/Cosmos view switcher");
          assert.equal(await frame.locator("#dr-graph-host").count(), 0);
          assert.equal(await page.evaluate(() => window.__graphToolCalls), 0, "Insights must NOT call dreams_memory(graph)");

          await frame.locator('button[data-action="tab-episodes"]').click();
          await frame.locator('.dr-list-item[data-rel="episodes/2026-12-19-shadow-dialog-audit.md"]').waitFor({
            state: "visible",
            timeout: 5000,
          });
          assert.equal(await frame.locator(".dr-list-item .dr-freshness").count(), 2);
          assert.equal(await frame.locator('[data-action="view-mode"]').count(), 0, "Episodes must NOT render Tree/Cosmos view switcher");
          assert.equal(await page.evaluate(() => window.__graphToolCalls), 0, "Episodes must NOT call dreams_memory(graph)");

          const appFrame = page.frame({ url: /\/app\.html$/ });
          assert.ok(appFrame, "Expected #app-frame iframe");
          assert.equal(
            await appFrame.evaluate(() => window.__rafTotal),
            0,
            "Non-Atlas tabs must trigger zero Tree/Cosmos requestAnimationFrame calls",
          );

          // Open Atlas: defaults to List (still zero graph calls until Tree/Cosmos clicked)
          await frame.locator('button[data-action="tab-atlas"]').click();
          await frame.locator('.dr-list-item[data-rel="atlas/dreams.md"]').waitFor({
            state: "visible",
            timeout: 5000,
          });
          assert.equal(await frame.locator(".dr-list-item .dr-freshness").count(), 1);
          assert.equal(await frame.locator('[data-action="view-mode"]').count(), 3, "Atlas must render List/Tree/Cosmos switcher");
          assert.equal(await page.evaluate(() => window.__graphToolCalls), 0, "Atlas List view must NOT fetch graph eagerly");

          // Demand-load Tree on Atlas
          await frame.locator('[data-action="view-mode"][data-mode="tree"]').click();
          await frame.locator("#dr-graph-host.is-tree svg.dr-graph-svg").waitFor({ state: "visible", timeout: 5000 });
          const callsAfterTree = await page.evaluate(() => window.__graphToolCalls);
          assert.equal(callsAfterTree, 1, "Clicking Tree on Atlas should fetch dreams_memory(graph) once");
          if (SCREENSHOTS_DIR) {
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-atlas-tree.png`),
              fullPage: false,
            });
          }

          // Demand-load Cosmos on Atlas
          await frame.locator('[data-action="view-mode"][data-mode="cosmos"]').click();
          const cosmosCanvas = frame.locator("#dr-graph-host.is-cosmos canvas[data-cosmos-canvas]");
          await cosmosCanvas.waitFor({ state: "visible", timeout: 5000 });
          const canvasDims = await cosmosCanvas.evaluate((c) => ({ width: c.width, height: c.height }));
          assert.ok(canvasDims.width > 0 && canvasDims.height > 0, `Expected rendered Cosmos canvas, got ${JSON.stringify(canvasDims)}`);
          if (SCREENSHOTS_DIR) {
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-atlas-cosmos.png`),
              fullPage: false,
            });
          }

          // Switch away from Atlas (while in Cosmos) -> must immediately unmount graph, cancel rAF, and trigger zero graph calls on non-Atlas tabs
          const callsBeforeLeave = await page.evaluate(() => window.__graphToolCalls);
          await frame.locator('button[data-action="tab-insights"]').click();
          await frame.locator('.dr-list-item[data-rel="insights/mcp-app-shadow-isolation.md"]').waitFor({
            state: "visible",
            timeout: 5000,
          });
          assert.equal(await frame.locator("#dr-graph-host").count(), 0, "Switching off Atlas must unmount #dr-graph-host");
          assert.equal(await frame.locator('[data-action="view-mode"]').count(), 0, "Insights must stay free of Tree/Cosmos controls after leaving Atlas");
          assert.equal(await page.evaluate(() => window.__graphToolCalls), callsBeforeLeave, "Switching to Insights must NOT fetch graph data");
          assert.equal(await appFrame.evaluate(() => window.__rafPending), 0, "Cosmos rAF must be canceled immediately upon leaving Atlas");
          const rafSnapshot = await appFrame.evaluate(() => window.__rafTotal);
          await page.waitForTimeout(160);
          assert.equal(await appFrame.evaluate(() => window.__rafTotal), rafSnapshot, "Zero background rAF frames may fire after leaving Atlas");
          await page.keyboard.press("Escape");

          // Switching back to Atlas restores Cosmos cleanly on demand, then switch back to List
          await frame.locator('button[data-action="tab-atlas"]').click();
          await frame.locator("#dr-graph-host.is-cosmos canvas[data-cosmos-canvas]").waitFor({ state: "visible", timeout: 5000 });
          await frame.locator('[data-action="view-mode"][data-mode="list"]').click();
          await frame.locator('.dr-list-item[data-rel="atlas/dreams.md"]').waitFor({ state: "visible", timeout: 5000 });
          assert.equal(await frame.locator("#dr-graph-host").count(), 0);
          assert.equal(await appFrame.evaluate(() => window.__rafPending), 0);

          // 5. Settings -> 3 unified Dream step model selectors (Consolidation, Nap, Deep Research),
          // single bottom sticky Save footer, ZERO hardcoded preset chips, live Test save gate, and unobstructed toasts
          await frame.locator('button[aria-label="Settings"]').click();
          await frame.locator("dialog.kit-settings-dialog[open]").waitFor({ state: "visible", timeout: 5000 });
          assert.equal(
            await frame.locator(".kit-settings-scope-bar").count(),
            0,
            "Global Dreams app must NOT render workspace scope switcher",
          );
          for (const stepKey of ["consolidation", "nap", "deep_research"]) {
            const stepCard = frame.locator(`[data-dr-step-model="${stepKey}"].kit-model-picker`);
            assert.equal(await stepCard.count(), 1, `Expected unified .kit-model-picker for step "${stepKey}"`);
            assert.equal(await stepCard.locator(".kit-model-input").count(), 1, `Expected free-text input in "${stepKey}"`);
            assert.equal(
              await stepCard.locator('button[data-kit-model-action="test"]').count(),
              1,
              `Expected inline read-only Test button in "${stepKey}"`,
            );
            assert.equal(
              await stepCard.locator(".kit-model-preset-btn").count(),
              0,
              `Must NOT render hardcoded preset chips in "${stepKey}"`,
            );
          }

          // Strictly ONE Save button in Settings (no per-card model Save button), mounted as LAST child below Storage
          assert.equal(
            await frame.locator('button[data-kit-model-action="save"]').count(),
            0,
            "Per-card model Save buttons must be removed across all 3 steps",
          );
          const settingsFooterCheck = await appFrame.evaluate(() => {
            const host = document.querySelector(".kit-settings-host");
            const sr = host?.shadowRoot;
            const shell = sr?.querySelector(".kit-settings-shell");
            const body = sr?.querySelector(".kit-settings-body");
            const footer = sr?.querySelector('footer[data-dr-settings-footer="true"]');
            if (!shell || !body || !footer) return { ok: false, reason: "missing shell/body/footer" };
            const isLast = shell.lastElementChild === footer;
            body.scrollTop = body.scrollHeight;
            const storageCard = document.querySelector('section[aria-label="Storage"]');
            const storageRect = storageCard?.getBoundingClientRect();
            const footerRect = footer.getBoundingClientRect();
            const saveButtons = [
              ...Array.from(sr.querySelectorAll("button")),
              ...Array.from(host.querySelectorAll("button")),
            ].filter((b) => /^save\b/i.test((b.textContent || "").trim()));
            return {
              ok: isLast && Boolean(storageRect) && footerRect.top >= storageRect.bottom - 1 && saveButtons.length === 1,
              isLast,
              saveButtonCount: saveButtons.length,
              storageBottom: storageRect?.bottom ?? -1,
              footerTop: footerRect.top,
            };
          });
          assert.equal(
            settingsFooterCheck.ok,
            true,
            `Expected single bottom sticky Save footer below Storage, got: ${JSON.stringify(settingsFooterCheck)}`,
          );
          // Scroll back to top for model picker verification
          await appFrame.evaluate(() => {
            const body = document.querySelector(".kit-settings-host")?.shadowRoot?.querySelector(".kit-settings-body");
            if (body) body.scrollTop = 0;
          });

          // Edit Consolidation + Nap model IDs -> marks dirty and BLOCKS Save until live Test passes
          const consolidationCard = frame.locator('[data-dr-step-model="consolidation"]');
          const napCard = frame.locator('[data-dr-step-model="nap"]');
          const deepResearchCard = frame.locator('[data-dr-step-model="deep_research"]');
          const toastHost = frame.locator(".kit-toast-host");
          const savesBeforeModelPick = await page.evaluate(() => window.__configSaveCalls.length);
          await consolidationCard.locator(".kit-model-input").fill("fake-model-beta");
          await napCard.locator(".kit-model-input").fill("fake-model-alpha");
          await frame.locator("#dr-settings-dirty-hint").waitFor({ state: "visible", timeout: 5000 });
          const dirtyHintText = (await frame.locator("#dr-settings-dirty-hint").textContent()) || "";
          assert.ok(
            dirtyHintText.includes("Test"),
            `Expected Test-before-saving hint, got: ${dirtyHintText}`,
          );
          assert.equal(
            await page.evaluate(() => window.__configSaveCalls.length),
            savesBeforeModelPick,
            "Typing model IDs must NOT auto-save",
          );

          // Clicking Save before running live Test MUST fail fast without writing settings.json
          await frame.locator('#dr-save-settings-btn[data-action="save-settings"]').click();
          await toastHost.locator('.kit-toast[data-kit-toast-id="settings-test-required"]').waitFor({
            state: "visible",
            timeout: 5000,
          });
          assert.equal(
            await page.evaluate(() => window.__configSaveCalls.length),
            savesBeforeModelPick,
            "Save must be blocked until modified models pass live Test",
          );

          // Run inline live Test on Consolidation, Nap, and Deep Research -> verifies live without saving
          await consolidationCard.locator('button[data-kit-model-action="test"]').click();
          await consolidationCard.locator('[data-kit-model-status="true"].kit-status-success').waitFor({
            state: "visible",
            timeout: 5000,
          });
          const okTestText = (await consolidationCard.locator('[data-kit-model-status="true"]').textContent()) || "";
          assert.ok(
            okTestText.includes("fake-model-beta") && okTestText.includes("accessible"),
            `Expected live model test success message, got: ${okTestText}`,
          );
          await napCard.locator('button[data-kit-model-action="test"]').click();
          await napCard.locator('[data-kit-model-status="true"].kit-status-success').waitFor({
            state: "visible",
            timeout: 5000,
          });
          await deepResearchCard.locator('button[data-kit-model-action="test"]').click();
          await deepResearchCard.locator('[data-kit-model-status="true"].kit-status-success').waitFor({
            state: "visible",
            timeout: 5000,
          });
          assert.equal(
            await page.evaluate(() => window.__configSaveCalls.length),
            savesBeforeModelPick,
            "Read-only Test buttons must NOT save settings",
          );

          // Now click single bottom Save -> persists all 3 step models atomically and shows unobstructed top-right toast
          await frame.locator('#dr-save-settings-btn[data-action="save-settings"]').click();
          await toastHost.locator('.kit-toast[data-kit-toast-id="settings-saved"]').waitFor({
            state: "visible",
            timeout: 5000,
          });
          const toastText = (await toastHost.locator('.kit-toast[data-kit-toast-id="settings-saved"]').textContent()) || "";
          assert.ok(
            toastText.includes("fake-model-beta"),
            `Expected saved model in top-layer toast, got: ${toastText}`,
          );

          // Geometry gate: toast MUST NOT overlap the Settings dialog or sticky Cancel/Save footer
          const toastClearance = await appFrame.evaluate(() => {
            const toast = document
              .querySelector(".kit-toast-host")
              ?.shadowRoot?.querySelector('.kit-toast[data-kit-toast-id="settings-saved"]');
            const sr = document.querySelector(".kit-settings-host")?.shadowRoot;
            const dlg = sr?.querySelector("dialog.kit-settings-dialog");
            const footer = sr?.querySelector('footer[data-dr-settings-footer="true"]');
            if (!toast || !dlg || !footer) return { ok: false, reason: "missing toast/dialog/footer" };
            const tr = toast.getBoundingClientRect();
            const dr = dlg.getBoundingClientRect();
            const fr = footer.getBoundingClientRect();
            const intersects = (a, b) =>
              !(a.right <= b.left || a.left >= b.right || a.bottom <= b.top || a.top >= b.bottom);
            return {
              ok: !intersects(tr, dr) && !intersects(tr, fr) && fr.bottom <= dr.bottom + 1,
              overlapsDialog: intersects(tr, dr),
              overlapsFooter: intersects(tr, fr),
              footerClipped: fr.bottom > dr.bottom + 1,
              toastRect: { top: tr.top, bottom: tr.bottom, left: tr.left, right: tr.right },
              dialogRect: { top: dr.top, bottom: dr.bottom, left: dr.left, right: dr.right },
              footerRect: { top: fr.top, bottom: fr.bottom, left: fr.left, right: fr.right },
            };
          });
          assert.equal(
            toastClearance.ok,
            true,
            `Toast must NOT overlap Settings dialog or footer: ${JSON.stringify(toastClearance)}`,
          );

          if (SCREENSHOTS_DIR) {
            await appFrame.evaluate(() => {
              const body = document.querySelector(".kit-settings-host")?.shadowRoot?.querySelector(".kit-settings-body");
              if (body) body.scrollTop = 0;
            });
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-settings-model-picker.png`),
              fullPage: false,
            });
            await appFrame.evaluate(() => {
              const body = document.querySelector(".kit-settings-host")?.shadowRoot?.querySelector(".kit-settings-body");
              if (body) body.scrollTop = body.scrollHeight;
            });
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-settings-bottom-footer.png`),
              fullPage: false,
            });
            await appFrame.evaluate(() => {
              const body = document.querySelector(".kit-settings-host")?.shadowRoot?.querySelector(".kit-settings-body");
              if (body) body.scrollTop = 0;
            });
          }

          // Enter nonexistent-model-404 in Consolidation and click Test -> verify zero-fallback error & Save stays blocked!
          const savesBeforeFailedTest = await page.evaluate(() => window.__configSaveCalls.length);
          await consolidationCard.locator(".kit-model-input").fill("nonexistent-model-404");
          await consolidationCard.locator('button[data-kit-model-action="test"]').click();
          await consolidationCard.locator('[data-kit-model-status="true"].kit-status-error').waitFor({
            state: "visible",
            timeout: 5000,
          });
          const errTestText = (await consolidationCard.locator('[data-kit-model-status="true"]').textContent()) || "";
          assert.ok(
            errTestText.includes("404") || errTestText.includes("not found"),
            `Expected zero-fallback 404 model test error, got: ${errTestText}`,
          );
          await frame.locator('#dr-save-settings-btn[data-action="save-settings"]').click();
          assert.equal(
            await page.evaluate(() => window.__configSaveCalls.length),
            savesBeforeFailedTest,
            "Save must remain blocked after a failed live model Test",
          );

          // Closing while dirty (untested invalid model in input) prompts Unsaved changes -> Discard reverts cleanly
          await frame.locator('button[aria-label="Close settings"]').click();
          await frame.locator("dialog.dr-confirm-dialog[open]").waitFor({ state: "visible", timeout: 5000 });
          await frame.locator('button[data-action="confirm-discard-changes"]').click();
          await frame.locator("dialog.kit-settings-dialog[open]").waitFor({ state: "hidden", timeout: 5000 });

          // Dismiss any visible top-layer toasts cleanly before switching to Routine
          const dismissToastBtns = toastHost.locator('button[aria-label="Dismiss notification"]');
          while ((await dismissToastBtns.count()) > 0) {
            await dismissToastBtns.first().click();
          }

          // 6. Routine tab shows kit InlineNoticeBanner alert for Exit 78 + Repair schedule + Last run
          await frame.locator('button[data-action="tab-routine"]').click();
          const dangerBanner = frame.locator('.kit-notice-banner[data-kit-notice-tone="danger"]');
          await dangerBanner.waitFor({ state: "visible", timeout: 5000 });

          assert.equal(await frame.locator(".dr-sched-bar .dr-pill-err").count(), 1);
          assert.equal(await frame.locator(".dr-sched-bar .dr-pill-ok").count(), 0);

          const alertText = (await dangerBanner.textContent()) || "";
          assert.ok(alertText.includes("78"), `Expected exit code 78 in kit danger banner, got: ${alertText}`);
          await dangerBanner.locator("button").first().waitFor({ state: "visible" });

          await frame.locator(".dr-last-run-badge").waitFor({ state: "visible", timeout: 5000 });

          if (SCREENSHOTS_DIR) {
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-routine-unhealthy.png`),
              fullPage: false,
            });
          }

          // 7. Atlas Tree view uses opaque HUD surfaces (alpha === 1) in both Light and Dark mode
          await frame.locator('button[data-action="tab-atlas"]').click();
          await frame.locator('button[data-action="view-mode"][data-mode="tree"]').click();
          await frame.locator(".dr-graph-tree .dr-graph-hud-left").waitFor({ state: "visible", timeout: 5000 });
          const leftHudBg = await frame
            .locator(".dr-graph-tree .dr-graph-hud-left")
            .evaluate((el) => getComputedStyle(el).backgroundColor);
          const rightHudBg = await frame
            .locator(".dr-graph-tree .dr-graph-hud-right")
            .evaluate((el) => getComputedStyle(el).backgroundColor);
          assert.equal(
            parseCssColor(leftHudBg).a,
            1,
            `Expected opaque Tree left HUD in ${theme} mode, got ${leftHudBg}`,
          );
          assert.equal(
            parseCssColor(rightHudBg).a,
            1,
            `Expected opaque Tree right HUD in ${theme} mode, got ${rightHudBg}`,
          );

          if (SCREENSHOTS_DIR) {
            await page.screenshot({
              path: resolve(SCREENSHOTS_DIR, `dreams-populated-${theme}-atlas-tree-hud.png`),
              fullPage: false,
            });
          }

          // Verify Settings uses single-purpose cards (no "&" or "and" combined headings),
          // clean close without prompt when pristine, dirty-close Unsaved changes guard (backdrop + Escape + Cancel),
          // and single bottom Save saving model + preferences atomically.
          await frame.locator('button[aria-label="Settings"]').click();
          await frame.locator("dialog.kit-settings-dialog[open]").waitFor({ state: "visible", timeout: 5000 });
          const cardTitles = (
            await frame.locator(".kit-settings-card-title").allTextContents()
          ).map((s) => s.trim());
          for (const title of cardTitles) {
            assert.ok(
              !/(&|\band\b)/i.test(title),
              `Settings card title must be single-purpose with no "&" or "and", got: ${title}`,
            );
          }
          for (const required of [
            "Consolidation Model",
            "Nap Model",
            "Deep Research Model",
            "Appearance",
            "Projects",
            "Storage",
          ]) {
            assert.ok(
              cardTitles.includes(required),
              `Expected single-purpose Settings card "${required}", got: ${JSON.stringify(cardTitles)}`,
            );
          }

          const themeLabels = await frame
            .locator('button[data-action="set-theme-pref"]')
            .allTextContents();
          assert.deepEqual(
            themeLabels.map((s) => s.trim()),
            ["System", "Light", "Dark"],
            `Expected theme buttons ["System", "Light", "Dark"], got ${JSON.stringify(themeLabels)}`,
          );

          // Clean close when pristine triggers ZERO confirmation dialog
          await frame.locator('button[data-action="cancel-settings"]').click();
          await frame.locator("dialog.kit-settings-dialog[open]").waitFor({ state: "hidden", timeout: 5000 });
          assert.equal(await frame.locator("dialog.dr-confirm-dialog[open]").count(), 0);

          // Re-open, toggle opposite theme -> previews live WITHOUT silent auto-save
          await frame.locator('button[aria-label="Settings"]').click();
          await frame.locator("dialog.kit-settings-dialog[open]").waitFor({ state: "visible", timeout: 5000 });
          const savesBeforeToggle = await page.evaluate(() => window.__configSaveCalls.length);
          const oppositeTheme = theme === "dark" ? "light" : "dark";
          await frame
            .locator(`button[data-action="set-theme-pref"][data-theme-pref="${oppositeTheme}"]`)
            .click();
          await frame.locator("#dr-settings-dirty-hint").waitFor({ state: "visible", timeout: 5000 });
          assert.equal(
            await page.evaluate(() => window.__configSaveCalls.length),
            savesBeforeToggle,
            "Theme toggle must NOT silently auto-save via dreams_config(save)",
          );

          // Clicking backdrop while dirty opens Unsaved changes dialog -> Keep editing keeps Settings open
          await page.mouse.click(24, 24);
          await frame.locator("dialog.dr-confirm-dialog[open]").waitFor({ state: "visible", timeout: 5000 });
          await frame.locator('button[data-action="confirm-keep-editing"]').click();
          await frame.locator("dialog.dr-confirm-dialog[open]").waitFor({ state: "hidden", timeout: 5000 });
          await frame.locator("dialog.kit-settings-dialog[open]").waitFor({ state: "visible", timeout: 5000 });

          // Pressing Escape while dirty opens Unsaved changes dialog -> Discard changes reverts theme & closes
          await page.keyboard.press("Escape");
          await frame.locator("dialog.dr-confirm-dialog[open]").waitFor({ state: "visible", timeout: 5000 });
          await frame.locator('button[data-action="confirm-discard-changes"]').click();
          await frame.locator("dialog.kit-settings-dialog[open]").waitFor({ state: "hidden", timeout: 5000 });
          await appFrame.waitForFunction(
            (want) => document.documentElement.getAttribute("data-theme") === want,
            theme,
            { timeout: 3000 },
          );
          assert.equal(
            await page.evaluate(() => window.__configSaveCalls.length),
            savesBeforeToggle,
            "Discarding unsaved changes must NOT call dreams_config(save)",
          );

          // Re-open Settings: System must still be selected, then edit theme + Projects folder and click bottom Save
          await frame.locator('button[aria-label="Settings"]').click();
          await frame.locator("dialog.kit-settings-dialog[open]").waitFor({ state: "visible", timeout: 5000 });
          await frame
            .locator('button[data-action="set-theme-pref"][data-theme-pref="system"][aria-pressed="true"]')
            .waitFor({ state: "visible", timeout: 5000 });
          await frame
            .locator(`button[data-action="set-theme-pref"][data-theme-pref="${theme}"]`)
            .click();
          await frame.locator("#dr-cfg-projects-dir").fill("/Users/demo/code");
          await frame.locator('#dr-save-settings-btn[data-action="save-settings"]').click();
          await toastHost.locator('.kit-toast[data-kit-toast-id="settings-saved"]').waitFor({
            state: "visible",
            timeout: 5000,
          });
          const saveCalls = await page.evaluate(() => window.__configSaveCalls);
          const lastSave = saveCalls[saveCalls.length - 1];
          assert.equal(lastSave?.default_model, "fake-model-beta");
          assert.equal(lastSave?.theme_preference, theme);
          assert.equal(lastSave?.projects_dir, "/Users/demo/code");
          // Now pristine -> Close settings closes immediately with zero prompt
          await frame.locator('button[aria-label="Close settings"]').click();
          await frame.locator("dialog.kit-settings-dialog[open]").waitFor({ state: "hidden", timeout: 5000 });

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

  it("passes fail-closed WCAG 2.2 AA contrast audit across opposite-theme host overrides and Settings dialog", async (t) => {
    const execPath = await detectChromiumExecutable().catch(() => null);
    if (!execPath && !REQUIRE_BROWSER) {
      t.skip("Chromium unavailable and REQUIRE_BROWSER != 1");
      return;
    }

    const contrastMockHost = {
      toolHandlers: {
        app_get_settings: {
          auth: {
            configured: true,
            backend: "gemini_enterprise",
            env_path: "/tmp/dreams/.env",
            env_exists: true,
            project: "demo-project",
            location: "global",
            detail: "Gemini Enterprise configured",
          },
        },
        dreams_config: (args) => {
          const action = args?.action;
          const baseConfig = {
            ok: true,
            auth: { configured: true, backend: "gemini_enterprise" },
            okf_dir: "/tmp/dreams",
            brain_dir: "/tmp/brain",
            brain_dir_exists: true,
            manifest_exists: true,
            schedule_configured: true,
            schedule_hour: 3,
            schedule_minute: 0,
            schedule_status: "configured (com.antigravity.dreams.plist)",
            schedule_backend: "launchd",
            schedule_healthy: true,
            schedule_needs_repair: false,
            schedule_exit_code: 0,
            schedule_health_detail: "Healthy",
            theme_preference: typeof args?.theme_preference === "string" ? args.theme_preference : "system",
            settings_path: "/tmp/dreams/settings.json",
            config: {
              default_model: "fake-model-alpha",
              nap_model: "fake-model-fast",
              projects_dir: "/tmp/projects",
            },
          };
          if (action === "get" || action === "save") {
            return { action, config: baseConfig };
          }
          if (action === "list_models") {
            return { action, models: { models: [{ id: "fake-model-alpha", display_name: "Fake Model Alpha" }] } };
          }
          return { action };
        },
        dreams_memory: (args) => {
          const action = args?.action;
          if (action === "list") {
            return {
              action,
              list: {
                cards: [
                  {
                    slug: "theme-isolation",
                    kind: "insights",
                    origin: "internal",
                    rel_path: "insights/theme-isolation.md",
                    title: "Theme Override Isolation",
                    description: "Strip host inline CSS variables whenever explicit Light or Dark mode is selected.",
                    score: 120,
                    territories: ["dreams"],
                    updated_at: new Date().toISOString(),
                  },
                ],
                total: 1,
              },
            };
          }
          if (action === "stats") {
            return {
              action,
              stats: {
                window_days: 30,
                impressions: { total: 40, unique_sessions: 12 },
                reads: { total: 14, root: 12, subagent: 2, unique_sessions: 10, pull_rate: 0.35, by_layer: [] },
                top_cards: [{ card_path: "insights/theme-isolation.md", reads: 6, sessions: 5 }],
                unpulled_cards: [],
                recall: { total: 4, misses: 0 },
              },
            };
          }
          return { action };
        },
        dreams_routine: (args) => {
          const action = args?.action;
          if (action === "get") {
            return { action, routine: { pipeline: { version: 1, steps: [] }, run_state: { status: "idle" }, default_prompts: {} } };
          }
          if (action === "jobs") {
            return { action, jobs: { jobs: [] } };
          }
          return { action };
        },
      },
    };

    const report = await runContrastAudit({
      htmlPath: APP_HTML_PATH,
      requireBrowser: REQUIRE_BROWSER,
      viewport: { width: 1120, height: 820 },
      mockHost: contrastMockHost,
      assertNoHostColorBleed: true,
      screenshotsDir: SCREENSHOTS_DIR,
      screenshotPrefix: "dreams-contrast",
      scenarios: [
        {
          name: "system-light",
          hostTheme: "light",
          appTheme: "system",
        },
        {
          name: "system-dark",
          hostTheme: "dark",
          appTheme: "system",
        },
        {
          name: "dark-in-light-host",
          hostTheme: "light",
          appTheme: "dark",
          clicksHandleTheme: true,
          clicks: [
            'button[aria-label="Settings"]',
            'button[data-action="set-theme-pref"][data-theme-pref="dark"]',
            'button[data-action="save-settings"]',
            'button[aria-label="Close settings"]',
          ],
        },
        {
          name: "light-in-dark-host",
          hostTheme: "dark",
          appTheme: "light",
          clicksHandleTheme: true,
          clicks: [
            'button[aria-label="Settings"]',
            'button[data-action="set-theme-pref"][data-theme-pref="light"]',
            'button[data-action="save-settings"]',
            'button[aria-label="Close settings"]',
          ],
        },
        {
          name: "settings-dark-in-light-host",
          hostTheme: "light",
          appTheme: "dark",
          clicksHandleTheme: true,
          clicks: [
            'button[aria-label="Settings"]',
            'button[data-action="set-theme-pref"][data-theme-pref="dark"]',
          ],
          expectOpenDialog: true,
        },
        {
          name: "settings-light-in-dark-host",
          hostTheme: "dark",
          appTheme: "light",
          clicksHandleTheme: true,
          clicks: [
            'button[aria-label="Settings"]',
            'button[data-action="set-theme-pref"][data-theme-pref="light"]',
          ],
          expectOpenDialog: true,
        },
      ],
    });

    assert.equal(
      report.ok,
      true,
      `Contrast audit failed with ${report.violations.length} violation(s):\n${JSON.stringify(report.violations, null, 2)}`,
    );
    assert.equal(report.violations.length, 0);
    assert.ok(report.checkedElements > 0, "Expected contrast audit to check visible elements");
  });
});
