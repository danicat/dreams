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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/store"
)

const researchStageFile = ".research_stage.json"

// ResearchLead is a gated lead persisted between Research Gate and Diamond 2 sweep steps.
type ResearchLead struct {
	Slug         string   `json:"slug"`
	Title        string   `json:"title"`
	Angle        string   `json:"angle"`
	Depth        string   `json:"depth"` // "search" | "deep_research"
	WhyNow       string   `json:"why_now,omitempty"`
	Question     string   `json:"question"`
	Territories  []string `json:"territories,omitempty"`
	EpisodeIDs   []string `json:"episode_ids,omitempty"`
	LocalSources []string `json:"local_sources,omitempty"`
	ContextText  string   `json:"context_text,omitempty"`
}

// ResearchStageSweep stores the raw grounded search or Deep Research output for one lead.
type ResearchStageSweep struct {
	LeadSlug  string         `json:"lead_slug"`
	Depth     string         `json:"depth"` // "search" | "deep_research"
	Report    string         `json:"report"`
	Citations []llm.Citation `json:"citations,omitempty"`
}

// ResearchStageState persists intermediate Diamond 2 outputs at <okfDir>/.research_stage.json
// so each Diamond 2 step (research_gate, research_search, research_deep, consolidate) can
// run independently or sequentially.
type ResearchStageState struct {
	UpdatedAt     string               `json:"updated_at"`
	AsOf          string               `json:"as_of"`
	Leads         []ResearchLead       `json:"leads"`
	SkipReason    string               `json:"skip_reason,omitempty"`
	SearchSweeps  []ResearchStageSweep `json:"search_sweeps,omitempty"`
	DeepSweeps    []ResearchStageSweep `json:"deep_sweeps,omitempty"`
}

// LoadResearchStage reads <okfDir>/.research_stage.json (returning an empty state if absent).
func LoadResearchStage(okfDir string) (ResearchStageState, error) {
	path := filepath.Join(okfDir, researchStageFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ResearchStageState{Leads: []ResearchLead{}}, nil
		}
		return ResearchStageState{}, fmt.Errorf("read research stage %s: %w", path, err)
	}
	var st ResearchStageState
	if err := json.Unmarshal(raw, &st); err != nil {
		return ResearchStageState{}, fmt.Errorf("parse research stage %s: %w", path, err)
	}
	if st.Leads == nil {
		st.Leads = []ResearchLead{}
	}
	return st, nil
}

// SaveResearchStage atomically persists <okfDir>/.research_stage.json with mode 0600.
func SaveResearchStage(okfDir string, st ResearchStageState) error {
	if st.Leads == nil {
		st.Leads = []ResearchLead{}
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal research stage: %w", err)
	}
	raw = append(raw, '\n')
	return fsutil.AtomicWriteInRoot(okfDir, researchStageFile, raw, 0o600)
}

