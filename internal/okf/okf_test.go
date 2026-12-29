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
	"os"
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
	for _, emptyIn := range []string{"", "   ", "\t\n", "---", "!!!", "   ---   "} {
		if got := okf.CanonicalizeTerritory(emptyIn); got != "" {
			t.Errorf("CanonicalizeTerritory(%q) = %q, want empty string", emptyIn, got)
		}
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
	if got := okf.NormalizeEvidence("unknown", ""); got != "direct" {
		t.Errorf("NormalizeEvidence(unknown, '') = %q, want direct", got)
	}
	if got := okf.NormalizeEvidence("unknown", "secondary"); got != "secondary" {
		t.Errorf("NormalizeEvidence(unknown, secondary) = %q, want secondary", got)
	}
	// Zero fallback returns today's UTC midnight.
	today := time.Now().UTC()
	wantToday := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if got := okf.EpisodeDateFromID("no_prefix", time.Time{}); !got.Equal(wantToday) {
		t.Errorf("EpisodeDateFromID(no_prefix, zero) = %v, want %v", got, wantToday)
	}
}

func TestFrontmatterAndHelpersSecurityBoundaries(t *testing.T) {
	// CRLF frontmatter, empty frontmatter, EOF fence without trailing newline, and unclosed fence.
	crlf := "---\r\ntype: insight\r\ntitle: CRLF Card\r\n---\r\nLine 1\r\nLine 2\r\n"
	meta, body, err := okf.ParseFrontmatter(crlf)
	if err != nil || meta.Title != "CRLF Card" || body != "Line 1\nLine 2\n" {
		t.Errorf("CRLF parse = (%+v, %q, %v)", meta, body, err)
	}
	emptyMeta, emptyBody, err := okf.ParseFrontmatter("---\n---\n\nJust body\n")
	if err != nil || emptyMeta.Title != "" || emptyBody != "Just body\n" {
		t.Errorf("empty frontmatter = (%+v, %q, %v)", emptyMeta, emptyBody, err)
	}
	eofMeta, eofBody, err := okf.ParseFrontmatter("---\ntitle: EOF Only\n---")
	if err != nil || eofMeta.Title != "EOF Only" || eofBody != "" {
		t.Errorf("EOF fence = (%+v, %q, %v)", eofMeta, eofBody, err)
	}
	unclosed := "---\ntitle: Unclosed\nbody"
	uMeta, uBody, err := okf.ParseFrontmatter(unclosed)
	if err != nil || uMeta.Title != "" || uBody != unclosed {
		t.Errorf("unclosed fence = (%+v, %q, %v)", uMeta, uBody, err)
	}
	if _, _, err := okf.ReadDoc(filepath.Join(t.TempDir(), "missing.md")); err == nil {
		t.Error("expected ReadDoc on missing file to fail")
	}
	// Invalid score scalar fails YAML parse.
	if _, _, err := okf.ParseFrontmatter("---\nscore: not-a-number\n---\n"); err == nil {
		t.Error("expected invalid score scalar to return error")
	}
	// MarshalDoc with empty body ends cleanly with closing fence.
	marshaled, err := okf.MarshalDoc(okf.CardMeta{Type: "insight", Title: "Empty Body"}, "   ")
	if err != nil || !strings.HasSuffix(string(marshaled), "---\n") {
		t.Errorf("MarshalDoc empty body = %q, err=%v", string(marshaled), err)
	}

	// Slugify / SafeInline / ClipProse / CleanTrigger / CleanSummary boundaries.
	if got := okf.Slugify(strings.Repeat("a", 80), 0); len(got) != 64 {
		t.Errorf("Slugify default maxLen len = %d, want 64", len(got))
	}
	if got := okf.Slugify("alpha-beta", 6); got != "alpha" {
		t.Errorf("Slugify trim trailing hyphen = %q, want alpha", got)
	}
	if got := okf.SafeInline("hello world", 0); got != "hello world" {
		t.Errorf("SafeInline(max=0) = %q", got)
	}
	if got := okf.ClipProse("Short.", 0); got != "Short." {
		t.Errorf("ClipProse(max=0) = %q", got)
	}
	if got := okf.ClipProse("First sentence is fairly long. Second sentence pushes past the window limit here.", 40); got != "First sentence is fairly long." {
		t.Errorf("ClipProse sentence boundary = %q", got)
	}
	if got := okf.ClipProse("UnbrokenSuperLongIdentifierWithoutAnySpacesAtAll", 12); got != "UnbrokenSupe." {
		t.Errorf("ClipProse hard cut = %q", got)
	}
	if got := okf.CleanTrigger("Read when: debugging lock contention", 0); got != "Debugging lock contention" {
		t.Errorf("CleanTrigger(max=0) = %q", got)
	}
	if got := okf.CleanSummary("Documents: caching invariants", 0); got != "Caching invariants" {
		t.Errorf("CleanSummary(max=0) = %q", got)
	}
	if got := okf.SanitizeProse(""); got != "" {
		t.Errorf("SanitizeProse('') = %q", got)
	}

	// Exhaustive IsValidWorkspaceMarker security checks.
	slugs := map[string]struct{}{"chibiten": {}, "speedgrapher": {}}
	badMarkers := []string{
		"",
		"   ",
		"/",
		"///",
		"bad\x00marker",
		`dir\file.go`,
		"C:file.go",
		`D:\repo\file.go`,
		"a/../b",
		"a/.hidden/file.go",
		".env",
		"~user/file",
		"src",
		"makefile",
		"chibiten",
	}
	for _, m := range badMarkers {
		if okf.IsValidWorkspaceMarker(m, "speedgrapher", slugs) {
			t.Errorf("expected IsValidWorkspaceMarker(%q) = false", m)
		}
	}
	// Own slug is allowed; nested non-generic relative paths are allowed.
	if !okf.IsValidWorkspaceMarker("speedgrapher", "speedgrapher", slugs) {
		t.Error("expected own slug to be allowed as workspace marker")
	}
	if !okf.IsValidWorkspaceMarker("cmd/dreams/main.go", "dreams", slugs) {
		t.Error("expected cmd/dreams/main.go to be allowed")
	}
}

