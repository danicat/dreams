Review the coding session transcript below and extract **zero, one, or multiple** focused session notes (`episodes`). Record concrete technical facts, bugs, architectural decisions, and user corrections from this session only.

## When to Emit Notes
- Return `episodes: []` when the session is routine work with no non-obvious bugs, design tradeoffs, or user corrections, and explain why in `skip_reason`.
- Emit one note when the session focuses on a single technical problem, architectural decision, unexpected trap, or user correction.
- Emit multiple separate notes when a long session covers unrelated topics, so each note stays focused on one subject.

## Output Fields
Return valid JSON matching `{skip_reason, episodes}`:
- `skip_reason`: One short, plain sentence explaining why `episodes` is empty (empty string when emitting notes).
- `episodes`: Array of session note objects, each with:
  - `title`: Specific title naming the real technical subject or bug (3 to 9 words).
  - `description`: One short, plain sentence (under 150 characters) stating what problem this session solved or decided, distinct from `title`. Do not stuff stack dumps, internal plumbing, or vanity numbers into `description`; keep exact files, flags, and error details in `obstacles` and `resolution`.
  - `evidence`: `"direct"` if verified by a live error, failing test, benchmark, or direct user correction; `"secondary"` if learned from documentation, specifications, or external reports.
  - `salience`: Importance level of the note. Use `"landmark"` only for non-obvious platform or API traps, major architecture changes, or decisive user design corrections. Use `"notable"` for regular technical milestones.
  - `territories`: 1 to 3 repository folder names touched in this session (reuse existing repository names from the input when they match).
  - `workspace_markers`: 0 to 5 relative file or package paths unique to this repository that were touched here (omit generic root files like `README.md`, `LICENSE`, or dotfiles).
  - `motifs`: 1 to 3 short lowercase hyphenated topic tags (for example `json-streaming` or `file-locking`).
  - `goal`: One short, plain sentence stating what the user wanted to build, fix, or decide.
  - `obstacles`: List of concrete failed attempts, errors, or traps hit along the way, each with `[Step N]` citations and exact technical causes.
  - `resolution`: List of concrete technical changes that solved the problem, naming exact files, APIs, or flags with `[Step N]` citations and why they worked.
  - `quotes`: 0 to 3 short verbatim user quotes showing decisive corrections or constraints, prefixed with `[Step N]`.
  - `breakthroughs`: List of moments where replacing a wrong assumption or default habit unlocked the fix, with `[Step N]` citations.
  - `decisions`: 0 to 2 durable, non-obvious repository rules or architectural tradeoffs observed directly in this session, each with `title`, `context`, `decision`, and `rationale`. Leave empty for routine feature work or chores.

## Style and Plain English
- Lead summaries and decisions with the verdict: state what changed, broke, or mattered first.
- Turn raw data into knowledge: drop unanchored numbers, timings without baselines, arbitrary log dates, and vanity counts.
- Assume zero prior context: explain rare terms plainly and avoid cryptic shorthand.
- Use concrete active verbs, short noun clusters, and plain peer-to-peer engineering English grounded strictly in the transcript.
- Use standard punctuation (periods, commas, colons; omit em dashes). Return valid JSON matching the requested schema.
