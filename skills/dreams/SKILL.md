---
name: dreams
description: >-
  Install, configure, schedule, and operate the Dreams memory consolidation
  engine (OKF v0.3) and Global MCP App for Antigravity. Activate when the user asks
  about Dreams or dream memory setup, AI authentication (Gemini Developer API key
  or Gemini Enterprise ADC), prerequisites, nightly scheduling, running consolidation or fast naps,
  opening the Dreams UI (open_dreams), recalling project guides (atlas/) or unified
  insights (insights/), tracing provenance to raw transcripts, reviving graveyard
  cards, or viewing usage telemetry (stats).
license: Apache-2.0
metadata:
  category: agents
  tags: "dreams, dream, memory, okf, map-reduce, provenance, telemetry, mcp, plugin"
---

# Dreams Memory System: Zero-Context Agent Guide

**Dreams** is a persistent, pull-on-demand memory and discovery system for Antigravity agents. Instead of stuffing raw chat logs into every prompt, Dreams runs a single-binary Go **Double-Diamond** pipeline over Antigravity session transcripts and external web research, storing structured Markdown cards in `~/.agents/dreams/` (override via `DREAM_OKF_DIR`):

1. **Episodic (`episodes/`)**: Focused session memories (`Goal`, `Obstacles`, `Resolution`, `Quotes`, `Breakthroughs`, `Decisions`) with `[Step N]` citations and raw `transcript_full.jsonl` provenance.
2. **Spatial (`atlas/<project>.md`)**: Per-repository architecture guides capped at 6 atomic rules (`Rule`, `Trap`, `Scope`, inline `Provenance`, disk-verified `workspace_markers`, and a `Read when` trigger).
3. **Unified Insights (`insights/<slug>.md`)**: Combines closed-loop cross-project playbooks (`origin: internal`), gated open-loop external web research findings (`origin: external`, Proof Tiers `T1` to `T4`), and user-combined insights (`origin: merged`). Internal insights are scored deterministically (`direct` `+35`, `secondary` `+15`, cross-project `+10`, capped at `+60/day` and `200` max, `-40` disconfirmation) with 8-day exponential idle decay (`-1, -2, -4, -8, -16, -32, -64, -128`). Insights at `100+` points may include a lightweight `promotion_note` for human review.
4. **Graveyard (`graveyard/`)**: Retired, merged, or decayed (`0` points) cards move here automatically out of active memory and can be revived later via `revive` or the MCP App.

> **Strict Safety Boundary**: Dreams writes ONLY inside `~/.agents/dreams/` (plus `${PLUGIN_DATA}/.env` during explicit setup and an optional user scheduler entry when `setup --install-schedule` is requested). Dreams never mutates user repositories or external skills, plugins, or `GEMINI.md` without explicit human approval.

---

## MCP Tools First (`open_dreams` + 5 Programmatic Tools)

Dreams exposes **6 model-visible MCP tools**: 1 eager UI entrypoint (`open_dreams`) and 5 lazy-loaded programmatic tools backed by the same server `jobMgr` and storage layer as the UI. **Prefer these MCP tools over shelling out to the CLI** so edits, schedules, and background runs stay in sync with an open Dreams window:

| Tool | Actions / Parameters | Purpose |
| :--- | :--- | :--- |
| **`open_dreams`** *(eager)* | `tab` (`insights`, `episodes`, `atlas`, `graveyard`, `skills`, `routine`), `view` (`list`, `tree`, `cosmos` for `atlas`), `territory`, `card` | Open or focus the full-page Global MCP App directly on the requested tab, graph view, or card. |
| **`dreams_memory`** | `list`, `read`, `search`, `graph`, `stats`, `revive`, `delete`, `delete_all` | Browse, search (`recall`), read resolved supporting episodes, inspect the Atlas memory graph, check telemetry stats, revive archived cards, or archive/delete cards (`confirm: true` required for permanent `graveyard/*` deletes and `delete_all`). |
| **`dreams_research`** | `dig_deeper`, `combine` | Start web-grounded deep research on a card or merge 2+ insights into one unified insight (archiving originals to `graveyard/`). |
| **`dreams_routine`** | `get`, `save`, `run`, `jobs`, `job_status`, `cancel` | Read or update `pipeline.json`, launch `all`/`nap`/single-step runs with live UI progress, and inspect or cancel background jobs. |
| **`dreams_skills`** | `list`, `draft`, `revise`, `promote`, `discard`, `set_prompt` | Manage promotion-ready candidates, `SKILL.md` drafts inside `~/.agents/dreams/skill_drafts/`, promoted skill records, and the custom skill prompt. Never edits external skill repos. |
| **`dreams_config`** | `get`, `save`, `set_schedule`, `list_models`, `test_model` | Read or save non-secret preferences and secret-free `auth` readiness, toggle/update the nightly OS schedule, list Gemini models, or run a zero-fallback model probe. |

