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

package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danicat/mcp-app-kit/jobs"

	"github.com/danicat/dreams/internal/engine"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/store"
)

func TestBuildMemoryGraph(t *testing.T) {
	okfDir := t.TempDir()
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	// Active atlas project + archived atlas project (must be skipped) + untitled project (falls back to slug).
	if err := okf.WriteDoc(okfDir, "atlas/dreams.md", okf.CardMeta{
		Type:        "territory",
		Title:       "Dreams Engine",
		Description: "Memory consolidation.",
		Status:      "active",
		ADRTitles:   []string{"ADR-1", "ADR-2"},
	}, "# Dreams"); err != nil {
		t.Fatalf("write atlas/dreams: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "atlas/untitled-repo.md", okf.CardMeta{
		Type:   "territory",
		Status: "active",
	}, "No title."); err != nil {
		t.Fatalf("write atlas/untitled: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "atlas/retired-repo.md", okf.CardMeta{
		Type:   "territory",
		Title:  "Retired",
		Status: "archived",
	}, "Archived."); err != nil {
		t.Fatalf("write atlas/retired: %v", err)
	}

	// Episodes with duplicate/alias territories ("dream" -> "dreams") and default salience.
	if err := okf.WriteDoc(okfDir, "episodes/20261201_ep1.md", okf.CardMeta{
		Type:        "episode",
		Title:       "First Ep",
		Status:      "active",
		Territories: []string{"dream", "dreams"},
	}, "Ep1"); err != nil {
		t.Fatalf("write ep1: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "episodes/20261202_ep2.md", okf.CardMeta{
		Type:        "episode",
		Status:      "active",
		Salience:    "landmark",
		Territories: []string{"dreams"},
	}, "Ep2"); err != nil {
		t.Fatalf("write ep2: %v", err)
	}

	// Insights: promotion-ready internal (with draft), promotion-ready internal (without draft -> auto GraphSkill),
	// and external insight without explicit origin/proof_tier (defaults to external + T2).
	if err := okf.WriteDoc(okfDir, "insights/promo-drafted.md", okf.CardMeta{
		Type:        "insight",
		Title:       "Drafted Insight",
		Description: "Has saved draft.",
		Status:      "active",
		Score:       120,
		Territories: []string{"dreams"},
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: "20261201_ep1", Date: "2026-12-01", Evidence: "direct", Territory: "dreams"},
		},
		Sources: []string{"../episodes/20261201_ep1.md", "../episodes/20261202_ep2.md"},
	}, "Drafted"); err != nil {
		t.Fatalf("write promo-drafted: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "insights/promo-undrafted.md", okf.CardMeta{
		Type:        "insight",
		Title:       "Undrafted Insight",
		Description: "Eligible without draft.",
		Status:      "active",
		Score:       105,
		Territories: []string{"dreams"},
	}, "Undrafted"); err != nil {
		t.Fatalf("write promo-undrafted: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "insights/ext-beacon.md", okf.CardMeta{
		Type:        "insight",
		Description: "External research.",
		Status:      "active",
		ExternalSources: []okf.ExternalSource{
			{URL: "https://example.com/doc", Title: "Doc"},
		},
	}, "External"); err != nil {
		t.Fatalf("write ext-beacon: %v", err)
	}

	// Saved skill draft linked to promo-drafted + promoted draft.
	if err := saveSkillDraft(okfDir, SkillDraft{
		Slug:          "promo-drafted",
		SchemaSlug:    "promo-drafted",
		SkillName:     "drafted-skill",
		Summary:       "Draft skill.",
		SkillMarkdown: "# Skill",
		Status:        "draft",
		UpdatedAt:     "2026-12-10T00:00:00Z",
	}); err != nil {
		t.Fatalf("saveSkillDraft: %v", err)
	}
	if err := saveSkillDraft(okfDir, SkillDraft{
		Slug:          "graduated-one",
		SkillName:     "graduated-skill",
		Summary:       "Promoted.",
		SkillMarkdown: "# Skill",
		Status:        "promoted",
		UpdatedAt:     "2026-12-11T00:00:00Z",
	}); err != nil {
		t.Fatalf("saveSkillDraft promoted: %v", err)
	}

	// Graveyard card with default OriginalLayer fallback and explicit RetiredReason.
	if err := okf.WriteDoc(okfDir, "graveyard/old-card.md", okf.CardMeta{
		Type:          "insight",
		Status:        "graveyard",
		RetiredReason: "decayed to zero",
	}, "Retired."); err != nil {
		t.Fatalf("write graveyard: %v", err)
	}

	graph, err := buildMemoryGraph(okfDir)
	if err != nil {
		t.Fatalf("buildMemoryGraph: %v", err)
	}

	// Projects: 2 active (archived filtered out); dreams has ADRCount=2, EpisodeCount=2.
	if len(graph.Projects) != 2 {
		t.Fatalf("Projects len = %d, want 2: %+v", len(graph.Projects), graph.Projects)
	}
	if graph.Projects[0].Slug != "dreams" || graph.Projects[0].ADRCount != 2 || graph.Projects[0].EpisodeCount != 2 {
		t.Errorf("Projects[0] = %+v", graph.Projects[0])
	}
	if graph.Projects[1].Slug != "untitled-repo" || graph.Projects[1].Title != "untitled-repo" {
		t.Errorf("Projects[1] fallback title = %+v", graph.Projects[1])
	}

	// Episodes: 2, first deduplicates territory ["dreams"] and defaults salience to "notable"; second uses slug fallback title & "landmark".
	if len(graph.Episodes) != 2 {
		t.Fatalf("Episodes len = %d, want 2", len(graph.Episodes))
	}
	if graph.Episodes[0].Salience != "notable" || len(graph.Episodes[0].Territories) != 1 || graph.Episodes[0].Territories[0] != "dreams" || graph.Episodes[0].Date != "2026-12-01" {
		t.Errorf("Episodes[0] = %+v", graph.Episodes[0])
	}
	if graph.Episodes[1].Title != "20261202_ep2" || graph.Episodes[1].Salience != "landmark" {
		t.Errorf("Episodes[1] = %+v", graph.Episodes[1])
	}

	// Insights: 3; ext-beacon defaults origin="external", proof_tier="T2", title=slug; promo-drafted deduplicates 2 episode IDs.
	if len(graph.Insights) != 3 {
		t.Fatalf("Insights len = %d, want 3", len(graph.Insights))
	}
	bySlug := make(map[string]GraphInsight)
	for _, ins := range graph.Insights {
		bySlug[ins.Slug] = ins
	}
	if ext := bySlug["ext-beacon"]; ext.Origin != "external" || ext.ProofTier != "T2" || ext.Title != "ext-beacon" {
		t.Errorf("ext-beacon = %+v", ext)
	}
	if drafted := bySlug["promo-drafted"]; !drafted.PromotionEligible || drafted.Origin != "internal" || len(drafted.EpisodeIDs) != 2 {
		t.Errorf("promo-drafted = %+v", drafted)
	}

	// Skills: 3 (graduated-one IsDraft=false, promo-drafted IsDraft=true, promo-undrafted synthetic IsDraft=false).
	if len(graph.Skills) != 3 {
		t.Fatalf("Skills len = %d, want 3: %+v", len(graph.Skills), graph.Skills)
	}
	skillBySlug := make(map[string]GraphSkill)
	for _, sk := range graph.Skills {
		skillBySlug[sk.Slug] = sk
	}
	if !skillBySlug["promo-drafted"].IsDraft || skillBySlug["graduated-one"].IsDraft || skillBySlug["promo-undrafted"].IsDraft {
		t.Errorf("unexpected skill IsDraft flags: %+v", skillBySlug)
	}

	// Graveyard: 1 card with fallback title and default OriginalLayer="insights".
	if len(graph.Graveyard) != 1 || graph.Graveyard[0].Title != "old-card" || graph.Graveyard[0].OriginalLayer != "insights" || graph.Graveyard[0].RetiredReason != "decayed to zero" {
		t.Errorf("Graveyard = %+v", graph.Graveyard)
	}
}