func (e *Engine) runResearchGateStep(
	ctx context.Context,
	stepCfg StepConfig,
	pending []string,
	asOf time.Time,
	asOfISO, model, thinking string,
	maxLeads int,
	dryRun bool,
	onProgress ProgressFunc,
) (ResearchStageState, error) {
	if e.cfg.LLM == nil {
		return ResearchStageState{}, errors.New("llm client is not configured")
	}
	if maxLeads <= 0 {
		maxLeads = MaxResearchLeads
	}
	recentEps, err := e.selectRecentEpisodes(pending, asOf)
	if err != nil {
		return ResearchStageState{}, err
	}
	allAtlas, _ := store.ListDocs(filepath.Join(e.cfg.OKFDir, "atlas"))
	var atlasDocs []store.Doc
	for _, d := range allAtlas {
		if d.Meta.Type == "territory" && d.Meta.Status == "active" {
			atlasDocs = append(atlasDocs, d)
		}
	}
	allInsights, _ := store.ListDocs(filepath.Join(e.cfg.OKFDir, "insights"))
	var schemaDocs []store.Doc
	var existingDiscoveries []store.Doc
	for _, d := range allInsights {
		if d.Meta.Type != "insight" {
			continue
		}
		origin := strings.ToLower(strings.TrimSpace(d.Meta.Origin))
		if origin == "external" || len(d.Meta.ExternalSources) > 0 {
			existingDiscoveries = append(existingDiscoveries, d)
		}
		if d.Meta.Status == "active" && origin != "external" {
			schemaDocs = append(schemaDocs, d)
		}
	}
	if len(recentEps) == 0 && len(atlasDocs) == 0 && len(schemaDocs) == 0 {
		return ResearchStageState{UpdatedAt: asOfISO, AsOf: asOfISO, Leads: []ResearchLead{}, SkipReason: "empty bundle"}, nil
	}

	epIndex := make(map[string]store.Doc, len(recentEps))
	for _, d := range recentEps {
		epIndex[d.Slug] = d
	}

	gateParts := []string{"Reference date: " + asOf.Format("2006-01-02")}
	if len(existingDiscoveries) > 0 {
		gateParts = append(gateParts, "\n## Existing Discovery Slugs (do not duplicate unless something shifted)")
		for _, d := range existingDiscoveries {
			gateParts = append(gateParts, fmt.Sprintf("- `%s` (%s): %s", d.Slug, d.Meta.Angle, d.Meta.Description))
		}
	}
	if len(atlasDocs) > 0 {
		gateParts = append(gateParts, "\n## Active Project Guides (atlas/)")
		for i, d := range atlasDocs {
			if i >= 25 {
				break
			}
			adrs := d.Meta.ADRTitles
			if len(adrs) > 6 {
				adrs = adrs[:6]
			}
			gateParts = append(gateParts, fmt.Sprintf("- `%s` (%s): %s | ADRs: %s", d.Slug, d.Meta.Title, d.Meta.Description, strings.Join(adrs, "; ")))
		}
	}
	if len(schemaDocs) > 0 {
		gateParts = append(gateParts, "\n## Active Internal Insights (insights/)")
		for i, d := range schemaDocs {
			if i >= 15 {
				break
			}
			gateParts = append(gateParts, fmt.Sprintf("- `%s` (%d pts, [%s]): %s", d.Slug, d.Meta.Score, strings.Join(d.Meta.Territories, ", "), d.Meta.Description))
		}
	}
	if len(recentEps) > 0 {
		gateParts = append(gateParts, "\n## Recent Episodes")
		start := 0
		if len(recentEps) > 20 {
			start = len(recentEps) - 20
		}
		for _, d := range recentEps[start:] {
			gateParts = append(gateParts, episodeCompactDigest(d, 750))
		}
	}

	gatePrompt, err := ResolveStepPrompt(stepCfg)
	if err != nil {
		return ResearchStageState{}, err
	}
	gateResp, err := e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
		Model:             model,
		SystemInstruction: gatePrompt,
		Prompt:            strings.Join(gateParts, "\n"),
		Schema:            llm.ResearchGateSchema(),
		ThinkingLevel:     thinking,
		DryRun:            dryRun,
		OnRetry:           retryProgressFn(nil, onProgress, StepResearchGate, "research gate"),
	})
	if err != nil {
		return ResearchStageState{}, err
	}
	if dryRun {
		return ResearchStageState{UpdatedAt: asOfISO, AsOf: asOfISO, Leads: []ResearchLead{}, SkipReason: "dry_run"}, nil
	}

	rawLeads := sliceOfMaps(gateResp.Data["leads"])
	if len(rawLeads) > maxLeads {
		rawLeads = rawLeads[:maxLeads]
	}
	st := ResearchStageState{
		UpdatedAt: asOfISO,
		AsOf:      asOfISO,
		Leads:     make([]ResearchLead, 0, len(rawLeads)),
	}
	if len(rawLeads) == 0 {
		st.SkipReason = firstNonEmptyStr(strField(gateResp.Data, "skip_reason"), "nothing worthy of external research")
		_ = SaveResearchStage(e.cfg.OKFDir, st)
		return st, nil
	}

	for _, lead := range rawLeads {
		slug := okf.Slugify(firstNonEmptyStr(strField(lead, "slug"), strField(lead, "title"), "discovery"), 64)
		if slug == "" {
			continue
		}
		depth := strings.ToLower(strings.TrimSpace(strField(lead, "depth")))
		if depth != "deep_research" {
			depth = "search"
		}
		angle := firstNonEmptyStr(strField(lead, "angle"), "upstream_alternative")
		terrs := canonicalizeList(strSliceField(lead, "territories"))
		epIDs := strSliceField(lead, "episode_ids")

		var localSources []string
		localSet := make(map[string]bool)
		addLocal := func(rel string) {
			if !localSet[rel] {
				localSet[rel] = true
				localSources = append(localSources, rel)
			}
		}
		terrLabel := "(cross-project)"
		if len(terrs) > 0 {
			terrLabel = strings.Join(terrs, ", ")
		}
		ctxLines := []string{
			"Lead title: " + firstNonEmptyStr(strField(lead, "title"), slug),
			"Angle: " + angle,
			"Why now: " + strField(lead, "why_now"),
			"Research question: " + strField(lead, "question"),
			"Territories: " + terrLabel,
		}
		for _, rawID := range epIDs {
			if cleanID, ok := safeEpisodeExists(e.cfg.OKFDir, rawID); ok {
				addLocal("../episodes/" + cleanID + ".md")
				if d, exists := epIndex[cleanID]; exists {
					ctxLines = append(ctxLines, episodeCompactDigest(d, 700))
				} else if meta, body, err := okf.ReadDoc(filepath.Join(e.cfg.OKFDir, "episodes", cleanID+".md")); err == nil {
					ctxLines = append(ctxLines, episodeCompactDigest(store.Doc{Slug: cleanID, Meta: meta, Body: body}, 700))
				}
			}
		}
		for _, t := range terrs {
			if isRegularFile(filepath.Join(e.cfg.OKFDir, "atlas", t+".md")) {
				addLocal("../atlas/" + t + ".md")
			}
		}
		terrSet := make(map[string]bool, len(terrs))
		for _, t := range terrs {
			terrSet[t] = true
		}
		for _, sd := range schemaDocs {
			for _, stT := range sd.Meta.Territories {
				if terrSet[okf.CanonicalizeTerritory(stT)] {
					addLocal("../insights/" + sd.Name)
					break
				}
			}
		}

		st.Leads = append(st.Leads, ResearchLead{
			Slug:         slug,
			Title:        firstNonEmptyStr(strField(lead, "title"), slug),
			Angle:        angle,
			Depth:        depth,
			WhyNow:       strField(lead, "why_now"),
			Question:     strField(lead, "question"),
			Territories:  terrs,
			EpisodeIDs:   epIDs,
			LocalSources: localSources,
			ContextText:  strings.Join(ctxLines, "\n"),
		})
	}

	_ = SaveResearchStage(e.cfg.OKFDir, st)
	return st, nil
}

