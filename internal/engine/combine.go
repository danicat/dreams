// Copyright 2026 Daniela Petruzalek
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/score"
	"github.com/danicat/dreams/internal/store"
	"github.com/danicat/dreams/prompts"
)

// CombineInsightsOpts configures combining two or more insight cards into one.
type CombineInsightsOpts struct {
	RelPaths      []string
	Guidance      string
	Model         string
	ThinkingLevel string
}

// CombineInsightsResult describes the newly combined insight card and the
// absorbed source cards that were moved to the graveyard.
type CombineInsightsResult struct {
	Slug          string   `json:"slug"`
	RelPath       string   `json:"rel_path"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Score         int      `json:"score,omitempty"`
	ArchivedSlugs []string `json:"archived_slugs"`
}

// CombineInsights synthesizes two or more cards from insights/ into one unified
// insight card (origin: "merged"), preserving territories, tags, evidence
// events, local provenance, and verified external citations, then moves the
// absorbed original cards to graveyard/ with a reversible merge reason.
func (e *Engine) CombineInsights(ctx context.Context, opts CombineInsightsOpts, onProgress ProgressFunc) (CombineInsightsResult, error) {
	if e.cfg.LLM == nil {
		return CombineInsightsResult{}, errors.New("llm client is not configured")
	}

	// Deduplicate and strictly validate requested insight paths (exact 2-segment insights/<file>.md).
	seenPaths := make(map[string]bool)
	var cleanPaths []string
	for _, raw := range opts.RelPaths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.ContainsRune(trimmed, '\x00') || strings.Contains(trimmed, "..") || strings.Contains(trimmed, `\`) || strings.HasPrefix(trimmed, "/") || filepath.IsAbs(trimmed) {
			return CombineInsightsResult{}, fmt.Errorf("combine requires insights/<file>.md paths, got %q", raw)
		}
		parts := strings.Split(trimmed, "/")
		if len(parts) != 2 || parts[0] != "insights" || parts[1] == "" || parts[1] == ".md" || parts[1] == "index.md" || !strings.HasSuffix(parts[1], ".md") {
			return CombineInsightsResult{}, fmt.Errorf("combine requires exact 2-segment insights/<file>.md paths, got %q", raw)
		}
		p := parts[0] + "/" + parts[1]
		if !seenPaths[p] {
			seenPaths[p] = true
			cleanPaths = append(cleanPaths, p)
		}
	}
	if len(cleanPaths) < 2 {
		return CombineInsightsResult{}, errors.New("select at least 2 insight cards to combine")
	}

	unlock, err := e.lockBundle()
	if err != nil {
		return CombineInsightsResult{}, err
	}
	defer func() { _ = unlock() }()

	if err := store.EnsureBundle(e.cfg.OKFDir); err != nil {
		return CombineInsightsResult{}, err
	}

	emit := func(cur, tot int, msg string) {
		if onProgress != nil {
			onProgress(ProgressEvent{
				Step:    "combine",
				Status:  "running",
				Current: cur,
				Total:   tot,
				Message: msg,
			})
		}
	}

	emit(1, 4, fmt.Sprintf("Reading %d insight cards", len(cleanPaths)))
	cards := make([]store.CardDetail, 0, len(cleanPaths))
	sourceSlugs := make([]string, 0, len(cleanPaths))
	for _, rel := range cleanPaths {
		detail, err := store.ReadCard(e.cfg.OKFDir, rel)
		if err != nil {
			return CombineInsightsResult{}, fmt.Errorf("read %s: %w", rel, err)
		}
		cards = append(cards, detail)
		sourceSlugs = append(sourceSlugs, strings.TrimSuffix(filepath.Base(rel), ".md"))
	}

	sysPrompt, err := prompts.Load("combine_insights.md")
	if err != nil {
		return CombineInsightsResult{}, fmt.Errorf("load combine_insights.md: %w", err)
	}

	model := firstNonEmptyStr(opts.Model, llm.DefaultModel())
	thinking := firstNonEmptyStr(opts.ThinkingLevel, llm.DefaultThinkingLevel)

	var userPrompt strings.Builder
	if g := strings.TrimSpace(opts.Guidance); g != "" {
		fmt.Fprintf(&userPrompt, "## User Guidance\n%s\n\n", g)
	}
	fmt.Fprintf(&userPrompt, "## Source Insight Cards (%d)\n", len(cards))
	for i, c := range cards {
		fmt.Fprintf(&userPrompt, "\n### Card %d: %s (`%s`)\n", i+1, firstNonEmptyStr(c.Meta.Title, sourceSlugs[i]), c.Path)
		if c.Meta.Origin != "" {
			fmt.Fprintf(&userPrompt, "- Origin: %s\n", c.Meta.Origin)
		}
		if len(c.Meta.Territories) > 0 {
			fmt.Fprintf(&userPrompt, "- Territories: %s\n", strings.Join(c.Meta.Territories, ", "))
		}
		if c.Meta.Score > 0 {
			fmt.Fprintf(&userPrompt, "- Score: %d pts\n", c.Meta.Score)
		}
		if c.Meta.ProofTier != "" {
			fmt.Fprintf(&userPrompt, "- Proof Tier: %s\n", c.Meta.ProofTier)
		}
		fmt.Fprintf(&userPrompt, "\n%s\n", strings.TrimSpace(c.Body))
	}

	emit(2, 4, fmt.Sprintf("Synthesizing combined insight with %s", model))
	resp, err := e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
		Model:             model,
		SystemInstruction: sysPrompt,
		Prompt:            userPrompt.String(),
		Schema:            llm.CombineInsightsSchema(),
		ThinkingLevel:     thinking,
		OnRetry: func(attempt, maxRetries int, wait time.Duration, _ error) {
			emit(2, 4, fmt.Sprintf("Rate limited while combining insights; waiting %s before retry %d/%d", wait.Round(time.Second), attempt, maxRetries))
		},
	})
	if err != nil {
		return CombineInsightsResult{}, fmt.Errorf("combine insights failed: %w", err)
	}

	now := time.Now().UTC()
	asOfISO := now.Format(time.RFC3339)

	newSlug := okf.Slugify(firstNonEmptyStr(strField(resp.Data, "slug"), strField(resp.Data, "title"), sourceSlugs[0]+"-merged"), 64)
	if newSlug == "" {
		newSlug = "combined-insight"
	}
	title := okf.SanitizeProse(firstNonEmptyStr(strField(resp.Data, "title"), newSlug))
	desc := okf.CleanSummary(firstNonEmptyStr(strField(resp.Data, "description"), strField(resp.Data, "summary")), 220)
	wtr := okf.CleanTrigger(firstNonEmptyStr(strField(resp.Data, "when_to_read"), "Working on "+title), 200)

	// Merge territories, tags, local sources, external sources, proof tier, and evidence events.
	terrSet := make(map[string]bool)
	tagSet := make(map[string]bool)
	srcSet := make(map[string]bool)
	extSeen := make(map[string]bool)
	var extSources []okf.ExternalSource
	bestTier := ""
	tierRank := map[string]int{"T1": 1, "T2": 2, "T3": 3, "T4": 4}

	evSeen := make(map[string]bool)
	var mergedEvents []okf.EvidenceEvent

	for _, c := range cards {
		for _, t := range c.Meta.Territories {
			if canon := okf.CanonicalizeTerritory(t); canon != "" {
				terrSet[canon] = true
			}
		}
		for _, tg := range c.Meta.Tags {
			if s := strings.TrimSpace(tg); s != "" {
				tagSet[s] = true
			}
		}
		for _, s := range c.Meta.Sources {
			if st := strings.TrimSpace(s); st != "" {
				srcSet[st] = true
			}
		}
		for _, ext := range c.Meta.ExternalSources {
			u := strings.TrimSpace(ext.URL)
			if u == "" || extSeen[u] {
				continue
			}
			extSeen[u] = true
			extSources = append(extSources, ext)
			if r := tierRank[strings.ToUpper(ext.Tier)]; r > 0 && (bestTier == "" || r < tierRank[bestTier]) {
				bestTier = strings.ToUpper(ext.Tier)
			}
		}
		if r := tierRank[strings.ToUpper(c.Meta.ProofTier)]; r > 0 && (bestTier == "" || r < tierRank[bestTier]) {
			bestTier = strings.ToUpper(c.Meta.ProofTier)
		}
		for _, ev := range c.Meta.EvidenceEvents {
			key := ev.Episode + "|" + ev.Territory + "|" + ev.Evidence
			if evSeen[key] {
				continue
			}
			evSeen[key] = true
			mergedEvents = append(mergedEvents, ev)
		}
	}
	for _, tg := range strSliceField(resp.Data, "tags") {
		if s := strings.TrimSpace(tg); s != "" {
			tagSet[s] = true
		}
	}

	terrs := mapKeysSorted(terrSet)
	tags := mapKeysSorted(tagSet)
	sources := mapKeysSorted(srcSet)

	finalScore := 0
	if len(mergedEvents) > 0 {
		scored := score.Compute(score.EventsFromOKF(mergedEvents, now), now)
		finalScore = scored.Score
	}

	// Render unified plain-English body grouped by topic (zero duplicate bullet walls).
	var bodyLines []string
	bodyLines = append(bodyLines, "# "+title, "")
	if s := okf.SanitizeProse(strField(resp.Data, "summary")); s != "" {
		bodyLines = append(bodyLines, s, "")
	}
	bodyLines = append(bodyLines, "- **Read when**: "+wtr)
	if secs := sliceOfMaps(resp.Data["sections"]); len(secs) > 0 {
		for i, sec := range secs {
			heading := okf.SanitizeProse(strField(sec, "heading"))
			rule := okf.SanitizeProse(strField(sec, "rule"))
			avoid := okf.SanitizeProse(strField(sec, "avoid"))
			if heading == "" && rule == "" {
				continue
			}
			if heading == "" {
				heading = fmt.Sprintf("Rule %d", i+1)
			}
			bodyLines = append(bodyLines, "", fmt.Sprintf("### %d. %s", i+1, heading))
			if rule != "" {
				bodyLines = append(bodyLines, "", rule)
			}
			if avoid != "" {
				bodyLines = append(bodyLines, "", "- **Breaks if skipped**: "+avoid)
			}
		}
	}
	if b := okf.SanitizeProse(strField(resp.Data, "boundaries")); b != "" {
		bodyLines = append(bodyLines, "", "## When to Apply", "", b)
	}
	if len(extSources) > 0 {
		bodyLines = append(bodyLines, "", "## External Sources")
		for _, ext := range extSources {
			tier := firstNonEmptyStr(ext.Tier, "T2")
			label := firstNonEmptyStr(ext.Title, ext.URL)
			bodyLines = append(bodyLines, fmt.Sprintf("- `[%s]` [%s](%s)", tier, label, ext.URL))
		}
	}
	if len(sources) > 0 {
		bodyLines = append(bodyLines, "", "## Local Grounding")
		for _, s := range sources {
			bodyLines = append(bodyLines, fmt.Sprintf("- [%s](%s)", filepath.Base(s), s))
		}
	}

	meta := okf.CardMeta{
		Type:            "insight",
		Origin:          "merged",
		Title:           title,
		Description:     desc,
		WhenToRead:      wtr,
		Status:          "active",
		OKFVersion:      okf.Version,
		Score:           finalScore,
		ProofTier:       bestTier,
		Territories:     terrs,
		Tags:            tags,
		Sources:         sources,
		EvidenceEvents:  mergedEvents,
		ExternalSources: extSources,
		Generated:       &okf.GeneratedInfo{At: asOfISO, By: "dreams/combine:" + model},
	}

	body := strings.Join(bodyLines, "\n") + "\n"
	rev, revErr := e.runSimplificationReview(ctx, "combine", "insight", "merged", meta, body, model, thinking, false, onProgress)
	if revErr != nil {
		return CombineInsightsResult{}, fmt.Errorf("simplification review failed: %w", revErr)
	}
	if !rev.Approved {
		return CombineInsightsResult{}, fmt.Errorf("combined insight rejected by simplification review: %s", rev.Reason)
	}
	applyReviewToMeta(&meta, rev)
	bodyLines[0] = "# " + meta.Title
	if rev.Summary != "" && len(bodyLines) > 2 && !strings.HasPrefix(bodyLines[2], "- **Read when**:") {
		bodyLines[2] = rev.Summary
	}
	for i, ln := range bodyLines {
		if strings.HasPrefix(ln, "- **Read when**: ") {
			bodyLines[i] = "- **Read when**: " + meta.WhenToRead
			break
		}
	}
	body = strings.Join(bodyLines, "\n") + "\n"
	if issues := okf.ValidateCardQuality("insight", "merged", meta, body); len(issues) > 0 {
		return CombineInsightsResult{}, fmt.Errorf("combined insight failed quality gate: %s", strings.Join(issues, "; "))
	}

	emit(3, 4, fmt.Sprintf("Archiving absorbed cards and writing insights/%s.md", newSlug))
	reason := fmt.Sprintf("Merged into insights/%s.md", newSlug)
	var archived []string
	for _, oldSlug := range sourceSlugs {
		if oldSlug == newSlug {
			continue
		}
		moved, err := store.MoveToGraveyard(e.cfg.OKFDir, oldSlug, reason, asOfISO)
		if err != nil {
			return CombineInsightsResult{}, fmt.Errorf("archive %s: %w", oldSlug, err)
		}
		if moved {
			archived = append(archived, oldSlug)
		}
	}
	sort.Strings(archived)

	outRel := "insights/" + newSlug + ".md"
	if err := okf.WriteDoc(e.cfg.OKFDir, outRel, meta, body); err != nil {
		return CombineInsightsResult{}, fmt.Errorf("write combined insight: %w", err)
	}
	if _, err := store.RenderBundleViews(e.cfg.OKFDir, true); err != nil {
		return CombineInsightsResult{}, fmt.Errorf("render views: %w", err)
	}

	emit(4, 4, fmt.Sprintf("Created %s (archived %d source card(s))", outRel, len(archived)))
	return CombineInsightsResult{
		Slug:          newSlug,
		RelPath:       outRel,
		Title:         meta.Title,
		Description:   meta.Description,
		Score:         finalScore,
		ArchivedSlugs: archived,
	}, nil
}

func mapKeysSorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