func TestSkillDraftsSecurityAndLifecycle(t *testing.T) {
	okfDir := t.TempDir()
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	// Empty dir returns empty slice without error.
	empty, err := listSkillDrafts(okfDir)
	if err != nil || len(empty) != 0 {
		t.Fatalf("listSkillDrafts(empty) = (%v, %v)", empty, err)
	}

	// Security: validateSlugInput rejects traversal, separators, null bytes, empty, and punctuation-only slugs.
	for _, bad := range []string{"", "   ", "bad\x00slug", "a/b", `a\b`, "../escape", "!!!"} {
		if _, err := validateSlugInput(bad); err == nil {
			t.Errorf("validateSlugInput(%q) expected error", bad)
		}
		if err := saveSkillDraft(okfDir, SkillDraft{Slug: bad}); err == nil {
			t.Errorf("saveSkillDraft(%q) expected error", bad)
		}
		if _, err := discardSkillDraft(okfDir, bad); err == nil {
			t.Errorf("discardSkillDraft(%q) expected error", bad)
		}
		if _, err := markSkillPromoted(okfDir, bad, ""); err == nil {
			t.Errorf("markSkillPromoted(%q) expected error", bad)
		}
	}

	// Save source insight + two drafts with tie-breaking UpdatedAt.
	if err := okf.WriteDoc(okfDir, "insights/alpha.md", okf.CardMeta{
		Type:        "insight",
		Title:       "Alpha",
		Description: "Alpha insight.",
		Status:      "active",
		Score:       110,
	}, "Alpha body."); err != nil {
		t.Fatalf("write insights/alpha.md: %v", err)
	}
	if err := saveSkillDraft(okfDir, SkillDraft{
		Slug:          "beta",
		SkillName:     "beta-skill",
		SkillMarkdown: "# Beta",
		UpdatedAt:     "2026-12-10T00:00:00Z",
	}); err != nil {
		t.Fatalf("save beta: %v", err)
	}
	if err := saveSkillDraft(okfDir, SkillDraft{
		Slug:          "alpha",
		SkillName:     "alpha-skill",
		SkillMarkdown: "# Alpha",
		UpdatedAt:     "2026-12-10T00:00:00Z",
	}); err != nil {
		t.Fatalf("save alpha: %v", err)
	}
	// Noise files (subdir, non-json, corrupt json, minimal json with empty fields) must be handled cleanly.
	draftsDir := filepath.Join(okfDir, skillDraftsDir)
	_ = os.MkdirAll(filepath.Join(draftsDir, "nested.json"), 0o700)
	_ = os.WriteFile(filepath.Join(draftsDir, "README.txt"), []byte("ignore"), 0o600)
	_ = os.WriteFile(filepath.Join(draftsDir, "corrupt.json"), []byte("{not json"), 0o600)
	_ = os.WriteFile(filepath.Join(draftsDir, "minimal.json"), []byte(`{"updated_at":"2026-12-12T00:00:00Z"}`), 0o600)

	listed, err := listSkillDrafts(okfDir)
	if err != nil || len(listed) != 3 {
		t.Fatalf("listSkillDrafts = (%d, %v), want 3", len(listed), err)
	}
	// Order: minimal (2026-12-12), alpha (2026-12-10, slug asc), beta (2026-12-10).
	if listed[0].Slug != "minimal" || listed[0].SchemaSlug != "minimal" || listed[0].Status != "draft" {
		t.Errorf("listed[0] defaults = %+v", listed[0])
	}
	if listed[1].Slug != "alpha" || listed[2].Slug != "beta" {
		t.Errorf("tie-break order = [%s, %s], want [alpha, beta]", listed[1].Slug, listed[2].Slug)
	}

	// Promote alpha: updates draft record AND stamps source insight's promotion.graduated_as.
	promoted, err := markSkillPromoted(okfDir, "alpha", "  ~/.agents/skills/alpha-skill/SKILL.md  ")
	if err != nil {
		t.Fatalf("markSkillPromoted(alpha): %v", err)
	}
	if promoted.Status != "promoted" || promoted.PromotedAt == "" || promoted.InstalledPath != "~/.agents/skills/alpha-skill/SKILL.md" {
		t.Errorf("promoted draft = %+v", promoted)
	}
	meta, _, err := okf.ReadDoc(filepath.Join(okfDir, "insights", "alpha.md"))
	if err != nil || meta.Promotion == nil || meta.Promotion.GraduatedAs != "alpha-skill" || meta.Promotion.NotedAt == "" {
		t.Errorf("source insight promotion stamp = (%+v, %v)", meta.Promotion, err)
	}
	if _, err := markSkillPromoted(okfDir, "missing-slug", ""); err == nil {
		t.Error("markSkillPromoted(missing-slug) expected error")
	}

	// Discard existing returns true; discarding again returns false.
	ok1, err := discardSkillDraft(okfDir, "beta")
	if err != nil || !ok1 {
		t.Errorf("discardSkillDraft(beta) = (%v, %v), want (true, nil)", ok1, err)
	}
	ok2, err := discardSkillDraft(okfDir, "beta")
	if err != nil || ok2 {
		t.Errorf("discardSkillDraft(beta again) = (%v, %v), want (false, nil)", ok2, err)
	}
}