func (e *Engine) runResearchSearchStep(
	ctx context.Context,
	stepCfg StepConfig,
	model, thinking string,
	workers int,
	dryRun bool,
	onProgress ProgressFunc,
) (int, error) {
	if e.cfg.LLM == nil {
		return 0, errors.New("llm client is not configured")
	}
	st, err := LoadResearchStage(e.cfg.OKFDir)
	if err != nil {
		return 0, err
	}
	var searchLeads []ResearchLead
	for _, l := range st.Leads {
		if l.Depth != "deep_research" {
			searchLeads = append(searchLeads, l)
		}
	}
	if len(searchLeads) == 0 || dryRun {
		return 0, nil
	}
	sysPrompt, err := ResolveStepPrompt(stepCfg)
	if err != nil {
		return 0, err
	}
	if workers <= 0 {
		workers = 2
	}

	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var progressMu sync.Mutex
	var sweeps []ResearchStageSweep
	var firstErr error

	for _, lead := range searchLeads {
		lead := lead
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			resp, callErr := e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
				Model:             model,
				SystemInstruction: sysPrompt,
				Prompt:            lead.ContextText,
				Schema:            llm.ResearchSweepSchema(),
				ThinkingLevel:     thinking,
				Grounded:          true,
				OnRetry:           retryProgressFn(&progressMu, onProgress, StepResearchSearch, lead.Slug),
			})
			if callErr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = callErr
				}
				mu.Unlock()
				return
			}
			rawJSON, _ := json.MarshalIndent(resp.Data, "", "  ")
			mu.Lock()
			sweeps = append(sweeps, ResearchStageSweep{
				LeadSlug:  lead.Slug,
				Depth:     "search",
				Report:    string(rawJSON),
				Citations: resp.Citations,
			})
			mu.Unlock()
		}()
	}
	wg.Wait()

	st.SearchSweeps = sweeps
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	_ = SaveResearchStage(e.cfg.OKFDir, st)
	return len(sweeps), firstErr
}