> **App AI credentials boundary**: Raw API keys are never accepted in chat, model tools, or settings JSON. `dreams_config` is strictly non-secret; credential tools remain UI-only (`visibility: ["app"]`). When an App AI action runs without a valid `${PLUGIN_DATA}/.env`, call `open_dreams` and open **Settings (`⌘,`)** -> **Configure App AI** (or run the `setup auth` CLI below).

Reserve the shell CLI subcommands below for headless automation, cron scripts, strict bundle checks (`status --strict`), standalone `setup auth`, and raw transcript tracing (`trace --raw`).

---

## Resolving `<PLUGIN_DIR>` Portably

This `SKILL.md` file lives at `<PLUGIN_DIR>/skills/dreams/SKILL.md`. Derive `<PLUGIN_DIR>` directly from the path you just read (for example `~/.gemini/config/plugins/dreams`). Invoke the Go CLI through the bundled launcher script (or directly as `dreams` if installed on `PATH`):

```bash
node "<PLUGIN_DIR>/bin/launch.mjs" <subcommand>
```

Never hardcode a specific username or checkout directory.

---

## 1. Installation and Prerequisites

Dreams ships as a single Go binary (`dreams`) that talks directly to the Gemini Developer API or Gemini Enterprise using the official Go GenAI SDK (no Python runtime and no external CLI wrappers required).

### Installing on a clean machine

Install directly as an Antigravity plugin (no Go toolchain required):

```bash
agy plugin install https://github.com/danicat/dreams
```

