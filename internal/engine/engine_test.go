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
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/store"
)

type fakeLLM struct {
	mu           sync.Mutex
	jsonCalls    []llm.JSONRequest
	drCalls      []llm.DeepResearchRequest
	onJSON       func(req llm.JSONRequest) (llm.JSONResponse, error)
	onDeepRes    func(req llm.DeepResearchRequest) (llm.DeepResearchResponse, error)
}

func (f *fakeLLM) GenerateJSON(_ context.Context, req llm.JSONRequest) (llm.JSONResponse, error) {
	f.mu.Lock()
	f.jsonCalls = append(f.jsonCalls, req)
	fn := f.onJSON
	f.mu.Unlock()
	if fn != nil {
		return fn(req)
	}
	return llm.JSONResponse{Data: map[string]any{}}, nil
}

func (f *fakeLLM) DeepResearch(_ context.Context, req llm.DeepResearchRequest) (llm.DeepResearchResponse, error) {
	f.mu.Lock()
	f.drCalls = append(f.drCalls, req)
	fn := f.onDeepRes
	f.mu.Unlock()
	if fn != nil {
		return fn(req)
	}
	return llm.DeepResearchResponse{ID: "dr-1", Report: "report"}, nil
}

func (f *fakeLLM) ListModels(_ context.Context, _ string) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "fake-model-alpha", DisplayName: "Fake Model Alpha"}}, nil
}

func (f *fakeLLM) CheckAuth(_ context.Context) llm.AuthStatus {
	return llm.AuthStatus{Configured: true, Backend: "gemini_api", Source: "fake"}
}

func writeQualifyingTranscript(t *testing.T, brainDir, sessionID, ts string) string {
	t.Helper()
	logDir := filepath.Join(brainDir, sessionID, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		t.Fatalf("mkdir logDir: %v", err)
	}
	path := filepath.Join(logDir, "transcript_full.jsonl")
	var lines []string
	// Step 0: substantial root human prompt (>400 chars total across user turns).
	userMsg := strings.Repeat("Investigate non-obvious API trap and fix the test suite in our Go service. ", 8)
	lines = append(lines, mustJSON(t, map[string]any{
		"step_index": 0,
		"timestamp":  ts,
		"source":     "USER_EXPLICIT",
		"type":       "USER_INPUT",
		"content":    userMsg,
	}))
	for i := 1; i <= 14; i++ {
		lines = append(lines, mustJSON(t, map[string]any{
			"step_index": i,
			"timestamp":  ts,
			"type":       "TOOL_CALL",
			"tool_name":  "run_command",
			"status":     "ERROR",
			"content":    fmt.Sprintf("step %d concrete failure output", i),
		}))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	return path
}

func schemaHasProp(schema map[string]any, key string) bool {
	props, _ := schema["properties"].(map[string]any)
	_, ok := props[key]
	return ok
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return string(b)
}

func isolateEngineEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, k := range []string{
		"PLUGIN_DATA",
		"PLUGIN_ROOT",
		"DREAM_OKF_DIR",
		"DREAM_BRAIN_DIR",
		"DREAM_PROJECTS_DIR",
		"DREAM_MODEL",
		"DREAM_NAP_MODEL",
		"DREAM_DEEP_RESEARCH_AGENT",
		"DREAM_DISABLE_TELEMETRY",
		"GOOGLE_APPLICATION_CREDENTIALS",
		"GEMINI_API_KEY",
		"GOOGLE_API_KEY",
		"GOOGLE_GENAI_USE_ENTERPRISE",
		"GOOGLE_GENAI_USE_VERTEXAI",
		"GOOGLE_CLOUD_PROJECT",
		"GOOGLE_CLOUD_LOCATION",
	} {
		t.Setenv(k, "")
	}
}