func (e *Engine) runResearchDeepStep(
	ctx context.Context,
	stepCfg StepConfig,
	deepResearchAgent string,
	workers, maxDeep int,
	dryRun bool,
	onProgress ProgressFunc,
) (int, error) {
	if e.cfg.LLM == nil {
		return 0, errors.New("llm client is not configured")
	}
	st, err := LoadResearchStage(e.cfg.OKFDir)
	if err != nil {
		return 0, err
	}
	if maxDeep <= 0 {
		maxDeep = DefaultMaxDeepResearch
	}
	var deepLeads []ResearchLead
	for _, l := range st.Leads {
		if l.Depth == "deep_research" && len(deepLeads) < maxDeep {
			deepLeads = append(deepLeads, l)
		}
	}
	if len(deepLeads) == 0 || dryRun {
		return 0, nil
	}
	briefPrompt, err := ResolveStepPrompt(stepCfg)
	if err != nil {
		return 0, err
	}
	if workers <= 0 {
		workers = 2
	}

	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var progressMu sync.Mutex
	var sweeps []ResearchStageSweep
	var firstErr error

	for _, lead := range deepLeads {
		lead := lead
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			drResp, callErr := e.cfg.LLM.DeepResearch(ctx, llm.DeepResearchRequest{
				Agent:   deepResearchAgent,
				Prompt:  briefPrompt + "\n\n" + lead.ContextText,
				OnRetry: retryProgressFn(&progressMu, onProgress, StepResearchDeep, lead.Slug),
			})
			if callErr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = callErr
				}
				mu.Unlock()
				return
			}
			mu.Lock()
			sweeps = append(sweeps, ResearchStageSweep{
				LeadSlug:  lead.Slug,
				Depth:     "deep_research",
				Report:    drResp.Report,
				Citations: drResp.Citations,
			})
			mu.Unlock()
		}()
	}
	wg.Wait()

	st.DeepSweeps = sweeps
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	_ = SaveResearchStage(e.cfg.OKFDir, st)
	return len(sweeps), firstErr
}