func TestGenericSubfolderTerritoriesAndRepoResolution(t *testing.T) {
	for _, generic := range []string{"internal", "cmd", "docs", "ui", "examples", "mcp", "pkg", "src"} {
		if !okf.IsGenericSubfolderTerritory(generic) {
			t.Errorf("expected IsGenericSubfolderTerritory(%q) = true", generic)
		}
		if got := okf.CanonicalizeTerritory(generic); got != "" {
			t.Errorf("CanonicalizeTerritory(%q) = %q, want empty", generic, got)
		}
	}
	if got := okf.CanonicalizeTerritory("dreams/internal/engine"); got != "dreams" {
		t.Errorf("CanonicalizeTerritory(dreams/internal/engine) = %q, want dreams", got)
	}
	if got := okf.CanonicalizeTerritory("/Users/dev/projects/tabby/cmd/tabby"); got != "tabby" {
		t.Errorf("CanonicalizeTerritory(/Users/dev/projects/tabby/cmd/tabby) = %q, want tabby", got)
	}

	// Real git repository with nested subfolder resolves to real repo name.
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "projects", "dreams")
	subDir := filepath.Join(repoDir, "internal", "engine")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git", "worktrees", "T-0338"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := okf.ResolveRepoTerritory(subDir); got != "dreams" {
		t.Errorf("ResolveRepoTerritory(subfolder) = %q, want dreams", got)
	}

	// Git worktree nested under another project's folder resolves to the real repo via .git gitdir.
	wtDir := filepath.Join(tmp, "plugin_data", "tabby", "worktrees", "T-0338")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitdirLine := "gitdir: " + filepath.Join(repoDir, ".git", "worktrees", "T-0338") + "\n"
	if err := os.WriteFile(filepath.Join(wtDir, ".git"), []byte(gitdirLine), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := okf.ResolveRepoTerritory(wtDir); got != "dreams" {
		t.Errorf("ResolveRepoTerritory(worktree) = %q, want dreams", got)
	}
}