func TestDiamond1EndToEndWithPromotionNote(t *testing.T) {
	isolateEngineEnv(t)
	tmp := t.TempDir()
	okfDir := filepath.Join(tmp, "okf")
	brainDir := filepath.Join(tmp, "brain")

	writeQualifyingTranscript(t, brainDir, "sessaaaa1111", "2026-12-07T10:00:00Z")
	writeQualifyingTranscript(t, brainDir, "sessbbbb2222", "2026-12-07T11:00:00Z")

	// Seed two prior episodes on earlier days so schema reaches >=100 pts (35 + 34+35=69 + 68+60=128).
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	for _, epSeed := range []struct {
		id   string
		terr string
	}{
		{"20261205_sess0000_s0-14", "alpha"},
		{"20261206_sess0001_s0-14", "beta"},
	} {
		if err := okf.WriteDoc(okfDir, "episodes/"+epSeed.id+".md", okf.CardMeta{
			Type:        "episode",
			Title:       "Prior cross-repo trap",
			Description: "Prior episode hitting the same trap in " + epSeed.terr + ".",
			Status:      "active",
			Evidence:    "direct",
			Salience:    "landmark",
			Territories: []string{epSeed.terr},
		}, "# Prior\n\n## Decisions\n### Keep atomic lock\n- **Decision**: Use flock."); err != nil {
			t.Fatalf("write prior ep %s: %v", epSeed.id, err)
		}
	}

	fake := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			switch {
			case schemaHasProp(req.Schema, "approved"):
				return llm.JSONResponse{Data: map[string]any{
					"approved": true, "reason": "High-signal plain-English draft.", "cuts": []any{},
					"title": "", "description": "", "when_to_read": "", "summary": "",
				}}, nil
			case schemaHasProp(req.Schema, "episodes"):
				terr := "alpha"
				if strings.Contains(req.Prompt, "sessbbbb") {
					terr = "beta"
				}
				return llm.JSONResponse{Data: map[string]any{
					"skip_reason": "",
					"episodes": []any{
						map[string]any{
							"title":       "Fixed " + terr + " protocol trap",
							"description": "Resolved non-obvious protocol boundary in " + terr + ".",
							"evidence":    "direct",
							"salience":    "landmark",
							"territories": []any{terr},
							"motifs":      []any{"protocol-trap"},
							"goal":        "Fix protocol trap in " + terr,
							"obstacles":   []any{"[Step 1] Silent failure"},
							"resolution":  []any{"[Step 2] Added explicit guard"},
							"quotes":      []any{},
							"breakthroughs": []any{},
							"decisions": []any{
								map[string]any{
									"title":     "Guard protocol boundary",
									"context":   "Seen in " + terr,
									"decision":  "Enforce strict framing",
									"rationale": "Prevents silent truncation",
								},
							},
						},
					},
				}}, nil
			case schemaHasProp(req.Schema, "decisions"):
				return llm.JSONResponse{Data: map[string]any{
					"title":             "Project Guide",
					"status":            "active",
					"description":       "Core engineering invariants for this repo.",
					"when_to_read":      "Modifying protocol framing or tests.",
					"workspace_markers": []any{},
					"decisions": []any{
						map[string]any{
							"title":       "Enforce strict framing",
							"rule":        "Always validate frame headers before decoding.",
							"trap":        "Skipping validation causes silent truncation.",
							"scope":       "internal/protocol",
							"evidence":    "direct",
							"episode_ids": []any{"20261205_sess0000_s0-14"},
						},
					},
				}}, nil
			case schemaHasProp(req.Schema, "patterns"):
				return llm.JSONResponse{Data: map[string]any{
					"patterns": []any{
						map[string]any{
							"slug":         "strict-frame-guard",
							"title":        "Strict Frame Guard",
							"when_to_read": "Implementing binary or JSONL framing across services.",
							"description":  "Undocumented framing truncation trap across alpha and beta.",
							"summary":      "Both alpha and beta hit silent framing truncation.",
							"traps":        []any{"Unchecked frame length -> silent truncation"},
							"playbook":     []any{"Validate frame header length before parsing"},
							"boundaries":   "Applies to custom transport framing.",
							"tags":         []any{"protocol", "framing"},
							"receipts": []any{
								map[string]any{"episode_id": "20261205_sess0000_s0-14", "territory": "alpha", "evidence": "direct", "disconfirmed": false, "takeaway": "Hit in alpha"},
								map[string]any{"episode_id": "20261206_sess0001_s0-14", "territory": "beta", "evidence": "direct", "disconfirmed": false, "takeaway": "Hit in beta"},
								map[string]any{"episode_id": "20261207_sessaaaa_s0-14", "territory": "alpha", "evidence": "direct", "disconfirmed": false, "takeaway": "Confirmed in alpha"},
								map[string]any{"episode_id": "20261207_sessbbbb_s0-14", "territory": "beta", "evidence": "direct", "disconfirmed": false, "takeaway": "Confirmed in beta"},
							},
							"promotion": map[string]any{
								"eligible":                 true,
								"covered_by_builtin_skill": false,
								"title":                    "Add framing validator workflow",
								"target_type":              "new_skill",
								"target_location":          "skill:frame-guard",
								"rationale":                "Repeated across alpha and beta.",
								"proposed_change":          "Provide reusable validator script.",
								"feasibility_check":        "Self-contained CLI check.",
							},
						},
					},
					"disconfirmations": []any{},
				}}, nil
			default:
				return llm.JSONResponse{Data: map[string]any{}}, nil
			}
		},
	}

	eng, err := New(Config{
		OKFDir:   okfDir,
		BrainDir: brainDir,
		LLM:      fake,
	})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	var events []ProgressEvent
	rep, err := eng.Run(context.Background(), RunOpts{
		AsOf:                 "2026-12-07",
		NoResearch:           true,
		SkipTelemetryHarvest: true,
	}, func(ev ProgressEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("Run(): %v", err)
	}

	if len(rep.MappedEpisodes) != 2 {
		t.Fatalf("MappedEpisodes = %v, want 2", rep.MappedEpisodes)
	}
	if len(rep.SpatialUpdated) != 2 {
		t.Fatalf("SpatialUpdated = %v, want 2 (alpha, beta)", rep.SpatialUpdated)
	}
	if len(rep.SchemasUpserted) != 1 || rep.SchemasUpserted[0] != "strict-frame-guard" {
		t.Fatalf("SchemasUpserted = %v, want [strict-frame-guard]", rep.SchemasUpserted)
	}
	if len(events) == 0 {
		t.Fatalf("expected progress events")
	}

	// Verify schema card has score >= 100 and lightweight PromotionNote.
	meta, _, err := okf.ReadDoc(filepath.Join(okfDir, "insights", "strict-frame-guard.md"))
	if err != nil {
		t.Fatalf("ReadDoc schema: %v", err)
	}
	if meta.Score < 100 {
		t.Fatalf("schema score = %d, want >= 100", meta.Score)
	}
	if meta.Promotion == nil || meta.Promotion.TargetLocation != "skill:frame-guard" {
		t.Fatalf("expected PromotionNote on >=100pt schema, got %+v", meta.Promotion)
	}

	// Verify checkpoint cleared pending episodes and rendered manifest.json.
	st, err := LoadState(okfDir)
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}
	if len(st.PendingEpisodes) != 0 {
		t.Fatalf("expected pending episodes cleared after Diamond 1, got %v", st.PendingEpisodes)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "manifest.json")); err != nil {
		t.Fatalf("expected manifest.json to be rendered: %v", err)
	}

	// Verify Status() and ListCards() pass-throughs.
	status, err := eng.Status()
	if err != nil {
		t.Fatalf("Status(): %v", err)
	}
	if status.AtlasCount != 2 || status.InsightCount != 1 {
		t.Fatalf("Status counts = atlas:%d insight:%d, want 2, 1", status.AtlasCount, status.InsightCount)
	}
	cards, err := eng.ListCards("insights", "", 10)
	if err != nil || len(cards) != 1 {
		t.Fatalf("ListCards(insights) = %v, %v", cards, err)
	}
}