func (e *Engine) runConsolidateStep(
	ctx context.Context,
	stepCfg StepConfig,
	asOfISO, model, thinking string,
	allowGroundedFallback bool,
	dryRun bool,
	onProgress ProgressFunc,
) ([]string, int, error) {
	st, err := LoadResearchStage(e.cfg.OKFDir)
	if err != nil {
		return nil, 0, err
	}
	if len(st.Leads) == 0 || dryRun {
		return nil, 0, nil
	}
	if e.cfg.LLM == nil {
		return nil, 0, errors.New("llm client is not configured")
	}

	synthSys, err := ResolveStepPrompt(stepCfg)
	if err != nil {
		return nil, 0, err
	}

	sweepBySlug := make(map[string]ResearchStageSweep)
	for _, sw := range st.SearchSweeps {
		sweepBySlug[sw.LeadSlug] = sw
	}
	for _, sw := range st.DeepSweeps {
		sweepBySlug[sw.LeadSlug] = sw
	}

	var upserted []string
	skipped := 0
	var remainingLeads []ResearchLead

	for _, lead := range st.Leads {
		sw, hasSweep := sweepBySlug[lead.Slug]
		var synthResp llm.JSONResponse
		var callErr error
		if hasSweep {
			prompt := lead.ContextText + "\n\n## Research Sweep Findings\n" + sw.Report
			synthResp, callErr = e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
				Model:             model,
				SystemInstruction: synthSys,
				Prompt:            prompt,
				Schema:            llm.DiscoverySynthesisSchema(),
				ThinkingLevel:     thinking,
				OnRetry:           retryProgressFn(nil, onProgress, StepConsolidate, lead.Slug),
			})
		} else if allowGroundedFallback {
			// Fallback collapsed grounded synthesis if consolidate was triggered directly after research_gate.
			synthResp, callErr = e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
				Model:             model,
				SystemInstruction: synthSys,
				Prompt:            lead.ContextText,
				Schema:            llm.DiscoverySynthesisSchema(),
				ThinkingLevel:     thinking,
				Grounded:          true,
				OnRetry:           retryProgressFn(nil, onProgress, StepConsolidate, lead.Slug),
			})
		} else {
			remainingLeads = append(remainingLeads, lead)
			skipped++
			continue
		}
		if callErr != nil {
			skipped++
			continue
		}
		if !boolField(synthResp.Data, "worthy") {
			skipped++
			continue
		}

		citations := sw.Citations
		if len(citations) == 0 {
			citations = synthResp.Citations
		}
		extSources := buildExternalSources(synthResp.Data["external_sources"], citations, asOfISO)
		if len(extSources) == 0 {
			skipped++
			continue
		}

		finalSlug := okf.Slugify(firstNonEmptyStr(strField(synthResp.Data, "slug"), lead.Slug), 64)
		title := okf.SanitizeProse(firstNonEmptyStr(strField(synthResp.Data, "title"), lead.Title, finalSlug))
		desc := okf.CleanSummary(firstNonEmptyStr(strField(synthResp.Data, "description"), strField(synthResp.Data, "summary")), 220)
		wtr := okf.CleanTrigger(firstNonEmptyStr(strField(synthResp.Data, "when_to_read"), "Designing or refactoring "+lead.Title), 200)
		proofTier := strings.ToUpper(strings.TrimSpace(strField(synthResp.Data, "proof_tier")))
		if !validProofTiers[proofTier] {
			proofTier = "T2"
		}
		depth := lead.Depth
		if hasSweep && sw.Depth != "" {
			depth = sw.Depth
		}

		meta := okf.CardMeta{
			Type:            "insight",
			Origin:          "external",
			Title:           title,
			Description:     desc,
			WhenToRead:      wtr,
			Status:          "active",
			OKFVersion:      okf.Version,
			Angle:           lead.Angle,
			Depth:           depth,
			ProofTier:       proofTier,
			Territories:     canonicalizeList(lead.Territories),
			Tags:            strSliceField(synthResp.Data, "tags"),
			Sources:         lead.LocalSources,
			ExternalSources: extSources,
			Generated:       &okf.GeneratedInfo{At: asOfISO, By: "dreams/consolidate"},
		}
		body := renderDiscoveryBody(title, wtr, synthResp.Data, extSources, lead.LocalSources)
		rev, revErr := e.runSimplificationReview(ctx, StepConsolidate, "insight", "external", meta, body, model, thinking, dryRun, onProgress)
		if revErr != nil || !rev.Approved {
			skipped++
			continue
		}
		applyReviewToMeta(&meta, rev)
		if rev.Summary != "" {
			synthResp.Data["summary"] = rev.Summary
		}
		body = renderDiscoveryBody(meta.Title, meta.WhenToRead, synthResp.Data, extSources, lead.LocalSources)
		if issues := okf.ValidateCardQuality("insight", "external", meta, body); len(issues) > 0 {
			skipped++
			continue
		}
		if err := okf.WriteDoc(e.cfg.OKFDir, "insights/"+finalSlug+".md", meta, body); err != nil {
			return upserted, skipped, err
		}
		upserted = append(upserted, finalSlug)
	}
	st.Leads = remainingLeads
	st.SearchSweeps = nil
	st.DeepSweeps = nil
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	_ = SaveResearchStage(e.cfg.OKFDir, st)
	return upserted, skipped, nil
}

