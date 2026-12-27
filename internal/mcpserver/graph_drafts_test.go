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
	"strings"
	"testing"
	"time"

	"github.com/danicat/mcp-app-kit/jobs"
	"github.com/modelcontextprotocol/go-sdk/mcp"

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

	// Graveyard card with default OriginalLayer fallback and explicit RetiredReason.
	if err := okf.WriteDoc(okfDir, "graveyard/old-card.md", okf.CardMeta{
		Type:          "insight",
		Status:        "graveyard",
		RetiredReason: "merged into newer insight",
	}, "Retired."); err != nil {
		t.Fatalf("write graveyard: %v", err)
	}

	graph, err := buildMemoryGraph(okfDir, "")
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

	// Graveyard: 1 card with fallback title and default OriginalLayer="insights".
	if len(graph.Graveyard) != 1 || graph.Graveyard[0].Title != "old-card" || graph.Graveyard[0].OriginalLayer != "insights" || graph.Graveyard[0].RetiredReason != "merged into newer insight" {
		t.Errorf("Graveyard = %+v", graph.Graveyard)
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
		in       OpenDreamsInput
		wantTab  string
		wantTerr string
		wantMsg  string
	}{
		{OpenDreamsInput{Tab: "memory"}, "insights", "", "Opened Dreams (insights tab)."},
		{OpenDreamsInput{Card: "episodes/20261201_a.md"}, "episodes", "", "Opened Dreams on card episodes/20261201_a.md."},
		{OpenDreamsInput{Card: "atlas/dreams.md"}, "atlas", "", "Opened Dreams on card atlas/dreams.md."},
		{OpenDreamsInput{Territory: "dream"}, "insights", "dreams", "Opened Dreams filtered to territory dreams."},
		{OpenDreamsInput{Territory: "---"}, "insights", "", "Opened Dreams (insights tab)."},
		{OpenDreamsInput{Tab: "skills"}, "insights", "", "Opened Dreams (insights tab)."},
	}
	for _, tc := range cases {
		res, out, err := srv.handleOpenDreams(context.Background(), nil, tc.in)
		if err != nil || out.Tab != tc.wantTab || out.Territory != tc.wantTerr {
			t.Errorf("handleOpenDreams(%+v) = (%+v, %v), want tab=%q territory=%q", tc.in, out, err, tc.wantTab, tc.wantTerr)
		}
		if res == nil || len(res.Content) == 0 {
			t.Errorf("handleOpenDreams(%+v) missing content", tc.in)
			continue
		}
		if txt, ok := res.Content[0].(*mcp.TextContent); !ok || txt.Text != tc.wantMsg {
			t.Errorf("handleOpenDreams(%+v) content = %+v, want %q", tc.in, res.Content[0], tc.wantMsg)
		}
	}

	// Required-field validations on handlers must state both what failed and the expected format.
	if _, _, err := srv.handleReadCard(context.Background(), nil, ReadCardInput{}); err == nil || !strings.Contains(err.Error(), "insights/<slug>.md") {
		t.Errorf("handleReadCard(empty) err = %v, want expected rel_path format hint", err)
	}
	if _, _, err := srv.handleReviveCard(context.Background(), nil, ReviveCardInput{}); err == nil || !strings.Contains(err.Error(), ".md suffix") {
		t.Errorf("handleReviveCard(empty) err = %v, want expected slug format hint", err)
	}
	if _, _, err := srv.handleDeleteCard(context.Background(), nil, DeleteCardInput{}); err == nil || !strings.Contains(err.Error(), "insights/<slug>.md") {
		t.Errorf("handleDeleteCard(empty) err = %v, want expected rel_path format hint", err)
	}
	if _, _, err := srv.handleDeleteAll(context.Background(), nil, DeleteAllInput{}); err == nil || !strings.Contains(err.Error(), "graveyard") {
		t.Errorf("handleDeleteAll(empty) err = %v, want allowed kind values", err)
	}
	if _, _, err := srv.handleDigDeeper(context.Background(), nil, DigDeeperInput{}); err == nil || !strings.Contains(err.Error(), "insights/<slug>.md") {
		t.Errorf("handleDigDeeper(empty) err = %v, want expected rel_path format hint", err)
	}

	// Job status & cancel error paths include actionable job_id guidance.
	contentText := func(res *mcp.CallToolResult) string {
		if res == nil {
			return ""
		}
		var b strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String()
	}
	if res, _, _ := srv.handleJobStatus(context.Background(), nil, JobIDInput{}); res == nil || !res.IsError || !strings.Contains(contentText(res), "dreams_routine") {
		t.Errorf("handleJobStatus(empty) expected actionable IsError result, got %q", contentText(res))
	}
	if res, _, _ := srv.handleJobStatus(context.Background(), nil, JobIDInput{ID: "missing"}); res == nil || !res.IsError || !strings.Contains(contentText(res), "dreams_routine") {
		t.Errorf("handleJobStatus(missing) expected actionable IsError result, got %q", contentText(res))
	}
	if res, _, _ := srv.handleCancelJob(context.Background(), nil, JobIDInput{}); res == nil || !res.IsError || !strings.Contains(contentText(res), "dreams_routine") {
		t.Errorf("handleCancelJob(empty) expected actionable IsError result, got %q", contentText(res))
	}
	if res, _, _ := srv.handleCancelJob(context.Background(), nil, JobIDInput{ID: "missing"}); res == nil || !res.IsError {
		t.Error("handleCancelJob(missing) expected IsError result")
	}

	// handleSetSchedule rejects out-of-range hour and minute with expected 24h HH:MM bounds.
	badHour := 24
	if _, _, err := srv.handleSetSchedule(context.Background(), nil, SetScheduleInput{Enabled: true, Hour: &badHour}); err == nil || !strings.Contains(err.Error(), "0-23") {
		t.Errorf("handleSetSchedule(hour=24) err = %v, want 0-23 range hint", err)
	}
	badMin := 60
	if _, _, err := srv.handleSetSchedule(context.Background(), nil, SetScheduleInput{Enabled: true, Minute: &badMin}); err == nil || !strings.Contains(err.Error(), "0-59") {
		t.Errorf("handleSetSchedule(minute=60) err = %v, want 0-59 range hint", err)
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