func TestDiamond2CollapsedTier1AndCappedTier2(t *testing.T) {
	isolateEngineEnv(t)
	tmp := t.TempDir()
	okfDir := filepath.Join(tmp, "okf")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "episodes/2026-12-07_sess1111_s0-14.md", okf.CardMeta{
		Type:        "episode",
		Title:       "Custom retry loop",
		Description: "Hand-rolled retry backoff in alpha.",
		Status:      "active",
		Evidence:    "direct",
		Territories: []string{"alpha"},
	}, "# Custom retry loop\n\n## Resolution\n- Built custom retry loop."); err != nil {
		t.Fatalf("write ep: %v", err)
	}

	var groundedCalls int
	fake := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			if schemaHasProp(req.Schema, "approved") {
				return llm.JSONResponse{Data: map[string]any{
					"approved": true, "reason": "Concise, grounded external insight.", "cuts": []any{},
					"title": "", "description": "", "when_to_read": "", "summary": "",
				}}, nil
			}
			if schemaHasProp(req.Schema, "leads") {
				return llm.JSONResponse{Data: map[string]any{
					"skip_reason": "",
					"leads": []any{
						map[string]any{
							"slug": "lead-deep-1", "title": "Deep Lead 1", "question": "Q1?",
							"angle": "upstream_alternative", "depth": "deep_research",
							"territories": []any{"alpha"}, "episode_ids": []any{"2026-12-07_sess1111_s0-14"}, "why_now": "W1",
						},
						map[string]any{
							"slug": "lead-deep-downgraded", "title": "Deep Lead 2 (downgraded to Tier 1)", "question": "Q2?",
							"angle": "assumption_challenge", "depth": "deep_research",
							"territories": []any{"alpha"}, "episode_ids": []any{"2026-12-07_sess1111_s0-14"}, "why_now": "W2",
						},
						map[string]any{
							"slug": "lead-unworthy", "title": "Unworthy Lead", "question": "Q3?",
							"angle": "blind_spot", "depth": "search",
							"territories": []any{"alpha"}, "episode_ids": []any{"2026-12-07_sess1111_s0-14"}, "why_now": "W3",
						},
					},
				}}, nil
			}
			if req.Grounded {
				groundedCalls++
			}
			if strings.Contains(req.Prompt, "Unworthy Lead") {
				return llm.JSONResponse{Data: map[string]any{
					"worthy": false, "skip_reason": "Already known locally.",
				}}, nil
			}
			return llm.JSONResponse{
				Data: map[string]any{
					"worthy":       true,
					"skip_reason":  "",
					"title":        "Upstream Retry Primitive",
					"description":  "Official SDK added built-in retry options.",
					"when_to_read": "Implementing retry policies in alpha.",
					"proof_tier":   "T1",
					"summary":      "Official SDK v1.80 now includes built-in jittered retry backoff, replacing custom hand-rolled retry loops.",
					"surprise":     []any{"Built-in jittered backoff ships directly in SDK v1.80 and honors server Retry-After headers automatically."},
					"alternatives": []any{"Configure HTTPRetryOptions on the client constructor instead of maintaining custom retry loops."},
					"boundaries":   "Requires SDK v1.80 or newer; keep local backoff only for older pinned runtimes.",
					"external_sources": []any{
						map[string]any{"title": "SDK Release Notes", "url": "https://pkg.go.dev/google.golang.org/genai", "tier": "T1"},
					},
				},
				Citations: []llm.Citation{{Title: "SDK Docs", URL: "https://pkg.go.dev/google.golang.org/genai"}},
			}, nil
		},
		onDeepRes: func(_ llm.DeepResearchRequest) (llm.DeepResearchResponse, error) {
			return llm.DeepResearchResponse{
				ID:        "dr-99",
				Report:    "Detailed multi-source report.",
				Citations: []llm.Citation{{Title: "Spec", URL: "https://spec.example.org/retry"}},
			}, nil
		},
	}

	eng, err := New(Config{OKFDir: okfDir, BrainDir: filepath.Join(tmp, "brain"), LLM: fake})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	rep, err := eng.Run(context.Background(), RunOpts{
		AsOf:                 "2026-12-07",
		ResearchOnly:         true,
		MaxDeepResearch:      1, // Cap at 1 so 2nd deep_research downgrades to Collapsed Tier 1
		SkipTelemetryHarvest: true,
	}, nil)
	if err != nil {
		t.Fatalf("Run(ResearchOnly): %v", err)
	}

	if rep.ResearchLeads != 3 {
		t.Fatalf("ResearchLeads = %d, want 3", rep.ResearchLeads)
	}
	if rep.DeepResearchUsed != 1 || len(fake.drCalls) != 1 {
		t.Fatalf("DeepResearchUsed = %d (calls=%d), want 1", rep.DeepResearchUsed, len(fake.drCalls))
	}
	if groundedCalls != 2 {
		t.Fatalf("expected 2 collapsed Tier 1 grounded calls (downgraded lead + search lead), got %d", groundedCalls)
	}
	if len(rep.DiscoveriesUpserted) != 2 {
		t.Fatalf("DiscoveriesUpserted = %v, want 2", rep.DiscoveriesUpserted)
	}
	if rep.ResearchSkipped != 1 {
		t.Fatalf("ResearchSkipped = %d, want 1", rep.ResearchSkipped)
	}
}

