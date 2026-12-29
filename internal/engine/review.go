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
	"strings"

	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/prompts"
)

// SimplificationReview holds the outcome of the mandatory contrarian
// simplification review (Uno-Reverse) run before saving any consolidated or
// reduced card.
type SimplificationReview struct {
	Approved    bool
	Reason      string
	Cuts        []string
	Title       string
	Description string
	WhenToRead  string
	Summary     string
}

// runSimplificationReview runs prompts/uno_reverse_review.md against a candidate
// card draft. It is strictly fail-closed: any LLM error, missing approval flag,
// or explicit approved=false rejects the draft before it is written or injected.
func (e *Engine) runSimplificationReview(
	ctx context.Context,
	stage, kind, origin string,
	meta okf.CardMeta,
	body, model, thinking string,
	dryRun bool,
	onProgress ProgressFunc,
) (SimplificationReview, error) {
	if dryRun {
		return SimplificationReview{Approved: true, Reason: "dry_run"}, nil
	}
	if e.cfg.LLM == nil {
		return SimplificationReview{Approved: false, Reason: "llm client not configured"}, errors.New("llm client is not configured")
	}

	sysPrompt, err := prompts.Load("uno_reverse_review.md")
	if err != nil {
		return SimplificationReview{Approved: false, Reason: err.Error()}, err
	}

	var draft strings.Builder
	fmt.Fprintf(&draft, "Stage: %s\nKind: %s\n", stage, kind)
	if origin != "" {
		fmt.Fprintf(&draft, "Origin: %s\n", origin)
	}
	fmt.Fprintf(&draft, "Title: %s\nDescription: %s\n", meta.Title, meta.Description)
	if meta.WhenToRead != "" {
		fmt.Fprintf(&draft, "WhenToRead: %s\n", meta.WhenToRead)
	}
	if len(meta.Territories) > 0 {
		fmt.Fprintf(&draft, "Territories: %s\n", strings.Join(meta.Territories, ", "))
	}
	if len(meta.ExternalSources) > 0 {
		fmt.Fprintf(&draft, "ExternalSourcesCount: %d\n", len(meta.ExternalSources))
	}
	fmt.Fprintf(&draft, "\n## Candidate Draft Body\n%s\n", strings.TrimSpace(body))

	resp, err := e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
		Model:             model,
		SystemInstruction: sysPrompt,
		Prompt:            draft.String(),
		Schema:            llm.SimplificationReviewSchema(),
		ThinkingLevel:     thinking,
		OnRetry:           retryProgressFn(nil, onProgress, stage, "simplification review"),
	})
	if err != nil {
		return SimplificationReview{Approved: false, Reason: err.Error()}, err
	}

	approved := boolField(resp.Data, "approved")
	rev := SimplificationReview{
		Approved:    approved,
		Reason:      okf.SanitizeProse(firstNonEmptyStr(strField(resp.Data, "reason"), "rejected by simplification review")),
		Cuts:        sanitizeSlice(strSliceField(resp.Data, "cuts")),
		Title:       okf.SanitizeProse(strField(resp.Data, "title")),
		Description: okf.CleanSummary(strField(resp.Data, "description"), 220),
		WhenToRead:  okf.CleanTrigger(strField(resp.Data, "when_to_read"), 200),
		Summary:     okf.SanitizeProse(strField(resp.Data, "summary")),
	}
	return rev, nil
}

func applyReviewToMeta(meta *okf.CardMeta, rev SimplificationReview) {
	if rev.Title != "" {
		meta.Title = rev.Title
	}
	if rev.Description != "" {
		meta.Description = rev.Description
	}
	if rev.WhenToRead != "" {
		meta.WhenToRead = rev.WhenToRead
	}
}
