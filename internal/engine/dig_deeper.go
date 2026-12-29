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
	"strings"
	"time"

	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/store"
	"github.com/danicat/dreams/prompts"
)

// DigDeeperOpts configures a focused web-grounded deep-dive investigation on one card.
type DigDeeperOpts struct {
	RelPath       string
	Model         string
	ThinkingLevel string
	Focus         string
}

// DigDeeperResult describes the discovery card written by DigDeeper.
type DigDeeperResult struct {
	Slug       string `json:"slug"`
	RelPath    string `json:"rel_path"`
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	SourceCard string `json:"source_card"`
}

// DigDeeper performs a grounded web investigation anchored on any existing OKF
// card (atlas, insights, episodes, or graveyard) and writes a new
// cited external insight card under insights/deep-<slug>.md.
func (e *Engine) DigDeeper(ctx context.Context, opts DigDeeperOpts, onProgress ProgressFunc) (DigDeeperResult, error) {
	if e.cfg.LLM == nil {
		return DigDeeperResult{}, errors.New("llm client is not configured")
	}
	relPath := strings.TrimSpace(opts.RelPath)
	if relPath == "" {
		return DigDeeperResult{}, errors.New("rel_path is required")
	}

	unlock, err := e.lockBundle()
	if err != nil {
		return DigDeeperResult{}, err
	}
	defer func() { _ = unlock() }()

	if err := store.EnsureBundle(e.cfg.OKFDir); err != nil {
		return DigDeeperResult{}, err
	}

	emit := func(step, status string, cur, tot int, msg string) {
		if onProgress != nil {
			onProgress(ProgressEvent{
				Step:    step,
				Status:  status,
				Current: cur,
				Total:   tot,
				Message: msg,
			})
		}
	}

	emit("dig_deeper", "running", 1, 4, fmt.Sprintf("Reading source card %s", relPath))
	detail, err := store.ReadCard(e.cfg.OKFDir, relPath)
	if err != nil {
		return DigDeeperResult{}, fmt.Errorf("read card %q: %w", relPath, err)
	}

	sysPrompt, err := prompts.Load("dig_deeper.md")
	if err != nil {
		return DigDeeperResult{}, fmt.Errorf("load dig_deeper.md: %w", err)
	}

	model := firstNonEmptyStr(opts.Model, llm.DefaultModel())
	thinking := firstNonEmptyStr(opts.ThinkingLevel, "high")

	var userPrompt strings.Builder
	fmt.Fprintf(&userPrompt, "Source card: %s\nType: %s\nTitle: %s\nDescription: %s\n",
		detail.Path, detail.Meta.Type, detail.Meta.Title, detail.Meta.Description)
	if len(detail.Meta.Territories) > 0 {
		fmt.Fprintf(&userPrompt, "Territories: %s\n", strings.Join(detail.Meta.Territories, ", "))
	}
	if strings.TrimSpace(opts.Focus) != "" {
		fmt.Fprintf(&userPrompt, "\nUser focus question:\n%s\n", strings.TrimSpace(opts.Focus))
	}
	fmt.Fprintf(&userPrompt, "\nCard contents:\n%s\n", detail.Body)

	emit("dig_deeper", "running", 2, 4, fmt.Sprintf("Searching web with %s (thinking: %s)", model, thinking))
	resp, err := e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
		Model:             model,
		SystemInstruction: sysPrompt,
		Prompt:            userPrompt.String(),
		Schema:            llm.DiscoverySynthesisSchema(),
		ThinkingLevel:     thinking,
		Grounded:          true,
		OnRetry: func(attempt, maxRetries int, wait time.Duration, _ error) {
			emit("dig_deeper", "running", 2, 4, fmt.Sprintf("Rate limited on %s; waiting %s before retry %d/%d", relPath, wait.Round(time.Second), attempt, maxRetries))
		},
	})
	if err != nil {
		return DigDeeperResult{}, fmt.Errorf("dig deeper search failed: %w", err)
	}

	if !boolField(resp.Data, "worthy") {
		reason := firstNonEmptyStr(strField(resp.Data, "skip_reason"), "findings did not meet quality bar")
		return DigDeeperResult{}, fmt.Errorf("dig deeper rejected low-signal draft: %s", reason)
	}

	asOfISO := time.Now().UTC().Format(time.RFC3339)
	extSources := buildExternalSources(resp.Data["external_sources"], resp.Citations, asOfISO)
	if len(extSources) == 0 {
		reason := firstNonEmptyStr(strField(resp.Data, "skip_reason"), "no verifiable external sources found")
		return DigDeeperResult{}, fmt.Errorf("dig deeper found no verifiable external citations: %s", reason)
	}

	baseSlug := okf.Slugify(strings.TrimSuffix(filepath.Base(detail.Path), ".md"), 48)
	finalSlug := "deep-" + baseSlug
	title := okf.SanitizeProse(firstNonEmptyStr(strField(resp.Data, "title"), "Deep Dive: "+detail.Meta.Title, finalSlug))
	desc := okf.CleanSummary(firstNonEmptyStr(strField(resp.Data, "description"), strField(resp.Data, "summary")), 220)
	wtr := okf.CleanTrigger(firstNonEmptyStr(strField(resp.Data, "when_to_read"), "Working on "+detail.Meta.Title), 200)
	proofTier := strings.ToUpper(strings.TrimSpace(strField(resp.Data, "proof_tier")))
	if !validProofTiers[proofTier] {
		proofTier = "T2"
	}

	terrs := canonicalizeList(detail.Meta.Territories)
	if detail.Meta.Type == "territory" {
		terrs = canonicalizeList(append(terrs, baseSlug))
	}
	localSources := []string{"../" + filepath.ToSlash(detail.Path)}

	meta := okf.CardMeta{
		Type:            "insight",
		Origin:          "external",
		Title:           title,
		Description:     desc,
		WhenToRead:      wtr,
		Status:          "active",
		OKFVersion:      okf.Version,
		Angle:           "deep_dive",
		Depth:           "search",
		ProofTier:       proofTier,
		Territories:     terrs,
		Tags:            strSliceField(resp.Data, "tags"),
		Sources:         localSources,
		ExternalSources: extSources,
		Generated:       &okf.GeneratedInfo{At: asOfISO, By: "dreams/dig_deeper"},
	}
	body := renderDiscoveryBody(title, wtr, resp.Data, extSources, localSources)

	rev, revErr := e.runSimplificationReview(ctx, "dig_deeper", "insight", "external", meta, body, model, thinking, false, onProgress)
	if revErr != nil {
		return DigDeeperResult{}, fmt.Errorf("simplification review failed: %w", revErr)
	}
	if !rev.Approved {
		return DigDeeperResult{}, fmt.Errorf("dig deeper draft rejected by simplification review: %s", rev.Reason)
	}
	applyReviewToMeta(&meta, rev)
	if rev.Summary != "" {
		resp.Data["summary"] = rev.Summary
	}
	body = renderDiscoveryBody(meta.Title, meta.WhenToRead, resp.Data, extSources, localSources)
	if issues := okf.ValidateCardQuality("insight", "external", meta, body); len(issues) > 0 {
		return DigDeeperResult{}, fmt.Errorf("dig deeper draft failed quality gate: %s", strings.Join(issues, "; "))
	}

	outRel := "insights/" + finalSlug + ".md"
	emit("dig_deeper", "running", 3, 4, fmt.Sprintf("Writing %s", outRel))
	if err := okf.WriteDoc(e.cfg.OKFDir, outRel, meta, body); err != nil {
		return DigDeeperResult{}, fmt.Errorf("write insight card: %w", err)
	}
	if _, err := store.RenderBundleViews(e.cfg.OKFDir, true); err != nil {
		return DigDeeperResult{}, fmt.Errorf("render views: %w", err)
	}

	emit("dig_deeper", "running", 4, 4, fmt.Sprintf("Created %s (%d external sources)", outRel, len(extSources)))
	return DigDeeperResult{
		Slug:       finalSlug,
		RelPath:    outRel,
		Title:      meta.Title,
		Summary:    meta.Description,
		SourceCard: detail.Path,
	}, nil
}
