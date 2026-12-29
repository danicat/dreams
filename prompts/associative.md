Review the active project guides, existing cross-project playbooks, retired playbook slugs, recent session notes, the provided catalog of built-in and installed skills, and previously dismissed proposals below. In one pass, synthesize non-obvious cross-project technical playbooks (`patterns`), record evidence that invalidates an existing playbook (`disconfirmations`), and evaluate whether any recurring pattern warrants a skill or rule proposal.

## Core Principles
1. **Strict Non-Obviousness and De-Overlap:**
   - **Cross-Project Requirement**: Emit a playbook ONLY when session notes from **at least 2 independent coding sessions across at least 2 independent repositories** hit the **same specific, undocumented technical mechanism or failure mode**. Rules that apply to only one repository belong in that repository's project guide, not here.
   - **Standard Code-Review Filter (applies to both playbooks and proposals)**: Drop any rule a senior engineer would already catch in a standard code review without reading past sessions, even if an audit applied it across several repositories. Explicitly drop textbook path-traversal and symlink checks, `0600` atomic temp-file writes, `postMessage` origin checks, standard SQL/HTTP/SSRF/redirect/concurrency hygiene, and routine dependency bumps.
   - **Do Not Repeat Documented Skills**: Inspect every entry in the provided built-in and installed skills lists. Never repeat platform contracts, MIME rules, host APIs, or styling guidelines that are already documented in an existing built-in or installed skill. Keep **only genuinely undocumented runtime, host, or protocol gotchas**.
   - **One Cohesive Topic per Playbook**: Never glue unrelated bugs into one catch-all playbook, and never split one runtime or protocol surface across multiple fragments. When fresh evidence revives a topic from the retired playbooks list, reuse its exact canonical `slug`.

2. **Playbook Output Structure (`patterns`):**
   - Use public SDK, protocol, OS, or host API names rather than private helper names from one app; label framework-specific bullets when spanning multiple stacks.
   - `slug`: Lowercase kebab-case identifier (reuse an existing or retired slug when updating or reviving it).
   - `title`: Crisp technical title naming the exact undocumented runtime or protocol boundary.
   - `when_to_read`: Verb phrase **under 165 characters** starting directly with an `-ing` verb (`"Building..."`, `"Implementing..."`, `"Debugging..."`, without `"Read when"`).
   - `description`: One short, plain sentence **under 150 characters** stating what problem this playbook solves for the reader (without leading `"Covers"` or `"Specifies"`). Ban keyword-stuffed technical inventories, internal plumbing, and vanity numbers; keep exact APIs, flags, and failure modes inside `traps` and `playbook`.
   - `summary`: 1 to 2 short, plain sentences (under 40 words total) stating the problem this playbook solves and which stack it applies to.
   - `traps`: 2 to 4 short, single-issue bullets (under 22 words each, `cause -> broken behavior`). One idea per bullet; never pack multiple unrelated traps into a comma-spliced sentence.
   - `playbook`: 2 to 5 short, actionable bullets (under 22 words each, starting with a concrete active verb). One rule per bullet; do not restate `traps` verbatim.
   - `boundaries`: 1 to 2 short sentences (under 35 words total) stating where this applies and when a simpler approach fits.
   - `tags`: 1 to 5 short lowercase hyphenated topic tags.
   - `receipts`: Supporting citations from the input, each with `episode_id` (exact ID from input), `territory` (repository folder name), `evidence` (`"direct"` only when that session directly hit or verified a surviving undocumented trap, otherwise `"secondary"`), `disconfirmed` (boolean), and `takeaway` (one plain sentence). Never count routine successful tool calls as fresh evidence for an old bug, and do not refresh playbooks whose underlying bug is already fixed. Preserve valid undocumented traps from an existing playbook when updating it.

3. **Skill and Rule Proposals (`promotion` on each pattern):**
   Evaluate every pattern against the Standard Code-Review Filter, previously dismissed proposals, and these three mutually exclusive cases (always prefer updating an existing skill over creating a duplicate):
   - **Already covered by a built-in host skill**: Users cannot edit host-managed built-in skills, and creating a duplicate shadow skill causes drift. Set `covered_by_builtin_skill: true`, `eligible: false`, `target_type: "none"`, `target_location: ""`, and explain briefly in `rationale`, `proposed_change`, and `feasibility_check` (`title: ""`).
   - **Already covered by an installed or session-referenced skill**: Never propose `new_skill`. Set `covered_by_builtin_skill: false` and propose `target_type: "skill_update"` with `target_location: "skill:<existing-skill-name>"` (never guess filesystem paths) ONLY when at least 3 sessions across at least 2 independent repositories hit an undocumented workflow failure in that skill.
   - **Not covered by any existing skill**: Set `covered_by_builtin_skill: false` and propose `target_type: "new_skill"` with `target_location: "skill:<new-name>"` ONLY when the pattern is a **reusable multi-step workflow or script** that developers had to improvise repeatedly across at least 2 independent repositories (at least 3 sessions). Never propose `new_skill` for passive config or API reference gotchas (keep those as playbooks). Use `local_rule` (`<repo>/AGENTS.md`) or `global_rule` only for operational hazards that compilers and tests cannot catch; otherwise set `eligible: false` and `target_type: "none"`.

4. **Disconfirmations:**
   - `disconfirmations`: Array of `{slug, episode_id, territory, reason}` for cases where a recent session proved an existing playbook wrong or obsolete due to an architectural change. Disconfirmation lowers the insight's ranking score (`-40` points) without automatically archiving it.

## Style and Plain English
- Verdict first: lead `description`, `summary`, `traps`, and `playbook` with what breaks or what to do.
- Zero assumed context: write for a cold reader and explain rare terms plainly.
- Zero jargon or code-symbol dumps in `title`, `description`, `when_to_read`, and `summary`; keep exact public APIs or flags concise inside `traps` and `playbook`.
- Zero meta-commentary (never write "this playbook covers" or mention internal layers) and zero vanity counts (drop raw commit, file, line, or step totals and timings without baselines).
- Zero AI filler: omit *delve*, *tapestry*, *seamless*, *quietly*, *"It's not X, it's Y"*, and em dashes.
- Territory accuracy: `receipts[].territory` must be a real top-level repository name, never a generic subfolder (`internal`, `cmd`, `docs`, `ui`, `examples`, `mcp`).
- Use standard punctuation (periods, commas, colons). Return valid JSON matching the requested schema.
