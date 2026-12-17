---
name: setup-ai
description: >-
  Configure intentional Layer 1 AI credentials for Dreams in ${PLUGIN_DATA}/.env
  (mode 0600) without ever pasting API keys into chat. Activate when the user
  asks to set up or enable AI features for Dreams, or when Dreams reports
  missing authentication.
license: Apache-2.0
metadata:
  category: setup
  tags: "dreams, setup, auth, credentials, env, gemini-enterprise, api-key"
---

# Set Up AI Features for Dreams

This skill guides the user through intentionally configuring Layer 1 AI credentials for **Dreams** in `${PLUGIN_DATA}/.env` (`~/.gemini/antigravity/plugin_data/dreams/.env`, mode `0600`).

> **Security rule (non-negotiable):** NEVER ask the user to paste an API key or secret token into chat. Secrets pasted in chat persist in session transcripts.

> **Why Dreams uses separate AI credentials (if the user asks):** Dreams runs unattended overnight via the OS scheduler (even when Antigravity is closed), calls Gemini in parallel with strict JSON schemas for deterministic scoring, works standalone as a CLI, and avoids creating nightly chat clutter in the sidebar. Antigravity does not currently expose MCP `sampling/createMessage` to MCP Apps, so Dreams uses its own intentional credentials in `${PLUGIN_DATA}/.env`.

## Resolve `<PLUGIN_DIR>`

This file lives at `<PLUGIN_DIR>/skills/setup-ai/SKILL.md`. Derive `<PLUGIN_DIR>` from this path and invoke the cross-platform launcher (works on macOS, Linux, and Windows):

```bash
node "<PLUGIN_DIR>/bin/launch.mjs" setup auth <flags>
```

## Step 1: Check current status

Run the secret-free diagnostic first:

```bash
node "<PLUGIN_DIR>/bin/launch.mjs" setup auth --check
```

If `Auth: OK` is already reported, tell the user which backend and `.env` file are active and ask if they want to change it before modifying anything.

## Step 2: Ask the user which provider they want to bill

Never silently auto-select a Google Cloud project or API key. Ask the user to choose one of the two supported backends:

1. **Gemini Enterprise (Google Cloud ADC)** — recommended if they use Google Cloud (no static API keys).
2. **Gemini Developer API (API Key)** — uses a Google AI Studio key (`GEMINI_API_KEY`).

## Step 3A: If the user chooses Gemini Enterprise (Google Cloud ADC)

1. Confirm the exact **Google Cloud Project ID** and **Location** (default `global` for Gemini 4 models) they want billed.
2. Run the setup command to write `${PLUGIN_DATA}/.env`:
   ```bash
   node "<PLUGIN_DIR>/bin/launch.mjs" setup auth --enterprise "<PROJECT_ID>" --location "<LOCATION>"
   ```
3. If the command notes that Application Default Credentials are missing, ask the user to run this command in their own terminal:
   ```bash
   gcloud auth application-default login
   ```

## Step 3B: If the user chooses Gemini Developer API (API Key)

1. Initialize the `.env` template so the file exists at the exact path:
   ```bash
   node "<PLUGIN_DIR>/bin/launch.mjs" setup auth --init
   ```
2. Do **not** ask for the key in chat. Give the user the two safe ways to enter it themselves:
   - **Silent terminal prompt (recommended):** run this in their own terminal (input is hidden):
     ```bash
     node "<PLUGIN_DIR>/bin/launch.mjs" setup auth --set-secret GEMINI_API_KEY
     ```
   - **Direct file edit:** open `~/.gemini/antigravity/plugin_data/dreams/.env`, uncomment `GOOGLE_GENAI_USE_ENTERPRISE=false` and `GEMINI_API_KEY=...`, paste their key from https://aistudio.google.com/apikey, and save.
3. Wait for the user to confirm they have saved the key.

## Step 4: Reload and verify

Reload the Dreams plugin so the running MCP server loads the new `.env`, then verify with `--check`:

```bash
agy plugin disable dreams && sleep 1 && agy plugin enable dreams
node "<PLUGIN_DIR>/bin/launch.mjs" setup auth --check
```

Report the verified backend and `.env` path to the user (never printing any secret values).