func buildExternalSources(raw any, citations []llm.Citation, asOfISO string) []okf.ExternalSource {
	seen := make(map[string]bool)
	var out []okf.ExternalSource
	add := func(u, title, tier string) {
		u = strings.TrimSpace(u)
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return
		}
		if seen[u] {
			return
		}
		seen[u] = true
		tier = strings.ToUpper(strings.TrimSpace(tier))
		if !validProofTiers[tier] {
			tier = "T2"
		}
		out = append(out, okf.ExternalSource{
			URL:         u,
			Title:       okf.SanitizeProse(firstNonEmptyStr(title, u)),
			Tier:        tier,
			RetrievedAt: asOfISO,
		})
	}
	for _, m := range sliceOfMaps(raw) {
		add(strField(m, "url"), strField(m, "title"), strField(m, "tier"))
	}
	for _, c := range citations {
		add(c.URL, c.Title, "T2")
	}
	return out
}

func renderDiscoveryBody(title, whenToRead string, data map[string]any, extSources []okf.ExternalSource, localSources []string) string {
	lines := []string{"# " + title}
	if summary := okf.SanitizeProse(firstNonEmptyStr(strField(data, "summary"), strField(data, "description"))); summary != "" {
		lines = append(lines, "", summary)
	}
	if wtr := okf.SanitizeProse(whenToRead); wtr != "" {
		lines = append(lines, "", "- **Read when**: "+wtr)
	}
	if surprises := strSliceField(data, "surprise"); len(surprises) > 0 {
		lines = append(lines, "", "## What Changed")
		for _, s := range surprises {
			if clean := okf.SanitizeProse(s); clean != "" {
				lines = append(lines, "- "+clean)
			}
		}
	} else if s := okf.SanitizeProse(strField(data, "surprise")); s != "" {
		lines = append(lines, "", "## What Changed", "", s)
	}
	if alts := strSliceField(data, "alternatives"); len(alts) > 0 {
		lines = append(lines, "", "## Actionable Alternatives")
		for _, a := range alts {
			if clean := okf.SanitizeProse(a); clean != "" {
				lines = append(lines, "- "+clean)
			}
		}
	}
	if b := okf.SanitizeProse(firstNonEmptyStr(strField(data, "boundaries"), strField(data, "tradeoffs"))); b != "" {
		lines = append(lines, "", "## Boundaries", "", b)
	}
	if acts := strSliceField(data, "next_actions"); len(acts) > 0 {
		lines = append(lines, "", "## Next Actions")
		for _, a := range acts {
			if clean := okf.SanitizeProse(a); clean != "" {
				lines = append(lines, "- "+clean)
			}
		}
	}
	if len(extSources) > 0 {
		lines = append(lines, "", "## External Sources")
		for _, ext := range extSources {
			lines = append(lines, fmt.Sprintf("- `[%s]` [%s](%s)", ext.Tier, ext.Title, ext.URL))
		}
	}
	if len(localSources) > 0 {
		lines = append(lines, "", "## Local Grounding")
		for _, src := range localSources {
			lines = append(lines, fmt.Sprintf("- [%s](%s)", filepath.Base(src), src))
		}
	}
	return strings.Join(lines, "\n") + "\n"
}
