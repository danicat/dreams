<p align="center">
  <img src="assets/dreams_logo.png" alt="Dreams Logo" width="420">
</p>

<p align="center">
  <img src="assets/suyaa_cat.png" alt="Princess Suyaa Mascot" width="240">
</p>

<p align="center">
  <strong>Double-Diamond memory and open-box discovery engine for Antigravity agents.</strong><br>
  Powered by <em>Princess Suyaa</em>: wakes up at 3:00 AM, trims session noise, scouts external alternatives, tucks stale ideas into the graveyard, and goes right back to sleep.
</p>

---

## Overview

**Dreams** is a single-binary Go plugin and MCP App that consolidates coding sessions into **Open Knowledge Format (OKF v0.3)** at `~/.agents/dreams/` (override via `DREAM_OKF_DIR`). It combines deterministic integer scoring, exponential idle decay, graveyard retention, zero-friction usage telemetry, and unbroken provenance back to raw session transcripts.

## Architecture

1. **Daily Decay**: Recomputes integer evidence scores (`direct` +35, `secondary` +15, cross-project +10, per-territory daily deduplication capped at `+60/day` and `200` max, `-40` disconfirmation, and 8-day exponential idle decay `-1, -2, -4, -8, -16, -32, -64, -128`). Internal insights reaching `0` points move to `graveyard/` where you can inspect or revive them later.
2. **Diamond 1: Map (`episodes/`)**: Linear incremental streaming pass over unseen root transcripts. Emits `0..N` focused episodic memories per session delta, preserving subagent delegations and returns, verbatim human quotes, `[Step N]` citations, and raw transcript provenance.
3. **Diamond 1: Spatial Reduce (`atlas/<project>.md`)**: Parallel incremental project guides grouping, deduplicating, and pruning active ADR rules and traps in place (at most 6 atomic single-subject decisions per project, with disk-verified `workspace_markers` and `Read when` triggers).
4. **Diamond 1: Associative Reduce (`insights/<slug>.md`)**: Synthesizes non-obvious cross-project playbooks (`origin: internal`) filtered by cold-review checks and installed skill de-overlap, adding a lightweight `promotion_note` on high-scoring insights (`>= 100` points).
5. **Diamond 2: Open-Box Research (`insights/<slug>.md`)**: Gated external discovery pass (skipped on idle days and under `--nap`). A Research Gate emits `0..3` high-leverage leads (defaulting to `[]` for routine days), runs grounded web search and capped Deep Research, filters by Proof Tier (`T1` to `T4`), and writes `insights/` cards (`origin: external`) only for genuinely new alternatives or abstractions.
6. **Global MCP App & Fast SessionStart Hook**:
   - **`open_dreams` Global MCP App**: Full-page workspace with five top-level tabs (**Insights**, **Episodes**, **Atlas**, **Skills**, and **Routine**), landing directly on **Insights** with supporting-episode drill-down, card freshness timestamps, List / Tree / Cosmos views, Graveyard restore, Dig deeper, Combine, Skill drafting, and Double-Diamond routine & nightly scheduler health controls.
   - **Low-latency `SessionStart` hook**: Reads `manifest.json` directly in milliseconds without initializing any LLM client, injecting workspace-matched `atlas/` and `insights/` triggers.
   - **Zero-friction telemetry**: `telemetry.jsonl` tracks `SessionStart` impressions, `recall`/`trace` queries, and `read_file` opens harvested directly from transcripts under its own lock.

## Installation

### Option 1: Antigravity Plugin

Install directly as an Antigravity plugin (bundles the `open_dreams` Global MCP App, `SessionStart` hook, `rules/AGENTS.md`, and `dreams` skill):

```bash
agy plugin install https://github.com/danicat/dreams
```