func TestDiamond2ZeroEmissionAndNapSkip(t *testing.T) {
	isolateEngineEnv(t)
	tmp := t.TempDir()
	okfDir := filepath.Join(tmp, "okf")
	brainDir := filepath.Join(tmp, "brain")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "episodes/2026-12-07_sess1111_s0-14.md", okf.CardMeta{
		Type: "episode", Title: "Routine chore", Description: "Routine.", Status: "active", Territories: []string{"alpha"},
	}, "# Routine"); err != nil {
		t.Fatalf("write ep: %v", err)
	}

	// 1. Zero-emission gate
	fakeZero := &fakeLLM{
		onJSON: func(_ llm.JSONRequest) (llm.JSONResponse, error) {
			return llm.JSONResponse{Data: map[string]any{
				"skip_reason": "Routine execution only.",
				"leads":       []any{},
			}}, nil
		},
	}
	eng, _ := New(Config{OKFDir: okfDir, BrainDir: brainDir, LLM: fakeZero})
	rep, err := eng.Run(context.Background(), RunOpts{AsOf: "2026-12-07", ResearchOnly: true, SkipTelemetryHarvest: true}, nil)
	if err != nil {
		t.Fatalf("Run(zero emission): %v", err)
	}
	if rep.ResearchLeads != 0 || len(rep.DiscoveriesUpserted) != 0 || len(fakeZero.drCalls) != 0 {
		t.Fatalf("expected zero emission, got %+v", rep)
	}

	// 2. --nap mode skips research and uses DefaultNapModel()
	writeQualifyingTranscript(t, brainDir, "sessnap00001", "2026-12-07T12:00:00Z")
	fakeNap := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			if schemaHasProp(req.Schema, "leads") {
				t.Errorf("Research Gate must not run in --nap mode")
			}
			if req.Model != llm.DefaultNapModel() {
				t.Errorf("expected nap model %q, got %q", llm.DefaultNapModel(), req.Model)
			}
			return llm.JSONResponse{Data: map[string]any{"skip_reason": "ok", "episodes": []any{}}}, nil
		},
	}
	engNap, _ := New(Config{OKFDir: okfDir, BrainDir: brainDir, LLM: fakeNap})
	_, err = engNap.Run(context.Background(), RunOpts{AsOf: "2026-12-07", Nap: true, SkipTelemetryHarvest: true}, nil)
	if err != nil {
		t.Fatalf("Run(Nap): %v", err)
	}
}

func TestPipelineWeekdayGating(t *testing.T) {
	isolateEngineEnv(t)
	tmp := t.TempDir()
	okfDir := filepath.Join(tmp, "okf")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "episodes/2026-12-06_sess1111_s0-14.md", okf.CardMeta{
		Type: "episode", Title: "Ep", Description: "Ep", Status: "active", Territories: []string{"alpha"},
	}, "# Ep"); err != nil {
		t.Fatalf("write ep: %v", err)
	}
	// Seed pending episode so Diamond 2 would normally run.
	if err := SaveState(okfDir, State{PendingEpisodes: []string{"2026-12-06_sess1111_s0-14"}}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	cfg := DefaultPipelineConfig()
	for i := range cfg.Steps {
		switch cfg.Steps[i].ID {
		case StepMap, StepSpatial, StepAssociative:
			cfg.Steps[i].Enabled = false
		case StepResearchGate, StepResearchSearch, StepResearchDeep, StepConsolidate:
			cfg.Steps[i].Enabled = true
			cfg.Steps[i].Days = []string{"Sun"}
		}
	}
	if err := SavePipelineConfig(okfDir, cfg); err != nil {
		t.Fatalf("SavePipelineConfig: %v", err)
	}

	researchCalls := 0
	fake := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			if schemaHasProp(req.Schema, "approved") {
				return llm.JSONResponse{Data: map[string]any{
					"approved": true, "reason": "Concise, grounded external insight.", "cuts": []any{},
					"title": "", "description": "", "when_to_read": "", "summary": "",
				}}, nil
			}
			if schemaHasProp(req.Schema, "leads") {
				researchCalls++
			}
			return llm.JSONResponse{Data: map[string]any{"skip_reason": "none", "leads": []any{}}}, nil
		},
	}
	eng, _ := New(Config{OKFDir: okfDir, BrainDir: filepath.Join(tmp, "brain"), LLM: fake})

	// 2026-12-07 is a Monday -> research must be skipped.
	if _, err := eng.Run(context.Background(), RunOpts{AsOf: "2026-12-07", SkipTelemetryHarvest: true}, nil); err != nil {
		t.Fatalf("Run(Monday): %v", err)
	}
	if researchCalls != 0 {
		t.Fatalf("expected 0 research calls on Monday, got %d", researchCalls)
	}

	// Re-seed pending episode and run on Sunday (2026-12-06) -> research must run.
	_ = SaveState(okfDir, State{PendingEpisodes: []string{"2026-12-06_sess1111_s0-14"}})
	if _, err := eng.Run(context.Background(), RunOpts{AsOf: "2026-12-06", SkipTelemetryHarvest: true}, nil); err != nil {
		t.Fatalf("Run(Sunday): %v", err)
	}
	if researchCalls != 1 {
		t.Fatalf("expected 1 research call on Sunday, got %d", researchCalls)
	}
}

