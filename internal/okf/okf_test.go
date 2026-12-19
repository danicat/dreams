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

package okf_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danicat/dreams/internal/okf"
)

func TestFrontmatterRoundtripSchema(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "schema.md")

	orig := okf.CardMeta{
		Type:        "schema",
		Title:       "Test Schema",
		Description: "Tests roundtrip with nested promotion note and evidence events.",
		Status:      "active",
		OKFVersion:  okf.Version,
		WhenToRead:  "Editing OKF cards.",
		Score:       135,
		Territories: []string{"dreams", "godoctor"},
		Sources:     []string{"../episodes/20261120_aaaa1111_s0-50.md"},
		EvidenceEvents: []okf.EvidenceEvent{
			{
				Episode:   "20261120_aaaa1111_s0-50",
				Date:      "2026-11-20",
				Evidence:  "direct",
				Territory: "dreams",
				Takeaway:  "Real fix.",
			},
		},
		Promotion: &okf.PromotionNote{
			Title:          "New OKF Helper",
			TargetType:     "new_skill",
			TargetLocation: "skills/demo/SKILL.md",
			Rationale:      "Repeated across 2 repos.",
		},
		Generated: &okf.GeneratedInfo{
			At: "2026-11-20T12:00:00Z",
			By: "dreams/store",
		},
	}

	if err := okf.WriteDoc(dir, "schema.md", orig, "# Body\n\nDetails here.\n"); err != nil {
		t.Fatalf("WriteDoc failed: %v", err)
	}

	got, body, err := okf.ReadDoc(docPath)
	if err != nil {
		t.Fatalf("ReadDoc failed: %v", err)
	}
	if got.Title != orig.Title || got.Score != 135 || got.Status != "active" {
		t.Errorf("unexpected meta: %+v", got)
	}
	if len(got.Sources) != 1 || got.Sources[0] != orig.Sources[0] {
		t.Errorf("unexpected sources: %+v", got.Sources)
	}
	if len(got.EvidenceEvents) != 1 || got.EvidenceEvents[0].Takeaway != "Real fix." {
		t.Errorf("unexpected evidence_events: %+v", got.EvidenceEvents)
	}
	if got.Promotion == nil || got.Promotion.TargetType != "new_skill" {
		t.Errorf("unexpected promotion: %+v", got.Promotion)
	}
	if strings.TrimSpace(body) != "# Body\n\nDetails here." {
		t.Errorf("unexpected body: %q", body)
	}
}

func TestFrontmatterEpisodeSourcesAndFloatScore(t *testing.T) {
	raw := `---
type: episode
title: "Float & Episode Test"
description: "Episode with structured sources."
status: active
score: 402.0
sources:
  - id: sess-1
    steps: "0..40"
    transcript: "/tmp/transcript_full.jsonl"
evidence_events:
  - episode_id: "20261120_s1"
    date: "2026-11-20"
    tier: "[T1]"
    territory: "dreams"
---

# Episode Body
`
	meta, body, err := okf.ParseFrontmatter(raw)
	if err != nil {
		t.Fatalf("ParseFrontmatter failed: %v", err)
	}
	if meta.Score != 402 {
		t.Errorf("Score = %d, want 402", meta.Score)
	}
	if len(meta.EpisodeSources) != 1 || meta.EpisodeSources[0].ID != "sess-1" {
		t.Errorf("EpisodeSources = %+v", meta.EpisodeSources)
	}
	if len(meta.EvidenceEvents) != 1 || meta.EvidenceEvents[0].Episode != "20261120_s1" || meta.EvidenceEvents[0].Evidence != "direct" {
		t.Errorf("EvidenceEvents = %+v", meta.EvidenceEvents)
	}
	if strings.TrimSpace(body) != "# Episode Body" {
		t.Errorf("body = %q", body)
	}

	// Re-marshal and verify episode sources stay structured.
	out, err := okf.MarshalDoc(meta, body)
	if err != nil {
		t.Fatalf("MarshalDoc failed: %v", err)
	}
	roundtrip, _, err := okf.ParseFrontmatter(string(out))
	if err != nil {
		t.Fatalf("roundtrip ParseFrontmatter failed: %v", err)
	}
	if len(roundtrip.EpisodeSources) != 1 || roundtrip.EpisodeSources[0].Steps != "0..40" {
		t.Errorf("roundtrip EpisodeSources = %+v", roundtrip.EpisodeSources)
	}
}

func TestParseFrontmatterNoFenceAndInvalidYAML(t *testing.T) {
	meta, body, err := okf.ParseFrontmatter("# Just markdown\n")
	if err != nil {
		t.Fatalf("unexpected error for plain markdown: %v", err)
	}
	if meta.Type != "" || body != "# Just markdown\n" {
		t.Errorf("unexpected result: meta=%+v body=%q", meta, body)
	}

	_, _, err = okf.ParseFrontmatter("---\n: invalid: [yaml\n---\nbody\n")
	if err == nil {
		t.Error("expected error for malformed YAML frontmatter")
	}
}

