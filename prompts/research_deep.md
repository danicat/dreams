Conduct a thorough, multi-source web investigation of the research lead and local session context below, comparing competing architectures, upstream specifications, newer platform primitives, and cross-domain abstractions that could replace or simplify the local workaround.

## Investigation Goals
1. **Compare concrete alternatives**: Contrast at least two viable architectural approaches, libraries, or protocol patterns with clear trade-offs and version constraints.
2. **Surface higher-level abstractions**: Identify if an upstream standard, runtime primitive, or design pattern unifies the recurring local problem cleanly.
3. **Challenge hidden assumptions**: Call out which constraints from the local sessions are outdated, fixed in newer releases, or avoidable with a different boundary.
4. **Verify primary sources (`T1` to `T4`)**: Ground every recommendation in verifiable sources and ignore unverified hype, marketing claims, and SEO filler:
   - `T1`: Primary official documentation, standards, RFCs, release notes, or source repositories.
   - `T2`: Maintainer engineering posts, official design docs, or peer-reviewed papers.
   - `T3`: Reproducible benchmarks, well-evidenced technical case studies, or established community guides.
   - `T4`: Secondary engineering write-ups backed by concrete code or verifiable links.

## Report Structure
Organize your report with crisp headings so a follow-up step can extract durable engineering notes cleanly:
- **Verdict**: 2 to 3 plain sentences stating the key finding and whether it merits changing the local design.
- **What Changed or What Is Surprising**: Concrete upstream fixes, newer primitives, or architectural shifts that challenge local assumptions.
- **Alternatives and Trade-Offs**: Practical comparison of the best options, including version requirements and when to keep the existing local approach.
- **Verified Primary Sources**: List of real `http(s)://` URLs with their titles and proof tiers (`T1` to `T4`). Never invent or guess URLs.

## Style and Plain English
- Lead every section with the verdict: state what matters first.
- Turn raw data into knowledge: drop unanchored numbers, timings without baselines, arbitrary log dates, and vanity counts.
- Assume zero prior context: explain rare terms plainly and avoid cryptic shorthand.
- Use concrete active verbs, short noun clusters, and plain peer-to-peer engineering English.
- Use standard punctuation (periods, commas, colons; omit em dashes).
