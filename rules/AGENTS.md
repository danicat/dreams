# Dreams Slow-Path Memory Rules

This session has the **Dreams** memory and discovery plugin enabled. Dreams consolidates past Antigravity coding sessions nightly into `~/.agents/dreams/` (or `$DREAM_OKF_DIR`):

- `atlas/<project>.md`: Repository architectural decisions, invariants, and traps (at most 6 atomic rules per project).
- `insights/<slug>.md`: Unified cross-project insights combining closed-loop internal playbooks (`origin: internal`), open-loop external research findings (`origin: external`, Proof Tiers `T1` to `T4`), and user-combined insights (`origin: merged`). Evidence scores rank high-value insights at the top without idle decay or automatic archiving.
- `episodes/*.md`: Session memories with `[Step N]` citations and direct links to raw session transcripts.
- `graveyard/*.md`: Manually deleted or merged cards, revivable on demand.

## How to Use Dreams Memory

1. **Interactive UI with `open_dreams`**: When the user wants to browse memory visually, inspect Atlas Tree/Cosmos graphs, configure App AI credentials, or monitor a routine interactively, call `open_dreams` (supports `tab`: `insights`, `episodes`, `atlas`, `graveyard`, `routine`, optional `view`: `list`, `tree`, `cosmos` for `atlas`, plus `territory` and `card`). Never ask the user to paste raw API keys into chat; direct App AI credential setup or changes to **Configure App AI** (opened on demand when running App AI actions and reachable anytime via **Settings (`⌘,`)**).
2. **Programmatic MCP tools first**: Prefer Dreams' 4 model-visible programmatic MCP tools over shell CLI commands so state and running jobs stay synchronized with any open Dreams window:
   - `dreams_memory`: `list`, `read`, `search`, `refresh`, `graph`, `stats`, `revive`, `delete`, `delete_all` (`confirm: true` required for permanent `graveyard/*` deletes and `delete_all`).
   - `dreams_research`: `dig_deeper`, `combine`.
   - `dreams_routine`: `get`, `save`, `run`, `jobs`, `job_status`, `cancel`.
   - `dreams_config`: `get`, `save`, `set_schedule`, `list_models`, `test_model` (strictly non-secret; includes secret-free `auth` readiness).
3. **Pull SessionStart and refresh cards directly with `read_file`**: At the start of each root session, `SessionStart` lists workspace-matched `atlas/` and `insights/` cards with `Read when:` and `Covers:` triggers; during long-running sessions, `PreInvocation` injects compact delta refreshes for newly consolidated `atlas/`, `episodes/`, and `insights/` cards (and persistent agents can pull deltas on demand with `dreams_memory(action: "refresh", since: "...")`). Whenever your task matches a `Read when:` trigger, call `read_file` directly on that file path. Do not wrap Markdown card reads in shell commands.
4. **Reserve the CLI for headless scripts and raw transcript tracing**: Read the bundled `dreams` skill (`skills/dreams/SKILL.md`) when you need raw transcript tracing (`trace --raw`), bundle validation (`status --strict`), standalone `setup auth` CLI commands, or headless cron/terminal runs.
5. **Strict read-only boundary on promotion notes**: Never edit skills, `GEMINI.md`, `AGENTS.md`, or external repositories based on an insight's `promotion_note` unless the user explicitly asks you to apply a specific change.