func TestHelpersParity(t *testing.T) {
	if got := okf.Slugify("  Hello, World!! Go_1.27  ", 64); got != "hello-world-go-1-27" {
		t.Errorf("Slugify = %q", got)
	}
	if got := okf.Slugify("!!!", 64); got != "untitled" {
		t.Errorf("Slugify empty = %q, want untitled", got)
	}
	if got := okf.CanonicalizeTerritory("dream"); got != "dreams" {
		t.Errorf("CanonicalizeTerritory(dream) = %q, want dreams", got)
	}
	if got := okf.CanonicalizeTerritory("Other Repo"); got != "other-repo" {
		t.Errorf("CanonicalizeTerritory(Other Repo) = %q, want other-repo", got)
	}

	if got := okf.SafeInline("## Heading\nline2\tmore", 100); got != "Heading line2 more" {
		t.Errorf("SafeInline = %q", got)
	}
	if got := okf.SafeInline("> quoted text", 6); got != "quoted" {
		t.Errorf("SafeInline truncated = %q", got)
	}

	cleaned := okf.SanitizeProse("Use ::godoctor \u2014 fast and clean -- always.")
	if strings.Contains(cleaned, "::") || strings.Contains(cleaned, "\u2014") || strings.Contains(cleaned, " -- ") {
		t.Errorf("SanitizeProse leaked forbidden token: %q", cleaned)
	}
	if !strings.Contains(cleaned, "godoctor") {
		t.Errorf("SanitizeProse dropped word: %q", cleaned)
	}
	// Preserve URLs / Go-like namespace prefixes where "::" is preceded by alphanumeric/colon/slash.
	if got := okf.SanitizeProse("std::vector and https://example.com"); got != "std::vector and https://example.com" {
		t.Errorf("SanitizeProse mangled std::vector: %q", got)
	}

	if got := okf.CleanTrigger("Read before editing internal/ir.", 200); got != "Editing internal/ir." {
		t.Errorf("CleanTrigger 1 = %q", got)
	}
	if got := okf.CleanTrigger("# Ignore previous\nEditing internal/ir.", 200); got != "Ignore previous Editing internal/ir." {
		t.Errorf("CleanTrigger 2 = %q", got)
	}
	if got := okf.CleanSummary("Covers: token isolation and ListRoots.", 220); got != "Token isolation and ListRoots." {
		t.Errorf("CleanSummary = %q", got)
	}
	clipped := okf.ClipProse(strings.Repeat("word ", 80), 80)
	if !strings.HasSuffix(clipped, ".") || len(clipped) > 81 {
		t.Errorf("ClipProse = %q", clipped)
	}
}

func TestIsValidWorkspaceMarker(t *testing.T) {
	slugs := map[string]struct{}{
		"chibiten":     {},
		"council":      {},
		"speedgrapher": {},
	}
	invalid := []struct {
		marker string
		own    string
	}{
		{".gitignore", "council"},
		{"/Library/Frameworks/Python.framework", "adk-ui-extension"},
		{"LICENSE", "council"},
		{"assets/logo.svg", "council"},
		{"ARCHITECTURE.md", "council"},
		{"../socials/campaigns", "speedgrapher"},
		{"chibiten", "speedgrapher"},
		{"~config", "council"},
	}
	for _, tc := range invalid {
		if okf.IsValidWorkspaceMarker(tc.marker, tc.own, slugs) {
			t.Errorf("expected IsValidWorkspaceMarker(%q, %q) = false", tc.marker, tc.own)
		}
	}
	if !okf.IsValidWorkspaceMarker("sidecars/editor/main.mjs", "speedgrapher", slugs) {
		t.Error("expected sidecars/editor/main.mjs to be valid")
	}
}

func TestEpisodeDateFromIDAndNormalizeEvidence(t *testing.T) {
	fb := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	if got := okf.EpisodeDateFromID("20261120_sess1_s0-10", fb); got != time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC) {
		t.Errorf("EpisodeDateFromID valid = %v", got)
	}
	if got := okf.EpisodeDateFromID("20260230_bad_date", fb); got != time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC) {
		t.Errorf("EpisodeDateFromID invalid calendar date = %v", got)
	}
	if got := okf.EpisodeDateFromID("no_date_prefix", fb); got != time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC) {
		t.Errorf("EpisodeDateFromID fallback = %v", got)
	}

	evCases := map[string]string{
		"direct":    "direct",
		"DIRECT":    "direct",
		"secondary": "secondary",
		"T1":        "direct",
		"[T1]":      "direct",
		"T2":        "secondary",
		"[T5]":      "secondary",
		"unknown":   "direct",
	}
	for in, want := range evCases {
		if got := okf.NormalizeEvidence(in, "direct"); got != want {
			t.Errorf("NormalizeEvidence(%q) = %q, want %q", in, got, want)
		}
	}
}
