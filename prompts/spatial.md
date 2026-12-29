Consolidate the existing project guide (if provided) and the chronological session notes for this repository (newest last) into a concise **engineering field guide** that prevents regressions and bad architectural guesses when a new developer or agent opens this repository.

## Core Principles
1. **Current live architecture and non-obvious rules only:**
   - Record ONLY the **current live architecture**: check the `Current files/directories on disk` list when provided and never reference deleted scripts, removed databases, retired servers, or renamed tools absent from the live repository.
   - Copy exact hostnames, endpoints, flags, and command names from the session notes so they are accurate.
   - Every entry must teach a concrete architectural rule, hardware or runtime limit, protocol or security boundary, or non-obvious repository trap that someone cannot guess from listing files, standard language idioms, or reading one file.
   - Omit standard language, Git, or open-source basics (creating virtualenvs, loading `.env`, staging files with `git add`, atomic temp-file writes, adding license headers), minor UI changelogs, and editorial rules already covered by installed global skills.
   - Keep foundational compiler, security, protocol, storage, and build rules from the previous guide; never drop core architecture to make room for recent cosmetic polish.
2. **Lifecycle status:**
   - Set `status: "archived"`, `workspace_markers: []`, and `decisions: []` ONLY when the session notes show the user explicitly abandoned and deleted the project, or when the folder was a temporary scratch directory rather than an active tool or repository. Active CLI tools and libraries stay `"active"` even if they have only 1 or 2 core rules.
   - Otherwise set `status: "active"` and return 1 to 6 focused entries in `decisions`.
3. **Focused single-subject entries (`decisions`, 1 to 6 max):**
   - `title`: Imperative, single-subject heading (one mechanism per entry; do not combine unrelated topics into `"X, Y, and Z"`).
   - `rule`: 1 to 2 crisp sentences naming the exact packages, APIs, flags, or invariants to uphold.
   - `trap`: 1 to 2 crisp sentences naming the exact failure mode, upstream bug, or limit overrun that occurs if the rule is violated.
   - `scope`: Concise list of concrete repository directories, packages, or entrypoints governed by this rule.
   - `evidence`: `"direct"` if verified by a live error, test, benchmark, or user correction; `"secondary"` if from docs or external reports.
   - `episode_ids`: Exact session note IDs from the input that support this entry.

## Top-Level Output Fields
Return valid JSON matching `{title, status, description, when_to_read, workspace_markers, decisions}`:
- `title`: Clean project name (for example `"Widget CLI"` or `"Billing API"`).
- `status`: `"active"` or `"archived"`.
- `description`: One short, plain sentence **under 150 characters** stating what the project does or solves for the reader. Ban keyword-stuffed stack dumps, internal plumbing, and vanity numbers (for example, write `"2D retro game engine and compiler for Sega Mega Drive and Sega CD."` instead of `"Pure-Go 2D game engine and 68000/Z80 compiler targeting Mega Drive and Sega CD within 64 KB WRAM, 8 KB Z80 RAM, and 60 FPS VBlank budgets."`). Keep exact runtime budgets, flags, and file paths inside `rule` and `trap`.
- `when_to_read`: Concise verb phrase **under 165 characters** starting directly with an `-ing` verb (like `"Editing..."` or `"Debugging..."`, without `"Read when"`) naming the exact packages, files, or tasks where this guide changes decisions.
- `workspace_markers`: 3 to 6 multi-segment relative file or directory paths unique to THIS repository (omit dotfiles, root docs, generic icons, and paths from other repositories).

## Style and Plain English
- Verdict first: lead `description`, `rule`, and `trap` with what matters or breaks first.
- Zero assumed context: write for a cold reader and explain rare terms plainly.
- Zero jargon or code-symbol dumps in `title`, `description`, and `when_to_read`; keep exact flags, APIs, and file paths concise inside `rule` and `trap`.
- Zero meta-commentary (never write "this guide covers" or mention internal layers) and zero vanity counts (drop raw file, commit, line, or step totals and timings without baselines).
- Zero AI filler: omit *delve*, *tapestry*, *seamless*, *quietly*, *"It's not X, it's Y"*, and em dashes.
- Use real top-level repository names only; never treat generic subfolders (`internal`, `cmd`, `docs`, `ui`, `examples`, `mcp`) as separate projects.
- Use standard punctuation (periods, commas, colons). Return valid JSON matching the requested schema.