func TestRunStepClearsStaleLastRunImmediately(t *testing.T) {
	isolateEngineEnv(t)
	tmp := t.TempDir()
	okfDir := filepath.Join(tmp, "okf")
	brainDir := filepath.Join(tmp, "brain")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	epID := "20261208_sess1_s0-10"
	if err := okf.WriteDoc(okfDir, "episodes/"+epID+".md", okf.CardMeta{
		Type: "episode", Title: "Ep", Description: "d", Status: "active", Territories: []string{"alpha"},
	}, "# Ep\n"); err != nil {
		t.Fatalf("write ep: %v", err)
	}
	if err := SaveState(okfDir, State{PendingEpisodes: []string{epID}}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	if err := UpdateStepLastRun(okfDir, StepSpatial, StepLastRun{
		At:         "2026-12-07T10:00:00Z",
		DurationMS: 178640,
		Status:     "error",
		Error:      "Error 429: TPM quota exhausted",
	}); err != nil {
		t.Fatalf("UpdateStepLastRun: %v", err)
	}

	sawClearedMidFlight := false
	fake := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			cfg, err := LoadPipelineConfig(okfDir)
			if err != nil {
				t.Errorf("LoadPipelineConfig mid-flight: %v", err)
			} else if st, ok := cfg.Step(StepSpatial); ok && st.LastRun == nil {
				sawClearedMidFlight = true
			}
			return llm.JSONResponse{Data: map[string]any{
				"title":             "Alpha",
				"status":            "active",
				"description":       "Alpha guide.",
				"when_to_read":      "Editing alpha.",
				"workspace_markers": []any{},
				"decisions":         []any{},
			}}, nil
		},
	}

	eng, err := New(Config{OKFDir: okfDir, BrainDir: brainDir, LLM: fake})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	if _, err := eng.RunStep(context.Background(), StepSpatial, StepOpts{AsOf: "2026-12-08", Territories: []string{"alpha"}}, nil); err != nil {
		t.Fatalf("RunStep(spatial): %v", err)
	}
	if !sawClearedMidFlight {
		t.Fatal("expected stale LastRun on StepSpatial to be cleared BEFORE step finished")
	}
}

func TestStepModelThinkingPrecedenceAndSpatialProgressLogs(t *testing.T) {
	isolateEngineEnv(t)
	tmp := t.TempDir()
	okfDir := filepath.Join(tmp, "okf")
	brainDir := filepath.Join(tmp, "brain")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	epID := "20261208_sess2_s0-10"
	if err := okf.WriteDoc(okfDir, "episodes/"+epID+".md", okf.CardMeta{
		Type: "episode", Title: "Ep", Description: "d", Status: "active", Territories: []string{"alpha"},
	}, "# Ep\n"); err != nil {
		t.Fatalf("write ep: %v", err)
	}
	if err := SaveState(okfDir, State{PendingEpisodes: []string{epID}}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	// Configure Stage Editor model & thinking_level on StepSpatial.
	pipeCfg := DefaultPipelineConfig()
	for i := range pipeCfg.Steps {
		if pipeCfg.Steps[i].ID == StepSpatial {
			pipeCfg.Steps[i].Model = "fake-model-beta"
			pipeCfg.Steps[i].ThinkingLevel = "low"
		}
	}
	if err := SavePipelineConfig(okfDir, pipeCfg); err != nil {
		t.Fatalf("SavePipelineConfig: %v", err)
	}

	var gotModel, gotThinking string
	fake := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			gotModel = req.Model
			gotThinking = req.ThinkingLevel
			return llm.JSONResponse{Data: map[string]any{
				"title":             "Alpha",
				"status":            "active",
				"description":       "Alpha guide.",
				"when_to_read":      "Editing alpha.",
				"workspace_markers": []any{},
				"decisions":         []any{},
			}}, nil
		},
	}

	eng, err := New(Config{OKFDir: okfDir, BrainDir: brainDir, LLM: fake})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}

	// 1. stepCfg.Model / stepCfg.ThinkingLevel must beat opts.DefaultModel / opts.DefaultThinkingLevel.
	var logs []string
	_, err = eng.RunStep(context.Background(), StepSpatial, StepOpts{
		AsOf:                 "2026-12-08",
		Territories:          []string{"alpha"},
		DefaultModel:         "fake-model-alpha",
		DefaultThinkingLevel: "high",
	}, func(ev ProgressEvent) {
		if ev.Message != "" {
			logs = append(logs, ev.Message)
		}
	})
	if err != nil {
		t.Fatalf("RunStep (default precedence): %v", err)
	}
	if gotModel != "fake-model-beta" || gotThinking != "low" {
		t.Fatalf("got (model=%q, thinking=%q), want (fake-model-beta, low)", gotModel, gotThinking)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "Consolidating 1 territories") || !strings.Contains(joined, "1/1 updated atlas/alpha.md") {
		t.Fatalf("expected per-territory progress logs, got:\n%s", joined)
	}

	// 2. Explicit opts.Model / opts.ThinkingLevel must still override stepCfg.
	_, err = eng.RunStep(context.Background(), StepSpatial, StepOpts{
		AsOf:                 "2026-12-08",
		Territories:          []string{"alpha"},
		Model:                "fake-model-fast",
		ThinkingLevel:        "xhigh",
		DefaultModel:         "fake-model-alpha",
		DefaultThinkingLevel: "high",
	}, nil)
	if err != nil {
		t.Fatalf("RunStep (explicit override): %v", err)
	}
	if gotModel != "fake-model-fast" || gotThinking != "xhigh" {
		t.Fatalf("explicit override got (model=%q, thinking=%q), want (fake-model-fast, xhigh)", gotModel, gotThinking)
	}
}

