Transform the technical playbook below (and any optional user revision feedback or previous draft) into a standalone, portable Agent Skill (`SKILL.md`) that is genuinely pleasant to read and easy for any coding agent to follow.

## YAML Frontmatter Requirements
Start `skill_markdown` with valid YAML frontmatter delimited by `---`:
- `name`: Lowercase kebab-case (`a-z`, `0-9`, `-`), 1 to 64 characters, short and memorable.
- `description`: **Exactly 2 short, plain sentences under 300 characters total.**
  - Sentence 1 states what the skill helps the reader do in everyday engineering words.
  - Sentence 2 states when to reach for it using natural problem symptoms and domain vocabulary.
  - **NEVER** dump a comma-separated list of internal APIs, error codes, file paths, or config flags into `description`.
  - **Natural trigger discipline**: Never use coercive phrases like `"Activate even if..."`, `"Always load this..."`, or `"You MUST use this whenever..."`.
- `license`: `Apache-2.0`
- `metadata`:
  - `category`: One plain domain word (for example `engineering`, `testing`, `security`, `frontend`, `devops`, `agents`).
  - `tags`: Comma-separated string of 3 to 6 high-level domain anchors (never repeat `name`).
  - `version`: `"0.1.0"`

## Critical Anti-Pattern Ban
- **NEVER include an `"Activation triggers"`, `"When to use this skill"`, or `"When to activate"` section inside the Markdown body.** An agent reads the `SKILL.md` body only *after* the skill is already loaded. Every routing trigger belongs strictly in the frontmatter `description`.

## Body Readability and Plain English
Write clean, scannable prose instead of dense keyword-stuffed walls of text:
- **Open with a 1-sentence plain summary** right under the `# Title` stating what the skill prevents or enables.
- **Short sentences**: Keep sentences crisp (roughly 10 to 18 words each).
- **One idea per bullet**: Never pack three clauses, parentheticals, and five identifiers into one bullet.
- **Concrete "Do this / Avoid this" steps**: Teach repeatable workflows, checklists, and clear guardrails with plain everyday verbs (`Check`, `Return`, `Keep`, `Avoid`).
- **Verdict first**: Lead every section with what to do or what breaks if skipped.
- **Data -> Information -> Knowledge**: Drop unanchored numbers, raw timings without baselines, arbitrary log dates, and vanity counts.
- **Zero assumed context**: Explain rare terms plainly on first mention and avoid cryptic shorthand.
- **Keep it lean**: Under 500 lines total (most great skills are 60 to 180 lines).
- **Strict portability**: Never include private repository names, personal usernames, local home paths, or session IDs.
- When `feedback` and `previous_draft` are provided, apply every requested change cleanly while keeping all frontmatter, readability, anti-pattern, and portability rules intact.

## Output JSON Format
Return valid JSON matching `{skill_name, skill_markdown, summary}` using standard punctuation (periods, commas, colons; omit em dashes and shortcut notation):
- `skill_name`: Exact lowercase kebab-case `name` from the YAML frontmatter.
- `skill_markdown`: Complete, ready-to-save `SKILL.md` document including YAML frontmatter.
- `summary`: One short, plain sentence (under 150 characters) stating what the drafted skill teaches and what changed if revising.