func TestValidateCardQualityFailClosed(t *testing.T) {
	// Shallow web-search link dump must be rejected.
	linkDumpMeta := okf.CardMeta{
		Type:        "insight",
		Origin:      "external",
		Title:       "Go Path Guard Links",
		Description: "Links about Go path guards.",
		WhenToRead:  "Hardening file path checks.",
		Status:      "active",
		Territories: []string{"dreams"},
		ExternalSources: []okf.ExternalSource{
			{URL: "https://go.dev/doc/go1.25", Title: "Go 1.25", Tier: "T1"},
		},
	}
	linkDumpBody := strings.Join([]string{
		"# Go Path Guard Links",
		"",
		"## Alternatives",
		"- Use os.OpenRoot.",
		"",
		"## External Sources",
		"- `[T1]` [Go 1.25](https://go.dev/doc/go1.25)",
		"- `[T1]` [os/root.go](https://go.dev/src/os/root.go)",
		"- `[T1]` [Go Blog](https://go.dev/blog/osroot)",
	}, "\n")
	if issues := okf.ValidateCardQuality("insight", "external", linkDumpMeta, linkDumpBody); len(issues) == 0 {
		t.Fatal("expected shallow link dump to fail ValidateCardQuality")
	}

	// AI filler, meta-commentary, vanity counts, and generic subfolder territory must fail.
	badMeta := okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "Seamless Tapestry of 760 commits",
		Description: "This guide covers `foo` `bar` `baz` — delve into it.",
		WhenToRead:  "Debugging",
		Status:      "active",
		Territories: []string{"internal"},
	}
	if issues := okf.ValidateCardQuality("insight", "internal", badMeta, "It's not a bug, it's a feature."); len(issues) < 4 {
		t.Fatalf("expected multiple plain-English violations, got %v", issues)
	}

	// High-signal plain-English external insight passes cleanly.
	goodMeta := okf.CardMeta{
		Type:        "insight",
		Origin:      "external",
		Title:       "Use Go os.OpenRoot for Confined File Operations",
		Description: "Replace custom symlink path guards with Go's standard root-confined file API.",
		WhenToRead:  "Writing or reading user-supplied relative paths inside a Go bundle.",
		Status:      "active",
		Territories: []string{"dreams"},
		ExternalSources: []okf.ExternalSource{
			{URL: "https://go.dev/blog/osroot", Title: "Traversal-resistant file APIs", Tier: "T1"},
		},
	}
	goodBody := strings.Join([]string{
		"# Use Go os.OpenRoot for Confined File Operations",
		"",
		"Go's standard os.OpenRoot confines file operations to a directory tree at the operating system level, replacing fragile symlink checks across macOS, Linux, and Windows.",
		"",
		"- **Read when**: Writing or reading user-supplied relative paths inside a Go bundle.",
		"",
		"## What Changed",
		"- Go 1.25 added Rename, RemoveAll, and MkdirAll directly on os.Root handles.",
		"",
		"## Actionable Alternatives",
		"- Open a short-lived os.Root handle around the bundle directory and close it via defer.",
		"",
		"## Boundaries",
		"Requires Go 1.25 or newer; keep explicit temp-file creation helpers until Root.CreateTemp lands.",
		"",
		"## External Sources",
		"- `[T1]` [Traversal-resistant file APIs](https://go.dev/blog/osroot)",
	}, "\n")
	if issues := okf.ValidateCardQuality("insight", "external", goodMeta, goodBody); len(issues) > 0 {
		t.Fatalf("expected clean external insight to pass, got %v", issues)
	}
}