On first run, `bin/launch.mjs` automatically downloads and SHA-256-verifies the matching release binary from [GitHub Releases](https://github.com/danicat/dreams/releases) for macOS, Linux, or Windows and caches it in `${PLUGIN_DATA}/bin/` (leaving `<PLUGIN_DIR>` read-only). Local builds (`go build -o <PLUGIN_DIR>/bin/dreams ./cmd/dreams`) take priority without network access.

### Step 1: Run the built-in diagnostic check

```bash
node "<PLUGIN_DIR>/bin/launch.mjs" setup --check
```

`setup --check` verifies the `dreams` binary, Gemini Developer API key (`GEMINI_API_KEY` / `GOOGLE_API_KEY`) or Gemini Enterprise ADC credentials (`GOOGLE_GENAI_USE_ENTERPRISE=true`), Antigravity transcript discovery (`~/.gemini/antigravity/brain`), memory bundle initialization (`~/.agents/dreams`), and nightly scheduler status.

### Step 2: Configure AI authentication (required for consolidation and in-app AI)

For intentional, secret-free setup of `${PLUGIN_DATA}/.env` (`~/.gemini/antigravity/plugin_data/dreams/.env`, mode `0600`), open **Configure App AI** in Dreams (triggered on demand by App AI actions and reachable anytime via **Settings (`⌘,`)**) or run `setup auth`:

- **Gemini Enterprise (Google Cloud ADC):** `node "<PLUGIN_DIR>/bin/launch.mjs" setup auth --enterprise <project-id> --location global` (after `gcloud auth application-default login`).
- **Gemini Developer API Key:** Run `node "<PLUGIN_DIR>/bin/launch.mjs" setup auth --init` and `node "<PLUGIN_DIR>/bin/launch.mjs" setup auth --path`, then add `GOOGLE_GENAI_USE_ENTERPRISE=false` and `GEMINI_API_KEY=<your-api-key>` directly to that `.env` file (never ask for API keys in chat).

### Step 3: Verify

After updating `${PLUGIN_DATA}/.env`, click **Refresh** / **Test** in the Dreams UI (or verify from the CLI):

```bash
node "<PLUGIN_DIR>/bin/launch.mjs" setup --check
```

Confirm the output shows `Gemini auth: OK` before running an initial nap or opening the Dreams UI.

---

## 2. Configuration and Nightly Scheduling

### Environment variables and CLI overrides

| Setting | Default | Override Flag / Env Var |
| :--- | :--- | :--- |
| Memory bundle path | `~/.agents/dreams` | `--okf-dir <path>` or `DREAM_OKF_DIR` |
| Transcript root | `~/.gemini/antigravity/brain` | `--brain-dir <path>` |
| Standard pass model | `gemini-4-neon` (`medium` thinking) | `DREAM_MODEL`, `--map-model`, `--spatial-model`, `--associative-model`, `--research-model`, `--thinking-level` |
| Deep Research agent | `deep-research-preview-04-2026` (max `2` / run) | `DREAM_DEEP_RESEARCH_AGENT`, `--deep-research-agent`, `--max-deep-research <N>`, `--no-research` |
| Fast `--nap` model | `gemini-4-hydrogen` (`low` thinking, skips Diamond 2) | `DREAM_NAP_MODEL`, `--nap` |
| Parallel workers | `4` | `--workers <N>` |
| Local telemetry | Enabled (`telemetry.jsonl`) | `DREAM_DISABLE_TELEMETRY=1` |

> **Thinking budget note**: Avoid high thinking budgets on large Associative Reduce passes; `medium` (on `gemini-4-neon`) or `low` (on `gemini-4-hydrogen`) completes reliably without exhausting the output token ceiling.

### Bootstrapping memory on first install

On a brand-new installation with an existing session history, run a **fast nap** first to build your initial `episodes/`, `atlas/`, and `insights/` bundle quickly at low quota cost:

```bash
# Preview qualifying session deltas without calling Gemini
node "<PLUGIN_DIR>/bin/launch.mjs" run --dry-run

# Fast initial bootstrap (gemini-4-hydrogen, low thinking, skips Diamond 2)
node "<PLUGIN_DIR>/bin/launch.mjs" run --nap
```

### Scheduling automatic nightly consolidation (3:00 AM)

Install (or remove) a background nightly job (`launchd` on macOS, user `crontab` on Linux, Task Scheduler on Windows) that runs incremental consolidation while you sleep and logs to `~/.agents/dreams/dream.log`:

```bash
# Install nightly 3:00 AM schedule
node "<PLUGIN_DIR>/bin/launch.mjs" setup --install-schedule --hour 3 --minute 0

# Remove the nightly schedule
node "<PLUGIN_DIR>/bin/launch.mjs" setup --uninstall-schedule
```

---

## 3. Daily Usage: Reading, Searching, Tracing, and Reviving

### Pulling memory during normal coding turns

- At the start of every root human session, `node ./bin/launch.mjs hook session-start` reads `manifest.json` in under 5 ms (with zero LLM initialization) and injects workspace-matched `atlas/` and `insights/` entries with `Read when:` and `Covers:` triggers.
- Always open those Markdown files with the native **`read_file`** tool (works inside read-only subagents too). Telemetry harvests `read_file` opens from transcripts automatically.

### Searching and tracing provenance (`recall` and `trace`)

```bash
# Print the full root memory index
node "<PLUGIN_DIR>/bin/launch.mjs" recall --all

# Search across Atlas, Insights, Episodes, and Graveyard
node "<PLUGIN_DIR>/bin/launch.mjs" recall mcp app roots

# View one project's full architecture guide, linked insights, and recent episodes
node "<PLUGIN_DIR>/bin/launch.mjs" recall --territory my-project

# Trace any insight, atlas guide, or episode down to raw transcript turns
node "<PLUGIN_DIR>/bin/launch.mjs" trace <slug-or-episode-id> --raw
```

### Running manual consolidation passes

```bash
# Standard incremental Double-Diamond run (Diamond 1 local + Diamond 2 gated research)
node "<PLUGIN_DIR>/bin/launch.mjs" run

# Run Diamond 2 (Research Gate + Two-Tier Sweep + Discovery Synthesis) only
node "<PLUGIN_DIR>/bin/launch.mjs" run --research-only

# Run local Diamond 1 without external research
node "<PLUGIN_DIR>/bin/launch.mjs" run --no-research

# Re-run a specific step on existing episodes without re-mapping
node "<PLUGIN_DIR>/bin/launch.mjs" run --step spatial --territories my-api,my-cli
node "<PLUGIN_DIR>/bin/launch.mjs" run --associative-only

# Rebuild index.md and manifest.json without LLM calls
node "<PLUGIN_DIR>/bin/launch.mjs" run --sync-only
```

### Checking health, usage telemetry, and reviving cards (`status`, `stats`, `revive`)

```bash
# Validate frontmatter, relative links, and raw transcript provenance
node "<PLUGIN_DIR>/bin/launch.mjs" status --strict

# Harvest transcript read_file opens and view SessionStart pull rates and search misses
node "<PLUGIN_DIR>/bin/launch.mjs" stats
node "<PLUGIN_DIR>/bin/launch.mjs" stats --days 7 --json

# Revive an archived card from graveyard/ back into insights/
node "<PLUGIN_DIR>/bin/launch.mjs" revive <slug>
```