func TestConsolidateRunsWhenResearchSkipped(t *testing.T) {
	isolateEngineEnv(t)
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	eng, err := New(Config{
		OKFDir:   okfDir,
		BrainDir: brainDir,
		LLM:      &fakeLLM{},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var seenConsolidate bool
	_, err = eng.Run(context.Background(), RunOpts{
		AsOf:                 "2026-12-09",
		Nap:                  true,
		SkipTelemetryHarvest: true,
	}, func(ev ProgressEvent) {
		if ev.Step == StepConsolidate {
			seenConsolidate = true
		}
	})
	if err != nil {
		t.Fatalf("Run (nap): %v", err)
	}
	if !seenConsolidate {
		t.Fatalf("expected StepConsolidate progress event even when research is skipped")
	}
	cfg, err := LoadPipelineConfig(okfDir)
	if err != nil {
		t.Fatalf("LoadPipelineConfig: %v", err)
	}
	cons, ok := cfg.Step(StepConsolidate)
	if !ok || cons.LastRun == nil || cons.LastRun.Status != "ok" {
		t.Fatalf("expected StepConsolidate LastRun status=ok, got %+v", cons.LastRun)
	}
}

func TestCombineInsightsMergesAndArchivesOriginals(t *testing.T) {
	isolateEngineEnv(t)
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	// Seed one internal insight and one external insight.
	if err := okf.WriteDoc(okfDir, "insights/quota-backoff.md", okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "Retry 429 With Jitter",
		Description: "Back off across 60s TPM windows.",
		WhenToRead:  "Calling Gemini on Vertex PayGo.",
		Status:      "active",
		Score:       75,
		Territories: []string{"dreams"},
		Tags:        []string{"quota"},
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: "20261208_ep1", Date: "2026-12-08", Evidence: "direct", Territory: "dreams"},
		},
	}, "# Retry 429\n\nUse exponential backoff."); err != nil {
		t.Fatalf("write internal insight: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "insights/vertex-paygo-limits.md", okf.CardMeta{
		Type:        "insight",
		Origin:      "external",
		Title:       "Vertex PayGo Rate Limits",
		Description: "Official TPM quota behavior.",
		WhenToRead:  "Tuning Vertex AI concurrency.",
		Status:      "active",
		ProofTier:   "T1",
		Territories: []string{"speedgrapher"},
		Tags:        []string{"vertex"},
		ExternalSources: []okf.ExternalSource{
			{URL: "https://cloud.google.com/vertex-ai/docs/quotas", Title: "Vertex Quotas", Tier: "T1"},
		},
	}, "# Vertex PayGo\n\nOfficial docs."); err != nil {
		t.Fatalf("write external insight: %v", err)
	}

	fake := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			if schemaHasProp(req.Schema, "approved") {
				return llm.JSONResponse{Data: map[string]any{
					"approved": true, "reason": "Tight, actionable combined guide.", "cuts": []any{},
					"title": "", "description": "", "when_to_read": "", "summary": "",
				}}, nil
			}
			return llm.JSONResponse{
				Data: map[string]any{
					"slug":         "vertex-tpm-backoff-playbook",
					"title":        "Vertex PayGo TPM Backoff Playbook",
					"description":  "Cap workers and back off across 60s Vertex PayGo windows.",
					"when_to_read": "Configuring concurrency or retries for Vertex AI.",
					"summary":      "Combine worker caps with exponential backoff to avoid 429 failures.",
					"sections": []any{
						map[string]any{
							"heading": "Cap batch workers",
							"rule":    "Limit parallel Vertex AI workers to 2 by default.",
							"avoid":   "Four concurrent calls exhaust a 1-minute PayGo token window mid-batch.",
						},
						map[string]any{
							"heading": "Back off across 60s windows",
							"rule":    "Retry HTTP 429 with jittered delays from 10s to 65s.",
							"avoid":   "Failing on the first 429 wastes completed work and aborts the run.",
						},
					},
					"boundaries": "Applies to Vertex Standard PayGo endpoints.",
					"tags":         []any{"vertex", "backoff"},
				},
			}, nil
		},
	}
	eng, err := New(Config{OKFDir: okfDir, BrainDir: brainDir, LLM: fake})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	res, err := eng.CombineInsights(context.Background(), CombineInsightsOpts{
		RelPaths: []string{"insights/quota-backoff.md", "insights/vertex-paygo-limits.md"},
		Guidance: "Focus on practical retry timings",
	}, nil)
	if err != nil {
		t.Fatalf("CombineInsights: %v", err)
	}
	if res.RelPath != "insights/vertex-tpm-backoff-playbook.md" || len(res.ArchivedSlugs) != 2 {
		t.Fatalf("unexpected CombineInsights result: %+v", res)
	}
	mergedMeta, _, err := okf.ReadDoc(filepath.Join(okfDir, "insights", "vertex-tpm-backoff-playbook.md"))
	if err != nil {
		t.Fatalf("read merged insight: %v", err)
	}
	if mergedMeta.Origin != "merged" || mergedMeta.ProofTier != "T1" || len(mergedMeta.ExternalSources) != 1 || len(mergedMeta.Territories) != 2 {
		t.Fatalf("unexpected merged metadata: %+v", mergedMeta)
	}
	for _, old := range []string{"quota-backoff", "vertex-paygo-limits"} {
		if _, err := os.Stat(filepath.Join(okfDir, "graveyard", old+".md")); err != nil {
			t.Fatalf("expected archived %s in graveyard: %v", old, err)
		}
	}
}

