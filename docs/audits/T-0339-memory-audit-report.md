# T-0339 Dreams Memory Audit Report

The Dreams memory bundle at `~/.agents/dreams` now passes strict validation with zero issues. All 29 atlas guides, 10 insights, and 515 surviving episodes use real repository territories and plain-English formatting, with 3 low-signal episodes, 1 stale skill draft, and 8 dead source links removed.

## Before and After Summary

| Metric | Before | After | Change |
| :--- | ---: | ---: | :--- |
| Bundle validation issues (`dreams status`) | 8 | 0 | All broken episode source references resolved |
| Atlas guides (`atlas/`) | 29 | 29 | `atlas/game-studio.md` expanded from 4 to 6 ADRs |
| Active insights (`insights/`) | 10 | 10 | 4 insights repaired, 7 internal insights rewritten in plain English |
| Active episodes (`episodes/`) | 518 | 515 | 3 transient episodes moved to `graveyard/` |
| Retired episodes (`graveyard/`) | 102 | 105 | +3 retired with explicit `retired_reason` metadata |
| Stale skill drafts (`skill_drafts/`) | 1 | 0 | Removed superseded Dec 20 draft |
| Stale alias territories (`agy-game-studio`) | 53 | 0 | Consolidated into real repo name `game-studio` |
| Arrow shorthand (`->`) in atlas and insights | 26 | 0 | Replaced with direct plain-English sentences |
| Em dashes (`—`) across all bundle docs | 0 | 0 | Verified zero across atlas, insights, and episodes |

## Pruned Assets and Reasons

### Episodes Retired to `graveyard/`
- `20261218_e9233777_s152-225_p2.md`: Transient vendor pricing shortlist (Typefully vs. Zernio and Postiz) backed only by secondary evidence with no enduring engineering rule.
- `20261209_bcf79b52_s0-185.md`: One-off 2026 Year in Review poster layout iteration with no cross-project or evergreen engineering signal.
- `20261216_a8fbbd7d_s4900-5079_p2.md`: Transient pre-commit hold snapshot superseded by later Game Studio storage, caching, and pure-Go refactors.

### Stale Draft Removed
- `skill_drafts/antigravity-mcp-apps-playbook.json`: Superseded Dec 20 draft replaced by the active Dec 29 `insights/antigravity-mcp-apps-playbook.md` guide and the published `mcp-app-design` skill.

### Broken Source References Removed (8 Validation Errors Fixed)
All 8 broken `../episodes/...` source links pointed to duplicate or superseded episodes already retired to `graveyard/`. Removing them and their matching `evidence_events` entries brought validation to zero errors:
- `insights/antigravity-agentapi-messaging-limits.md`: Removed `20261224_c8b3a3c1_s0-143_p2.md` and `20261226_4b1d02bc_s94-366_p5.md`.
- `insights/antigravity-mcp-apps-playbook.md`: Removed `20261126_57774b73_s1785-1815.md`, `20261130_76782540_s0-158_p2.md`, `20261210_1cf7d8cf_s0-152_p2.md`, and `20261218_da0af447_s284-685_p2.md`.
- `insights/charm-vhs-recording-traps.md`: Removed `20261228_c8b3a3c1_s1908-2847_p3.md`.
- `insights/codemender-local-scan-and-fix-traps.md`: Removed `20261224_ee8bd26c_s1883-2180_p2.md`.

## Territory Consolidation

- Renamed `agy-game-studio` to the real repository name `game-studio` across 53 episodes so all 55 Game Studio episodes resolve under one territory matching `atlas/game-studio.md`.
- Normalized 0-space YAML list indentation in `territories:` blocks across 78 episodes to canonical 2-space indentation.
- Verified zero generic folder territories (`internal`, `cmd`, `docs`, `ui`, `examples`, `mcp`) remain across atlas guides, insights, and episodes.
- Expanded `atlas/game-studio.md` from 4 to 6 architectural rules by pulling in loopback HTTP transfer limits, pure-Go release builds, and persistent opaque chroma sheets from the consolidated `game-studio` episodes.

## Before and After Excerpts

### Example 1: `insights/antigravity-mcp-apps-playbook.md` (`## Traps`)

**Before:**
```markdown
- Writing binaries or state into PLUGIN_ROOT, or redeclaring PLUGIN_ROOT/PLUGIN_DATA in mcp_config.json -> read-only installs crash and strict validation fails.
- Returning full JSON only in structuredContent with a short content[0].text string -> Antigravity hides structuredContent and leaves AI agents blind.
```

**After:**
```markdown
- Writing binaries or state into `PLUGIN_ROOT`, or redeclaring `PLUGIN_ROOT` or `PLUGIN_DATA` in `mcp_config.json`, crashes read-only installs and fails strict validation.
- Returning full JSON only in `structuredContent` with a short `content[0].text` summary blinds AI agents because Antigravity hides `structuredContent` from the model.
```

### Example 2: `insights/go-clean-home-tempdir-test-traps.md` (`## Traps`)

**Before:**
```markdown
- Setting HOME=t.TempDir() under go test -race -> Go toolchain telemetry writes background files that race with temp-dir cleanup.
- Asserting config paths do not start with /tmp/ when HOME=t.TempDir() -> Linux CI fails because t.TempDir() lives under /tmp/.
```

**After:**
```markdown
- Setting `HOME=t.TempDir()` under `go test -race` triggers background Go toolchain telemetry writes that race with temp-directory cleanup.
- Asserting that config paths do not start with `/tmp/` when `HOME=t.TempDir()` breaks Linux CI because `t.TempDir()` lives under `/tmp/`.
```

### Example 3: `atlas/game-studio.md` (Consolidated Rules Added)

**Before:**
- Covered only 4 ADRs from 2 Dec 28 episodes because 53 older episodes were stranded under `agy-game-studio`.

**After:**
- Added ADR 5 (`Transfer Large WASM and MP4 Payloads Over Loopback HTTP`) and ADR 6 (`Keep Persistent Opaque Chroma Sheets as Sprite Edit Source of Truth`) with direct provenance links to the consolidated `game-studio` episodes.

## Verification Proof

- `go run ./cmd/dreams run --sync-only` -> `Synced (sync-only): atlas=29 insights=10 graveyard=105`
- `go run ./cmd/dreams status` -> `Atlas: 29, Insights: 10, Graveyard: 105, Pending episodes: 0, Validation: 0 issue(s)`
- `go test ./...` -> All 14 Go packages passed (`ok`).
