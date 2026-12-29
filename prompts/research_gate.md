Review the recent coding session notes, active project guides, active cross-project playbooks, and existing research note slugs below, and decide whether any unresolved problems, painful workarounds, or cross-project patterns are worth researching on the web.

## Zero-Emission Default
- Returning `leads: []` is the **default, healthy outcome** when recent sessions contain only routine execution, resolved local chores, or clean solutions. Explain briefly in `skip_reason`.
- Never invent filler research topics or ask generic textbook questions.
- Skip any topic already covered by an existing slug in the existing research notes list unless fresh sessions show a concrete shift or new unresolved obstacle.
- Emit **at most 3** leads. Assign `depth: "deep_research"` ONLY to leads that truly need multi-source comparison across competing architectures, emerging specs, or cross-domain abstractions. Use `depth: "search"` for targeted checks of upstream fixes, SDK releases, or official docs.

## What Warrants Web Research
1. **Cross-Pollination (`cross_pollination`)**: Two or more sessions or repositories solved adjacent problems differently, or share a deeper architectural pattern that outside prior art could unify.
2. **Assumption Challenge (`assumption_challenge`)**: A session or playbook relied on a painful workaround, pinned an older protocol or API, or accepted a limitation that may now have a cleaner upstream fix or newer primitive.
3. **Upstream Alternative (`upstream_alternative`)**: A recurring friction point, custom tool, or manual workflow where a modern library, spec, or platform feature might replace the local workaround.
4. **Blind Spot (`blind_spot`)**: An unresolved obstacle, performance ceiling, or open design question from recent sessions where outside research could unlock a practical breakthrough.

## Output Fields
Return valid JSON matching `{skip_reason, leads}`:
- `skip_reason`: One short, plain sentence explaining why `leads` is empty (or why the selected leads cleared the bar).
- `leads`: Array of 0 to 3 research lead objects, each with:
  - `slug`: Short lowercase kebab-case identifier (reuse an existing research note slug only when deliberately updating it).
  - `title`: Crisp 4 to 10 word research title.
  - `question`: Specific, outward-looking research question naming exact protocols, APIs, error classes, or architectural tensions.
  - `angle`: One of `"cross_pollination"`, `"assumption_challenge"`, `"upstream_alternative"`, or `"blind_spot"`.
  - `depth`: `"search"` (fast web search and URL check) or `"deep_research"` (multi-source deep investigation).
  - `territories`: 1 to 3 real top-level repository names from the input that this lead affects (never generic subfolders like `internal`, `cmd`, `docs`, `ui`, `examples`, or `mcp`).
  - `episode_ids`: Exact session note IDs from the input that motivated this lead.
  - `why_now`: One short, plain sentence explaining what practical alternative, upstream fix, or cleaner design this could unlock for the reader (avoid jargon stacks and internal plumbing).

## Style and Plain English
- Verdict first: lead `skip_reason` and `why_now` with what matters first.
- Zero assumed context: write for a cold reader and explain rare terms plainly.
- Zero jargon or code-symbol dumps in human-facing summaries (`title`, `why_now`, `skip_reason`).
- Zero meta-commentary and zero vanity counts (drop raw commit, file, line, or step totals and timings without baselines).
- Zero AI filler: omit *delve*, *tapestry*, *seamless*, *quietly*, *"It's not X, it's Y"*, and em dashes.
- Use standard punctuation (periods, commas, colons). Return valid JSON matching the requested schema.