func TestConsolidationAndNapNeverDecayOrAutoArchiveInsights(t *testing.T) {
	tmp := t.TempDir()
	okfDir := filepath.Join(tmp, "okf")
	brainDir := filepath.Join(tmp, "brain")
	if err := os.MkdirAll(brainDir, 0o755); err != nil {
		t.Fatalf("mkdir brain: %v", err)
	}
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	// Seed two insights observed 45 days before asOf (would have decayed to 0 and
	// moved to graveyard under the old 8-day exponential decay rule):
	// 1. high-signal (score 130)
	// 2. low-signal (score 35), which Associative Reduce will also disconfirm (-40 -> 0).
	if err := okf.WriteDoc(okfDir, "insights/high-signal.md", okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "High Signal Playbook",
		Description: "Proven cross-repo rule that stays ranked at the top.",
		WhenToRead:  "Designing reliable cross-repo pipelines.",
		Status:      "active",
		Score:       130,
		Territories: []string{"alpha", "beta"},
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: "20261015_s1_s0-10", Date: "2026-10-15", Evidence: "direct", Territory: "alpha"},
			{Episode: "20261016_s2_s0-10", Date: "2026-10-16", Evidence: "direct", Territory: "beta"},
			{Episode: "20261017_s3_s0-10", Date: "2026-10-17", Evidence: "direct", Territory: "alpha"},
		},
	}, "# High Signal Playbook\n\nStays active and ranked high."); err != nil {
		t.Fatalf("write high-signal: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "insights/low-signal.md", okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "Low Signal Playbook",
		Description: "Weak single-observation insight that gets disconfirmed.",
		WhenToRead:  "Auditing disconfirmed insights.",
		Status:      "draft",
		Score:       35,
		Territories: []string{"alpha"},
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: "20261015_s1_s0-10", Date: "2026-10-15", Evidence: "direct", Territory: "alpha"},
		},
	}, "# Low Signal Playbook\n\nMust stay in insights even when disconfirmed to 0."); err != nil {
		t.Fatalf("write low-signal: %v", err)
	}
	// Seed a recent episode so Associative Reduce runs on 2026-12-01 (45+ days later).
	epID := "20261201_sess9999_s0-10"
	if err := okf.WriteDoc(okfDir, "episodes/"+epID+".md", okf.CardMeta{
		Type:        "episode",
		Title:       "Follow-up Session",
		Description: "Confirms architecture changed.",
		Territories: []string{"alpha"},
		Salience:    "notable",
	}, "# Follow-up Session\n\nArchitecture moved on."); err != nil {
		t.Fatalf("write episode: %v", err)
	}
	if err := SaveState(okfDir, State{PendingEpisodes: []string{epID}}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	fake := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			if schemaHasProp(req.Schema, "patterns") {
				return llm.JSONResponse{Data: map[string]any{
					"patterns": []any{},
					"disconfirmations": []any{
						map[string]any{
							"slug":       "low-signal",
							"episode_id": epID,
							"territory":  "alpha",
							"reason":     "Superseded by newer design.",
						},
					},
				}}, nil
			}
			return llm.JSONResponse{Data: map[string]any{}}, nil
		},
	}

	eng, err := New(Config{OKFDir: okfDir, BrainDir: brainDir, LLM: fake})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	// 1. Fast nap run 45+ days after the insights were observed.
	if _, err := eng.Run(context.Background(), RunOpts{
		AsOf:                 "2026-12-01",
		Nap:                  true,
		SkipTelemetryHarvest: true,
	}, nil); err != nil {
		t.Fatalf("Nap Run(): %v", err)
	}

	// 2. Full consolidation run (no research) another 30 days later (75+ idle days).
	if _, err := eng.Run(context.Background(), RunOpts{
		AsOf:                 "2026-12-31",
		NoResearch:           true,
		SkipTelemetryHarvest: true,
	}, nil); err != nil {
		t.Fatalf("Consolidation Run(): %v", err)
	}

	// Graveyard MUST remain completely empty (zero auto-archiving).
	graveCards, err := eng.ListCards("graveyard", "", 0)
	if err != nil {
		t.Fatalf("ListCards(graveyard): %v", err)
	}
	if len(graveCards) != 0 {
		t.Fatalf("expected 0 auto-archived cards in graveyard, got %+v", graveCards)
	}

	// Both insights MUST remain in insights/, with high-signal retaining its full score
	// and ranked above low-signal (which stayed in insights/ as draft at 0 pts after disconfirmation).
	insights, err := eng.ListCards("insights", "", 0)
	if err != nil {
		t.Fatalf("ListCards(insights): %v", err)
	}
	if len(insights) != 2 {
		t.Fatalf("expected 2 insights preserved, got %d: %+v", len(insights), insights)
	}
	if insights[0].Slug != "high-signal" || insights[0].Score != 130 {
		t.Fatalf("expected high-signal ranked first with unchanged score 130, got %+v", insights[0])
	}
	if insights[1].Slug != "low-signal" || insights[1].Score != 0 {
		t.Fatalf("expected low-signal preserved in insights at score 0 after disconfirmation, got %+v", insights[1])
	}
}

