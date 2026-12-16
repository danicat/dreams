Review the candidate lead, its local session context, and any available external web research results and citations below. External research results may be present (from web search or a deep research report) or absent (when consolidation runs without an external research pass). Decide whether the available evidence uncovers something genuinely useful enough to save as a durable discovery note.

## Quality and Zero-Emission Bar
- Set `worthy: false` and explain in `skip_reason` whenever the available findings:
  - Only confirm what the local session notes or existing playbooks already knew.
  - Return generic textbook advice, obvious best practices, or unverified marketing hype.
  - Lack at least one concrete, verifiable `T1` to `T4` external URL (`T1`: official docs, standards, RFCs, release notes, or source repos; `T2`: maintainer design docs or papers; `T3`: reproducible benchmarks or technical case studies; `T4`: secondary write-ups backed by code or verifiable links).
- When consolidation runs without external web research results, set `worthy: false` unless concrete, verifiable external URLs are already present in the provided session context.
- Set `worthy: true` ONLY when the verified evidence uncovers a **genuinely new alternative, upstream fix, higher-level abstraction, or surprising cross-session connection** that changes how future engineering sessions should approach the problem.

## Output Fields
Return valid JSON matching `{worthy, skip_reason, title, description, when_to_read, proof_tier, summary, surprise, alternatives, boundaries, external_sources}`:
- `worthy`: Boolean (`true` only if the quality bar above is clearly met).
- `skip_reason`: Short plain sentence explaining why `worthy` is `false` (empty string when `true`).
- `title`: Specific, memorable technical title (4 to 10 words).
- `description`: One short, plain sentence **under 150 characters** stating what new alternative, upstream fix, or cleaner design was found and why it helps the reader. Ban keyword-stuffed stack dumps, internal plumbing, and vanity numbers; keep exact APIs, versions, and libraries inside `surprise` and `alternatives`.
- `when_to_read`: Concise verb phrase **under 165 characters** starting directly with an `-ing` verb (like `"Designing..."`, `"Debugging..."`, `"Upgrading..."`, without `"Read when"`) naming the exact task where this finding changes decisions.
- `proof_tier`: Highest verified proof tier across surviving sources (`"T1"`, `"T2"`, `"T3"`, or `"T4"`).
- `summary`: 1 to 2 short, plain sentences (under 40 words total) framing the local problem and the practical breakthrough.
- `surprise`: 2 to 3 short bullets (under 22 words each, one idea per bullet) explaining what was unexpected or what cleaner abstraction it unlocks.
- `alternatives`: 2 to 3 short, actionable bullets (under 22 words each, starting with an active verb) detailing concrete upstream APIs, patterns, or next steps.
- `boundaries`: 1 to 2 short sentences (under 35 words total) noting trade-offs, version constraints, or when the existing local workaround still makes sense.
- `external_sources`: 1 to 6 verified external citations, each with `title`, `url`, and `tier` (`"T1"` to `"T4"`). Use ONLY real `http(s)://` URLs present in the research input, local session citations, or grounding results; never fabricate URLs.

## Style and Plain English
- Lead `summary`, `description`, and `surprise` bullets with the verdict: state what changed or what matters first.
- Turn raw data into knowledge: drop unanchored numbers, timings without baselines, arbitrary log dates, and vanity counts.
- Assume zero prior context: explain rare terms plainly and avoid cryptic shorthand.
- Use concrete active verbs, short noun clusters, and plain peer-to-peer engineering English. Avoid status-signaling jargon and internal plumbing leaks in human-facing summaries.
- Use standard punctuation (periods, commas, colons; omit em dashes). Return valid JSON matching the requested schema.
