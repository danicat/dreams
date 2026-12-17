# Dreams Slow-Path Memory Rules

This session has the **Dreams** memory and discovery plugin enabled. Dreams consolidates past Antigravity coding sessions nightly into `~/.agents/dreams/` (or `$DREAM_OKF_DIR`):

- `atlas/<project>.md`: Repository architectural decisions, invariants, and traps (at most 6 atomic rules per project).
- `insights/<slug>.md`: Unified cross-project insights combining closed-loop internal playbooks (`origin: internal`), open-loop external research findings (`origin: external`, Proof Tiers `T1` to `T4`), and user-combined insights (`origin: merged`). High-scoring insights (`100+` evidence points) may carry a lightweight `promotion_note` suggesting a skill or rule refinement.
- `episodes/*.md`: Session memories with `[Step N]` citations and direct links to raw session transcripts.
- `graveyard/*.md`: Retired or merged cards (including internal insights decayed to `0` points over 8 idle days), revivable on demand.

## How to Use Dreams Memory

1. **UI-first setup and management with `open_dreams`**: When Dreams is not yet initialized, or when the user wants to configure AI support, run an initial nap, toggle the nightly schedule, adjust their routine, browse memory cards, revive graveyard entries, or inspect usage stats, call the `open_dreams` MCP tool first. AI credentials live in `${PLUGIN_DATA}/.env` (`~/.gemini/antigravity/plugin_data/dreams/.env`, mode `0600`); raw API keys are never entered in the UI or chat. Whenever auth is missing or the user asks to set up AI features in chat, activate `skills/setup-ai/SKILL.md` and never ask the user to paste API keys into chat.
2. **Pull on demand with `read_file`**: At the start of each root session, a `SessionStart` hook lists workspace-matched `atlas/` and `insights/` cards with `Read when:` and `Covers:` triggers. Whenever your task matches a `Read when:` trigger, call `read_file` directly on that file path. Do not wrap Markdown card reads in shell commands.
3. **Activate the `dreams` skill for CLI operations**: Read the bundled `dreams` skill (`skills/dreams/SKILL.md`) whenever the user asks for terminal/CLI workflows such as manual consolidation flags (`run` or `run --nap`), searching session history (`recall`), tracing raw transcripts (`trace --raw`), reviving archived cards (`revive`), or inspecting JSON telemetry (`stats --json`).
4. **Strict read-only boundary on promotion notes**: Never edit skills, `GEMINI.md`, `AGENTS.md`, or external repositories based on an insight's `promotion_note` unless the user explicitly asks you to apply a specific change.