func TestAssociativePhaseSymbolOnlyTerritoryDefaultsToGeneral(t *testing.T) {
	okfDir := filepath.Join(t.TempDir(), "dreams")
	brainDir := filepath.Join(t.TempDir(), "brain")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	ep1 := "20261201_sessa_s0-10"
	ep2 := "20261202_sessb_s0-10"
	for _, ep := range []struct {
		id   string
		terr string
	}{
		{ep1, "alpha"},
		{ep2, "beta"},
	} {
		if err := okf.WriteDoc(okfDir, "episodes/"+ep.id+".md", okf.CardMeta{
			Type:        "episode",
			Title:       "Session " + ep.terr,
			Description: "Notes for " + ep.terr,
			Territories: []string{ep.terr},
			Salience:    "notable",
		}, "# Session\n"); err != nil {
			t.Fatalf("write episode %s: %v", ep.id, err)
		}
	}
	if err := SaveState(okfDir, State{PendingEpisodes: []string{ep1, ep2}}); err != nil {
		t.Fatalf("SaveState: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "insights/existing-card.md", okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "Existing Card",
		Description: "Pre-existing card for disconfirmation fallback test.",
		Status:      "active",
		Score:       70,
		Territories: []string{"alpha"},
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: ep1, Date: "2026-12-01", Evidence: "direct", Territory: "alpha"},
		},
	}, "# Existing Card\n"); err != nil {
		t.Fatalf("write existing-card: %v", err)
	}

	fake := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			if schemaHasProp(req.Schema, "approved") {
				return llm.JSONResponse{Data: map[string]any{
					"approved": true, "reason": "Approved plain-English fallback pattern.", "cuts": []any{},
					"title": "", "description": "", "when_to_read": "", "summary": "",
				}}, nil
			}
			if schemaHasProp(req.Schema, "patterns") {
				return llm.JSONResponse{Data: map[string]any{
					"patterns": []any{
						map[string]any{
							"slug":         "symbol-fallback",
							"title":        "Symbol Fallback Pattern",
							"description":  "Tests symbol-only receipt territory fallback.",
							"when_to_read": "Testing associative territory fallback.",
							"summary":      "Symbol-only receipt territories safely fall back to general when no project slug matches.",
							"playbook":     []any{"Normalize every receipt territory before scoring cross-project insights."},
							"receipts": []any{
								map[string]any{"episode_id": ep1, "evidence": "direct", "territory": "---", "takeaway": "Symbol-only input."},
								map[string]any{"episode_id": ep2, "evidence": "direct", "territory": "alpha", "takeaway": "Valid territory."},
							},
						},
					},
					"disconfirmations": []any{
						map[string]any{
							"slug":       "existing-card",
							"episode_id": ep2,
							"territory":  "---",
							"reason":     "Disconfirmed with symbol-only territory.",
						},
					},
				}}, nil
			}
			return llm.JSONResponse{Data: map[string]any{}}, nil
		},
	}

	eng, err := New(Config{OKFDir: okfDir, BrainDir: brainDir, LLM: fake})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	if _, err := eng.RunStep(context.Background(), StepAssociative, StepOpts{AsOf: "2026-12-02"}, nil); err != nil {
		t.Fatalf("RunStep(associative): %v", err)
	}

	meta, _, err := okf.ReadDoc(filepath.Join(okfDir, "insights", "symbol-fallback.md"))
	if err != nil {
		t.Fatalf("ReadDoc(symbol-fallback.md): %v", err)
	}
	var gotTerrs []string
	for _, ev := range meta.EvidenceEvents {
		gotTerrs = append(gotTerrs, ev.Territory)
	}
	if len(gotTerrs) != 2 || gotTerrs[0] != "general" || gotTerrs[1] != "alpha" {
		t.Fatalf("expected symbol-only receipt territory to fall back to \"general\", got %+v", gotTerrs)
	}

	disMeta, _, err := okf.ReadDoc(filepath.Join(okfDir, "insights", "existing-card.md"))
	if err != nil {
		t.Fatalf("ReadDoc(existing-card.md): %v", err)
	}
	foundDis := false
	for _, ev := range disMeta.EvidenceEvents {
		if ev.Disconfirmed {
			foundDis = true
			if ev.Territory != "general" {
				t.Fatalf("expected symbol-only disconfirmation territory to fall back to \"general\", got %q", ev.Territory)
			}
		}
	}
	if !foundDis {
		t.Fatalf("expected disconfirmation event on existing-card, got %+v", disMeta.EvidenceEvents)
	}
}

func TestUnoReverseSimplificationReviewFailClosed(t *testing.T) {
	isolateEngineEnv(t)
	tmp := t.TempDir()
	okfDir := filepath.Join(tmp, "okf")
	brainDir := filepath.Join(tmp, "brain")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatal(err)
	}

	for _, slug := range []string{"card-a", "card-b"} {
		if err := okf.WriteDoc(okfDir, "insights/"+slug+".md", okf.CardMeta{
			Type:        "insight",
			Origin:      "internal",
			Title:       "Insight " + slug,
			Description: "Source card " + slug + ".",
			WhenToRead:  "Testing combine rejection.",
			Status:      "active",
			Score:       80,
			Territories: []string{"dreams"},
		}, "# Insight "+slug+"\n\nConcrete source guidance for "+slug+".\n"); err != nil {
			t.Fatal(err)
		}
	}

	reviewCalled := false
	fake := &fakeLLM{
		onJSON: func(req llm.JSONRequest) (llm.JSONResponse, error) {
			if schemaHasProp(req.Schema, "approved") {
				reviewCalled = true
				return llm.JSONResponse{Data: map[string]any{
					"approved": false,
					"reason":   "Redundant with existing playbook.",
					"cuts":     []any{"Dropped duplicate advice."},
				}}, nil
			}
			return llm.JSONResponse{Data: map[string]any{
				"slug":         "rejected-merge",
				"title":        "Rejected Merge",
				"description":  "Should not be saved when review rejects.",
				"when_to_read": "Testing fail-closed review.",
				"summary":      "Summary that should not be saved.",
				"sections": []any{
					map[string]any{"heading": "Rule", "rule": "Do the thing.", "avoid": "Avoid the trap."},
				},
				"boundaries": "Applies to tests.",
				"tags":       []any{"test"},
			}}, nil
		},
	}

	eng, err := New(Config{OKFDir: okfDir, BrainDir: brainDir, LLM: fake})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := eng.CombineInsights(context.Background(), CombineInsightsOpts{
		RelPaths: []string{"insights/card-a.md", "insights/card-b.md"},
	}, nil); err == nil {
		t.Fatal("expected CombineInsights to fail closed when Uno-Reverse review returns approved=false")
	}
	if !reviewCalled {
		t.Fatal("expected Uno-Reverse simplification review to be called")
	}
	if _, err := os.Stat(filepath.Join(okfDir, "insights", "rejected-merge.md")); !os.IsNotExist(err) {
		t.Fatal("rejected-merge.md must not be written when review rejects")
	}
	for _, slug := range []string{"card-a", "card-b"} {
		if _, err := os.Stat(filepath.Join(okfDir, "insights", slug+".md")); err != nil {
			t.Fatalf("source card %s should remain active when combine is rejected: %v", slug, err)
		}
	}
}
