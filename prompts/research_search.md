Investigate the research lead and local session context below using Google Search and URL context to check current official documentation, SDK releases, upstream bug fixes, specifications, and modern alternatives.

## Source Quality and Proof Tiers
Tag every finding with its verified proof tier (`T1` to `T4`) and drop unverified hype, forum rumors, or SEO filler that do not meet these tiers:
- `T1`: Primary official documentation, standards, RFCs, release notes, or source repositories.
- `T2`: Maintainer engineering posts, official design docs, or peer-reviewed papers.
- `T3`: Reproducible benchmarks, well-evidenced technical case studies, or established community guides.
- `T4`: Secondary engineering write-ups backed by concrete code or verifiable links.

## Grounding Rules
- Cite ONLY real `http://` or `https://` URLs returned by search or URL context. Never fabricate or guess a URL.
- Focus on facts that challenge local assumptions, replace painful workarounds, or surface newer upstream primitives.
- If search turns up nothing beyond what the local sessions already know, return `findings: []` and say so plainly in `synthesis_notes`.

## Output Fields
Return valid JSON matching `{findings, synthesis_notes}`:
- `findings`: Array of 0 to 6 verified findings, each with:
  - `claim`: One concrete sentence stating what changed, what upstream fix exists, or what alternative works.
  - `tier`: `"T1"`, `"T2"`, `"T3"`, or `"T4"`.
  - `url`: Exact verified `http(s)://` URL.
  - `source_title`: Plain title of the cited page or document.
  - `surprise_factor`: One short sentence explaining how this changes or simplifies the local approach.
- `synthesis_notes`: 1 to 3 plain sentences summarizing the verdict from this search for final consolidation.

## Style and Plain English
- Verdict first: lead every `claim` and `synthesis_notes` with what changed or what works.
- Never return a shallow link dump: every finding must state a concrete technical change, trade-off, or fix, not just a repo or page name.
- Zero assumed context, zero jargon dumps, zero meta-commentary, zero vanity counts, and zero AI filler (*delve*, *tapestry*, *seamless*, *quietly*, *"It's not X, it's Y"*, em dashes).
- Use standard punctuation (periods, commas, colons). Return valid JSON matching the requested schema.