func TestServerHandlersInputValidationAndHelpers(t *testing.T) {
	okfDir := t.TempDir()
	dataDir := t.TempDir()
	srv, err := New(Config{
		OKFDir:   okfDir,
		BrainDir: t.TempDir(),
		DataDir:  dataDir,
		AppHTML:  "<html><body>ok</body></html>",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()

	// handleOpenDreams tab routing and message selection.
	cases := []struct {
		in      OpenDreamsInput
		wantTab string
		wantMsg string
	}{
		{OpenDreamsInput{Tab: "memory"}, "insights", "Opened Dreams (insights tab)."},
		{OpenDreamsInput{Card: "episodes/20261201_a.md"}, "episodes", "Opened Dreams on card episodes/20261201_a.md."},
		{OpenDreamsInput{Card: "atlas/dreams.md"}, "atlas", "Opened Dreams on card atlas/dreams.md."},
		{OpenDreamsInput{Territory: "dreams"}, "insights", "Opened Dreams filtered to territory dreams."},
		{OpenDreamsInput{Tab: "skills"}, "skills", "Opened Dreams (skills tab)."},
	}
	for _, tc := range cases {
		res, out, err := srv.handleOpenDreams(context.Background(), nil, tc.in)
		if err != nil || out.Tab != tc.wantTab {
			t.Errorf("handleOpenDreams(%+v) = (%+v, %v), want tab=%q", tc.in, out, err, tc.wantTab)
		}
		if res == nil || len(res.Content) == 0 {
			t.Errorf("handleOpenDreams(%+v) missing content", tc.in)
		}
	}

	// Required-field validations on handlers.
	if _, _, err := srv.handleReadCard(context.Background(), nil, ReadCardInput{}); err == nil {
		t.Error("handleReadCard(empty) expected error")
	}
	if _, _, err := srv.handleReviveCard(context.Background(), nil, ReviveCardInput{}); err == nil {
		t.Error("handleReviveCard(empty) expected error")
	}
	if _, _, err := srv.handleDeleteCard(context.Background(), nil, DeleteCardInput{}); err == nil {
		t.Error("handleDeleteCard(empty) expected error")
	}
	if _, _, err := srv.handleDeleteAll(context.Background(), nil, DeleteAllInput{}); err == nil {
		t.Error("handleDeleteAll(empty) expected error")
	}
	if _, _, err := srv.handleDigDeeper(context.Background(), nil, DigDeeperInput{}); err == nil {
		t.Error("handleDigDeeper(empty) expected error")
	}

	// Job status & cancel error paths.
	if res, _, _ := srv.handleJobStatus(context.Background(), nil, JobIDInput{}); res == nil || !res.IsError {
		t.Error("handleJobStatus(empty) expected IsError result")
	}
	if res, _, _ := srv.handleJobStatus(context.Background(), nil, JobIDInput{ID: "missing"}); res == nil || !res.IsError {
		t.Error("handleJobStatus(missing) expected IsError result")
	}
	if res, _, _ := srv.handleCancelJob(context.Background(), nil, JobIDInput{}); res == nil || !res.IsError {
		t.Error("handleCancelJob(empty) expected IsError result")
	}
	if res, _, _ := srv.handleCancelJob(context.Background(), nil, JobIDInput{ID: "missing"}); res == nil || !res.IsError {
		t.Error("handleCancelJob(missing) expected IsError result")
	}

	// handleSetSchedule rejects out-of-range hour and minute.
	badHour := 24
	if _, _, err := srv.handleSetSchedule(context.Background(), nil, SetScheduleInput{Enabled: true, Hour: &badHour}); err == nil {
		t.Error("handleSetSchedule(hour=24) expected error")
	}
	badMin := 60
	if _, _, err := srv.handleSetSchedule(context.Background(), nil, SetScheduleInput{Enabled: true, Minute: &badMin}); err == nil {
		t.Error("handleSetSchedule(minute=60) expected error")
	}

	// snapshotToRunState maps all job states, metadata, result_path fallback, and log formatting.
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	fin := now.Add(5 * time.Second)
	rs := snapshotToRunState(jobs.Snapshot{
		ID:         "job-1",
		Kind:       "dig_deeper",
		State:      jobs.StateSucceeded,
		StartedAt:  now,
		FinishedAt: &fin,
		Meta:       map[string]any{"current": int64(2), "total": float64(5), "message": "Done"},
		Result:     map[string]any{"result_path": "insights/new.md"},
		Logs:       []jobs.LogEntry{{Timestamp: now, Message: "step ok"}},
	})
	if rs.Status != "completed" || rs.Step != "dig_deeper" || rs.Current != 2 || rs.Total != 5 || rs.ResultPath != "insights/new.md" || len(rs.Logs) != 1 || !strings.Contains(rs.Logs[0], "step ok") {
		t.Errorf("snapshotToRunState(succeeded) = %+v", rs)
	}
	if st := snapshotToRunState(jobs.Snapshot{State: jobs.StateFailed}).Status; st != "failed" {
		t.Errorf("failed status = %q", st)
	}
	if st := snapshotToRunState(jobs.Snapshot{State: jobs.StateCancelled}).Status; st != "cancelled" {
		t.Errorf("cancelled status = %q", st)
	}

	// resolveLastRunFreshness selects the newest timestamp across disk run state and pipeline steps.
	if err := engine.SaveRunState(okfDir, engine.RunState{
		Step:       "map",
		Status:     "completed",
		FinishedAt: "2026-12-19T03:00:00Z",
		Message:    "old run",
	}); err != nil {
		t.Fatalf("SaveRunState: %v", err)
	}
	at, status, step, summary := srv.resolveLastRunFreshness()
	if at != "2026-12-19T03:00:00Z" || status != "completed" || step != "map" || summary != "old run" {
		t.Errorf("resolveLastRunFreshness = (%q, %q, %q, %q)", at, status, step, summary)
	}
}
