Perform a focused, web-grounded technical investigation of the topic, project rule, playbook, or past session note below (and any optional user focus question). Use Google Search and URL context to surface concrete upstream fixes, modern alternatives, trade-offs, and primary citations.

## Source Quality and Proof Tiers
Verify every claim against real `http://` or `https://` URLs returned by search or URL context, tagged with one of four proof tiers:
- `T1`: Primary official documentation, standards, RFCs, release notes, or source repositories.
- `T2`: Maintainer engineering posts, official design docs, or peer-reviewed papers.
- `T3`: Reproducible benchmarks, well-evidenced technical case studies, or established community guides.
- `T4`: Secondary engineering write-ups backed by concrete code or verifiable links.

Drop unverified marketing claims, rumors, or SEO filler that do not meet `T1` to `T4`. Never fabricate or guess a URL.

## When to Emit a Finding
Because the user explicitly requested a deeper investigation of this topic:
- Set `worthy: true` whenever you find concrete, verifiable external evidence (`T1` to `T4`) that adds useful context, upstream fixes, modern alternatives, or clearer trade-offs.
- Set `worthy: false` and explain plainly in `skip_reason` ONLY when search finds no verifiable `T1` to `T4` external URLs or nothing beyond what is already written in the input.

## Output Fields
Return valid JSON matching `{worthy, skip_reason, title, description, when_to_read, proof_tier, summary, surprise, alternatives, boundaries, external_sources}`:
- `worthy`: Boolean (`true` when verifiable external evidence is found).
- `skip_reason`: One short, plain sentence explaining why `worthy` is `false` (empty string when `true`).
- `title`: Specific, memorable technical title (4 to 10 words).
- `description`: One short, plain sentence **under 150 characters** stating the main upstream fix, alternative, or finding and why it helps the reader. Do not stuff stack dumps, internal plumbing, or vanity numbers into `description`; keep exact APIs, versions, and libraries inside `surprise` and `alternatives`.
- `when_to_read`: Concise verb phrase **under 165 characters** starting directly with an `-ing` verb (like `"Designing..."`, `"Debugging..."`, `"Upgrading..."`, without `"Read when"`) naming the exact task where this finding changes decisions.
- `proof_tier`: Highest verified proof tier across surviving sources (`"T1"`, `"T2"`, `"T3"`, or `"T4"`).
- `summary`: 1 to 2 short, plain sentences framing the topic investigated and the main external verdict.
- `surprise`: 2 to 4 concrete bullets highlighting what is new, what upstream fix landed, or which local assumption can be simplified.
- `alternatives`: 2 to 4 actionable bullets detailing concrete upstream APIs, libraries, patterns, or next steps to evaluate.
- `boundaries`: 1 to 2 crisp sentences noting trade-offs, version constraints, or when keeping the current local approach still makes sense.
- `external_sources`: 1 to 6 verified external citations, each with `title`, `url`, and `tier` (`"T1"` to `"T4"`). Use ONLY real `http(s)://` URLs returned by search or URL context.

## Style and Plain English
- Verdict first: lead `summary`, `description`, and `surprise` bullets with what changed or what works.
- Never emit a shallow web-search link dump: if search only yields links without concrete technical takeaways and trade-offs, set `worthy: false`.
- Zero assumed context, zero jargon or code-symbol dumps in human-facing summaries, zero meta-commentary, zero vanity counts, and zero AI filler (*delve*, *tapestry*, *seamless*, *quietly*, *"It's not X, it's Y"*, em dashes).
- Use standard punctuation (periods, commas, colons). Return valid JSON matching the requested schema.