No Go toolchain or manual binary download is required. On first launch, the launcher automatically downloads and SHA-256-verifies the matching release binary for macOS (`arm64`/`amd64`), Linux (`amd64`/`arm64`), or Windows (`amd64`) from [GitHub Releases](https://github.com/danicat/dreams/releases) and caches it in `${PLUGIN_DATA}/bin/` (keeping the installed plugin directory strictly read-only). Local source builds (`go build -o bin/dreams ./cmd/dreams`) always take priority without hitting the network.

### Configuring AI Authentication

Dreams stores credentials in `${PLUGIN_DATA}/.env` (`~/.gemini/antigravity/plugin_data/dreams/.env`, mode `0600`), which survives plugin updates and is shared by the MCP App, CLI commands, and nightly scheduled jobs. Raw API keys are never entered in the UI or pasted into chat.

> **Why separate credentials from Antigravity?** Dreams runs unattended at 3:00 AM via your OS scheduler (even when the Antigravity App is closed), uses parallel workers with strict JSON schemas for deterministic scoring, works standalone via `go install`, and avoids spawning nightly chat threads in your sidebar. Antigravity also does not currently expose MCP `sampling/createMessage` to MCP Apps, so Dreams calls the Gemini API directly with your chosen project or key.

Dreams opens directly onto **Insights** so you can browse cards, inspect episodes, search your atlas, and manage graveyard entries without configuring credentials first. When you trigger an App AI action (such as **Run routine**, **Dig deeper**, **Combine**, or **Draft skill**) without credentials configured — or whenever you open **Settings (`⌘,`)** -> **Configure App AI** — the **Configure App AI** dialog prompts you to choose a backend:

- **Gemini Enterprise / Vertex AI (recommended, no static API keys)**: Run `gcloud auth application-default login` once in your terminal, enter your Google Cloud Project ID and Location (`global`), click **Save**, click **Test**, then **Continue**.
- **API Key (Google AI Studio)**: Add `GOOGLE_GENAI_USE_ENTERPRISE=false` and `GEMINI_API_KEY=<your-key>` to the displayed `.env` path, click **Refresh** to verify the key, then **Continue**.

You can also configure credentials from the terminal:

```bash
# Option A: Gemini Enterprise with Google Cloud ADC
gcloud auth application-default login
dreams setup auth --enterprise <your-gcp-project-id> --location global

# Option B: Gemini Developer API Key (initialize .env, then edit it locally)
dreams setup auth --init
dreams setup auth --path
# Add GOOGLE_GENAI_USE_ENTERPRISE=false and GEMINI_API_KEY=<your-key> to that .env file
```

Verify with `dreams setup --check`, then open **Dreams** from the sidebar to:
1. Click **Run initial nap** to bootstrap your initial memory bundle.
2. Toggle the **Nightly** schedule bar (default `03:00`, backed by `launchd` on macOS, `crontab` on Linux, or Task Scheduler on Windows).

### Option 2: Standalone Go CLI

Install the single binary directly with Go (embeds the built UI bundle, no Node.js required):

```bash
go install github.com/danicat/dreams/cmd/dreams@latest
```

Configure either `GEMINI_API_KEY` / `GOOGLE_API_KEY` (Gemini Developer API) or Gemini Enterprise ADC (`GOOGLE_GENAI_USE_ENTERPRISE=true`, `GOOGLE_CLOUD_PROJECT`, `GOOGLE_CLOUD_LOCATION`), then run:

```bash
dreams setup --check
dreams run --nap
dreams setup --install-schedule --hour 3 --minute 0
```

## CLI Usage

```bash
# Nightly / incremental Double-Diamond run (Diamond 1 local + Diamond 2 gated research)
dreams run

# Fast local nap mode (Diamond 1 only, skips external research)
dreams run --nap

# Run Diamond 2 (Research Gate + Grounded Search + Deep Research) only
dreams run --research-only

# Run a specific step on existing episodes without re-mapping
dreams run --step spatial --territories my-api,my-cli
dreams run --associative-only

# Rebuild index.md and manifest.json without LLM calls
dreams run --sync-only

# Start the stdio MCP server (used automatically by mcp_config.json)
dreams mcp

# Search across Atlas, Insights, Episodes, and Graveyard
dreams recall --all
dreams recall --territory my-api
dreams recall mcp app embed

# Drill down from any card to grounding episodes and raw transcript turns
dreams trace <slug-or-episode-id> --raw

# Revive an archived insight from graveyard/
dreams revive <slug>

# Check bundle health, inspect usage telemetry, and manage the nightly schedule
dreams status --strict
dreams stats --days 7
dreams stats --json
dreams setup --check
dreams setup --install-schedule --hour 3 --minute 0
dreams setup --uninstall-schedule
```

## Mascot & Assets

- `assets/logo.svg`: `128x128` Cat-Verse plugin sticker icon (`dr-sticker-halo`).
- `assets/dreams_logo.png`: Cat-Verse pastel sticker wordmark.
- `assets/suyaa_cat.png`: Princess Suyaa (Cat Form, primary README mascot).
- `assets/suyaa_catgirl.png`: Princess Suyaa (Cat-Girl Form).

## License

Apache-2.0

## Disclaimer

This is not an officially supported Google product.

---

<p align="center">
  <a href="https://github.com/danicat/chibiten">← Chibiten</a>
  &nbsp;&nbsp;|&nbsp;&nbsp;
  <a href="https://danicat.dev">=^.^= Cat-Verse Plugins</a>
  &nbsp;&nbsp;|&nbsp;&nbsp;
  <a href="https://github.com/danicat/game-studio">Game Studio →</a>
</p>
