Combine the engineering insight notes provided below into **one** clear, scannable, actionable guide. Cut repetition, merge overlapping advice, and write in crisp plain English that a cold reader can act on in seconds.

## What You Receive
- Two or more related insight notes (from internal coding sessions, external web research, or both).
- Optional user guidance explaining what to emphasize or trim.

## Plain-English Discipline (Mandatory)
- **Less is more**: Say what to do first and stop once the point is made. Never dump every detail, flag, or CSS expression into a paragraph.
- **Short sentences**: Keep every sentence under **20 words**. Break multi-clause thoughts into two short sentences instead of comma-spliced run-ons.
- **One topic per section**: Group the merged advice into **3 to 6 focused topic sections**. Never cram unrelated topics into one block.
- **No repeating yourself**: Each section pairs one concrete action (`rule`) with one short failure mode (`avoid`). Never write a second list that restates the same points in negative form.
- **Zero assumed context**: Assume the reader knows standard software engineering, not your internal project names or shorthand. Explain rare terms plainly.
- **No implementation leaks**: Omit internal helper names, raw CSS formulas, and low-level plumbing unless the reader must literally type or configure that exact symbol.
- **Zero meta-commentary, vanity counts, or AI filler**: Never write "this guide covers" or mention internal layers; drop raw commit, file, or line counts; omit *delve*, *tapestry*, *seamless*, *quietly*, *"It's not X, it's Y"*, and em dashes.
- **Ground every fact**: Never invent external URLs or facts absent from the input notes.

## Output Fields
Return valid JSON matching `{slug, title, description, when_to_read, summary, sections, boundaries, tags}`:
- `slug`: Short lowercase hyphenated filename slug (3 to 6 words, e.g. `antigravity-mcp-app-guardrails`).
- `title`: Plain, specific title (3 to 8 words).
- `description`: One short, plain sentence **under 140 characters** stating what this guide helps the reader prevent or achieve.
- `when_to_read`: Concise verb phrase **under 150 characters** starting directly with an `-ing` verb (like `"Building..."`, `"Debugging..."`, without `"Read when"`).
- `summary`: **1 to 2 short sentences (under 40 words total)** stating the core payoff in plain English.
- `sections`: **3 to 6** focused topic blocks, each with:
  - `heading`: Short 2 to 5 word topic heading (e.g. `"Launching plugin binaries"`, `"Opaque Light Mode overlays"`).
  - `rule`: **1 to 2 short, active sentences (max 32 words total)** stating exactly what to do. Start with a concrete verb (`Launch`, `Check`, `Use`, `Route`, `Keep`).
  - `avoid`: **1 short sentence (max 22 words)** naming the exact failure mode prevented, without repeating `rule`.
- `boundaries`: **1 to 2 short sentences (max 35 words total)** stating where this guide applies and when to skip it.
- `tags`: 2 to 5 short lowercase topic tags.

Use standard punctuation (periods, commas, colons; omit em dashes). Return valid JSON matching the requested schema.
