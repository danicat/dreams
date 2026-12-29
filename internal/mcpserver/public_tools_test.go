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

package mcpserver_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danicat/mcp-app-kit/jobs"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/mcpserver"
	"github.com/danicat/dreams/internal/store"
)

type blockingPublicLLM struct {
	mu      sync.Mutex
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingPublicLLM) GenerateJSON(ctx context.Context, req llm.JSONRequest) (llm.JSONResponse, error) {
	if props, _ := req.Schema["properties"].(map[string]any); props != nil {
		if _, isReview := props["approved"]; isReview {
			return llm.JSONResponse{Data: map[string]any{
				"approved": true, "reason": "Plain-English high-signal card.", "cuts": []any{},
				"title": "", "description": "", "when_to_read": "", "summary": "",
			}}, nil
		}
	}
	if req.Grounded {
		return llm.JSONResponse{
			Data: map[string]any{
				"worthy":       true,
				"title":        "Deep Dive: Compact MCP Parity",
				"description":  "Grounded deep dive summary for parity test.",
				"when_to_read": "Designing MCP App tool parity.",
				"proof_tier":   "T1",
				"summary":      "Action-multiplexed MCP tools cut prompt bloat while preserving full programmatic parity across UI and host clients.",
				"surprise":     []string{"Action-multiplexed tools cut context bloat while preserving full parity across clients."},
				"alternatives": []string{"Use granular CRUD tools only for tiny single-resource domains."},
				"boundaries":   "Applies to MCP Apps with multi-step workflows and shared job managers.",
				"external_sources": []map[string]any{
					{"url": "https://example.com/docs", "title": "Official Docs", "tier": "T1"},
				},
			},
		}, nil
	}
	if strings.Contains(req.SystemInstruction, "Combine") || strings.Contains(req.Prompt, "Source Insight 1") || strings.Contains(req.Prompt, "insights/alpha.md") {
		return llm.JSONResponse{
			Data: map[string]any{
				"slug":         "combined-alpha-beta",
				"title":        "Combined Alpha Beta",
				"description":  "Unified playbook synthesized from alpha and beta.",
				"when_to_read": "Working on parity tests.",
				"summary":      "Keep UI and programmatic MCP tools aligned through shared server handlers and job state.",
				"sections": []any{
					map[string]any{
						"heading": "Share server handlers",
						"rule":    "Route UI and model-visible tool actions through one backend handler.",
						"avoid":   "Divergent handlers cause state drift between chat and UI.",
					},
				},
				"boundaries": "Applies to all Antigravity MCP Apps.",
				"tags":       []string{"parity"},
			},
		}, nil
	}
	if b.started != nil {
		b.once.Do(func() { close(b.started) })
	}
	if b.release != nil {
		select {
		case <-b.release:
		case <-ctx.Done():
			return llm.JSONResponse{}, ctx.Err()
		}
	}
	return llm.JSONResponse{Data: map[string]any{}}, nil
}

func (b *blockingPublicLLM) DeepResearch(_ context.Context, _ llm.DeepResearchRequest) (llm.DeepResearchResponse, error) {
	return llm.DeepResearchResponse{}, nil
}

func (b *blockingPublicLLM) ListModels(_ context.Context, _ string) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{
		{ID: "fake-model-alpha", DisplayName: "Fake Model Alpha"},
		{ID: "fake-model-fast", DisplayName: "Fake Model Fast"},
	}, nil
}

func (b *blockingPublicLLM) CheckAuth(_ context.Context) llm.AuthStatus {
	return llm.AuthStatus{Configured: true, Backend: "fake"}
}

func connectPublicClient(t *testing.T, okfDir, brainDir, dataDir string, fakeLLM llm.Client) (*mcpserver.Server, *mcp.ClientSession, func()) {
	t.Helper()
	isolateTestEnv(t)

	var installedHour, installedMinute int
	srv, err := mcpserver.New(mcpserver.Config{
		OKFDir:    okfDir,
		BrainDir:  brainDir,
		DataDir:   dataDir,
		BinPath:   "/usr/local/bin/dreams",
		LLM:       fakeLLM,
		CmdRunner: noopCmdRunner{},
		AppHTML:   "<!doctype html><html><body>Dreams Public Test UI</body></html>",
		InstallSchedule: func(hour, minute int, okfDir, binPath, dataDir string) (string, error) {
			installedHour, installedMinute = hour, minute
			return "installed schedule", nil
		},
		UninstallSchedule: func(binPath string) (string, error) {
			_ = installedHour
			_ = installedMinute
			return "removed schedule", nil
		},
	})
	if err != nil {
		t.Fatalf("mcpserver.New: %v", err)
	}

	// Plain MCP client WITHOUT io.modelcontextprotocol/ui extension (Host AI model client).
	t1, t2 := mcp.NewInMemoryTransports()
	ctx := context.Background()
	srvSess, err := srv.MCPServer().Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "host-ai-client", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	cleanup := func() {
		_ = cs.Close()
		_ = srvSess.Close()
		srv.Close()
	}
	return srv, cs, cleanup
}

func seedPublicBundle(t *testing.T, okfDir string) {
	t.Helper()
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	files := map[string]string{
		"index.md": "# Dreams Index\n\n- [Alpha Insight](insights/alpha.md)\n",
		"atlas/dreams.md": `---
type: spatial
territory: dreams
title: Dreams Architecture
description: Core architecture rules for Dreams.
when_to_read: When changing Dreams MCP tools.
generated_at: "2026-12-20T03:00:00Z"
---
# Dreams Architecture

Keep UI and MCP handlers shared.
`,
		"insights/alpha.md": `---
type: schema
origin: internal
title: Alpha Insight
description: Alpha cross-project playbook for parity.
when_to_read: When designing compact MCP tools.
score: 120
territories: [dreams]
tags: [mcp, parity]
promotion_eligible: true
generated_at: "2026-12-20T03:00:00Z"
---
# Alpha Insight

Use compact action-multiplexed tools.
`,
		"insights/beta.md": `---
type: schema
origin: internal
title: Beta Insight
description: Beta playbook for safe deletes.
when_to_read: When adding destructive actions.
score: 90
territories: [dreams]
tags: [safety]
generated_at: "2026-12-20T03:00:00Z"
---
# Beta Insight

Require confirm: true for permanent deletes.
`,
		"graveyard/retired-one.md": `---
type: schema
origin: internal
title: Retired One
description: Archived insight for revive tests.
score: 0
territories: [dreams]
---
# Retired One

Archived content.
`,
	}
	for rel, content := range files {
		full := filepath.Join(okfDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
}

func decodeStructured[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	var out T
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal structured content (%s): %v", string(raw), err)
	}
	return out
}

func TestPublicTools_DreamsMemory(t *testing.T) {
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	dataDir := t.TempDir()
	seedPublicBundle(t, okfDir)

	_, cs, cleanup := connectPublicClient(t, okfDir, brainDir, dataDir, &blockingPublicLLM{})
	defer cleanup()
	ctx := context.Background()

	// 1. list
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "list", "kind": "insights"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(list) failed: err=%v res=%+v", err, res)
	}
	listOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if listOut.List == nil || listOut.List.Total != 2 {
		t.Fatalf("expected 2 insights, got %+v", listOut.List)
	}

	// 2. read
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "read", "rel_path": "insights/alpha.md"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(read) failed: err=%v res=%+v", err, res)
	}
	readOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if readOut.Card == nil || readOut.Card.Title != "Alpha Insight" {
		t.Fatalf("unexpected read card: %+v", readOut.Card)
	}

	// 3. search (query, territory, show_all, and empty error)
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "search", "query": "parity"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(search query) failed: err=%v res=%+v", err, res)
	}
	searchOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if searchOut.Search == nil || searchOut.Search.Hits == 0 {
		t.Fatalf("expected search hits for parity, got %+v", searchOut.Search)
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "search", "territory": "dreams"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(search territory) failed: err=%v res=%+v", err, res)
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "search", "show_all": true},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(search show_all) failed: err=%v res=%+v", err, res)
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "search"},
	})
	if err == nil && !res.IsError {
		t.Fatalf("expected error on empty dreams_memory(search)")
	}
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "search", "territory": "---"},
	})
	if err == nil && !res.IsError {
		t.Fatalf("expected error on symbol-only territory dreams_memory(search)")
	}

	// 4. graph
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "graph"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(graph) failed: err=%v res=%+v", err, res)
	}
	graphOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if graphOut.Graph == nil || len(graphOut.Graph.Projects) == 0 {
		t.Fatalf("expected non-empty memory graph, got %+v", graphOut.Graph)
	}

	// 5. stats
	harvestFalse := false
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "stats", "days": 7, "harvest": harvestFalse},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(stats) failed: err=%v res=%+v", err, res)
	}
	statsOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if statsOut.Stats == nil || statsOut.Stats.WindowDays != 7 {
		t.Fatalf("unexpected stats output: %+v", statsOut.Stats)
	}

	// 6. revive
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "revive", "slug": "retired-one"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(revive) failed: err=%v res=%+v", err, res)
	}
	revOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if revOut.Revive == nil || !revOut.Revive.Revived {
		t.Fatalf("expected revived=true, got %+v", revOut.Revive)
	}

	// 7. delete active card moves to graveyard without needing confirm
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "delete", "rel_path": "insights/retired-one.md"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(delete active) failed: err=%v res=%+v", err, res)
	}
	delActive := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if delActive.Delete == nil || delActive.Delete.Permanent || !delActive.Delete.Deleted {
		t.Fatalf("expected reversible move to graveyard, got %+v", delActive.Delete)
	}

	// 8. permanent delete in graveyard requires confirm: true
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "delete", "rel_path": "graveyard/retired-one.md"},
	})
	if err == nil && !res.IsError {
		t.Fatalf("expected permanent graveyard delete without confirm:true to fail")
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "delete", "rel_path": "graveyard/retired-one.md", "confirm": true},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(delete graveyard confirmed) failed: err=%v res=%+v", err, res)
	}
	delPerm := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if delPerm.Delete == nil || !delPerm.Delete.Permanent {
		t.Fatalf("expected permanent=true, got %+v", delPerm.Delete)
	}

	// 9. delete_all requires confirm: true
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "delete_all", "kind": "insights"},
	})
	if err == nil && !res.IsError {
		t.Fatalf("expected delete_all without confirm:true to fail")
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "delete_all", "kind": "insights", "confirm": true},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(delete_all confirmed) failed: err=%v res=%+v", err, res)
	}
	delAllOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if delAllOut.DeleteAll == nil || delAllOut.DeleteAll.Count != 2 {
		t.Fatalf("expected delete_all count=2, got %+v", delAllOut.DeleteAll)
	}

	// 10. unknown action fails fast
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "bogus"},
	})
	if err == nil && !res.IsError {
		t.Fatalf("expected unknown action error")
	}
}

func TestPublicTools_DreamsResearchAndRoutineAndJobSharing(t *testing.T) {
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	dataDir := t.TempDir()
	seedPublicBundle(t, okfDir)

	fakeLLM := &blockingPublicLLM{}
	_, cs, cleanup := connectPublicClient(t, okfDir, brainDir, dataDir, fakeLLM)
	defer cleanup()
	ctx := context.Background()

	// 1. dreams_research(combine) merges alpha + beta and archives originals to graveyard
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "dreams_research",
		Arguments: map[string]any{
			"action":    "combine",
			"rel_paths": []string{"insights/alpha.md", "insights/beta.md"},
			"guidance":  "Unify into one compact parity rule.",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_research(combine) failed: err=%v res=%+v", err, res)
	}
	combOut := decodeStructured[mcpserver.DreamsResearchOutput](t, res)
	if combOut.Combine == nil || combOut.Combine.RelPath == "" {
		t.Fatalf("unexpected combine result: %+v", combOut)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "graveyard", "alpha.md")); err != nil {
		t.Errorf("expected alpha.md archived to graveyard: %v", err)
	}

	// 2. dreams_research(dig_deeper) launches tracked job visible via dreams_routine(jobs/job_status)
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "dreams_research",
		Arguments: map[string]any{
			"action":   "dig_deeper",
			"rel_path": "atlas/dreams.md",
			"focus":    "Check MCP tool visibility patterns",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_research(dig_deeper) failed: err=%v res=%+v", err, res)
	}
	digOut := decodeStructured[mcpserver.DreamsResearchOutput](t, res)
	if digOut.DigDeeper == nil || digOut.DigDeeper.RunID == "" {
		t.Fatalf("expected run_id from dig_deeper: %+v", digOut)
	}

	// Wait for dig_deeper job to settle via dreams_routine(job_status)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		stRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
			Name:      "dreams_routine",
			Arguments: map[string]any{"action": "job_status", "job_id": digOut.DigDeeper.RunID},
		})
		if err != nil || stRes.IsError {
			t.Fatalf("dreams_routine(job_status) failed: err=%v res=%+v", err, stRes)
		}
		stOut := decodeStructured[mcpserver.DreamsRoutineOutput](t, stRes)
		if stOut.Job != nil && stOut.Job.State != jobs.StateRunning {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// 3. dreams_routine(get, save, run, jobs, cancel)
	getRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "get"},
	})
	if err != nil || getRes.IsError {
		t.Fatalf("dreams_routine(get) failed: err=%v res=%+v", err, getRes)
	}
	getOut := decodeStructured[mcpserver.DreamsRoutineOutput](t, getRes)
	if getOut.Routine == nil || len(getOut.Routine.Pipeline.Steps) == 0 {
		t.Fatalf("expected pipeline steps: %+v", getOut)
	}

	saveRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "dreams_routine",
		Arguments: map[string]any{
			"action":   "save",
			"pipeline": getOut.Routine.Pipeline,
		},
	})
	if err != nil || saveRes.IsError {
		t.Fatalf("dreams_routine(save) failed: err=%v res=%+v", err, saveRes)
	}

	runRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "run", "step": "nap", "dry_run": true},
	})
	if err != nil || runRes.IsError {
		t.Fatalf("dreams_routine(run) failed: err=%v res=%+v", err, runRes)
	}
	runOut := decodeStructured[mcpserver.DreamsRoutineOutput](t, runRes)
	if runOut.Run == nil || runOut.Run.RunID == "" {
		t.Fatalf("expected run_id from dreams_routine(run): %+v", runOut)
	}

	jobsRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "jobs"},
	})
	if err != nil || jobsRes.IsError {
		t.Fatalf("dreams_routine(jobs) failed: err=%v res=%+v", err, jobsRes)
	}
	jobsOut := decodeStructured[mcpserver.DreamsRoutineOutput](t, jobsRes)
	if jobsOut.Jobs == nil || len(jobsOut.Jobs.Jobs) < 2 {
		t.Fatalf("expected dig_deeper + nap jobs in canonical jobMgr, got %+v", jobsOut.Jobs)
	}

	cancelRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "cancel", "job_id": runOut.Run.RunID},
	})
	if err != nil || cancelRes.IsError {
		t.Fatalf("dreams_routine(cancel) failed: err=%v res=%+v", err, cancelRes)
	}

	// Unknown actions fail fast
	for _, tc := range []struct{ tool, action string }{
		{"dreams_research", "bogus"},
		{"dreams_routine", "bogus"},
	} {
		bad, err := cs.CallTool(ctx, &mcp.CallToolParams{
			Name:      tc.tool,
			Arguments: map[string]any{"action": tc.action},
		})
		if err == nil && !bad.IsError {
			t.Errorf("%s(%s) expected error", tc.tool, tc.action)
		}
	}
}

func TestPublicTools_DreamsConfigAndAuthIsolation(t *testing.T) {
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	dataDir := t.TempDir()
	seedPublicBundle(t, okfDir)

	// Write a secret sentinel into .env to verify dreams_config NEVER leaks it.
	secretSentinel := "AIzaSyPublicToolSecretSentinel999"
	if err := os.WriteFile(filepath.Join(dataDir, ".env"), []byte("GOOGLE_GENAI_USE_ENTERPRISE=false\nGEMINI_API_KEY="+secretSentinel+"\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	_, cs, cleanup := connectPublicClient(t, okfDir, brainDir, dataDir, &blockingPublicLLM{})
	defer cleanup()
	ctx := context.Background()

	// 1. dreams_config: get (zero secrets, zero root_session_count, secret-free auth readiness)
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "get"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_config(get) failed: err=%v res=%+v", err, res)
	}
	cfgRaw, _ := json.Marshal(res.StructuredContent)
	if strings.Contains(string(cfgRaw), secretSentinel) {
		t.Fatalf("dreams_config(get) leaked .env secret!")
	}
	if strings.Contains(string(cfgRaw), `"root_session_count"`) {
		t.Fatalf("dreams_config(get) still exposes dead root_session_count field: %s", string(cfgRaw))
	}
	cfgOut := decodeStructured[mcpserver.DreamsConfigOutput](t, res)
	if cfgOut.Config == nil || !cfgOut.Config.Auth.Configured || cfgOut.Config.Auth.Backend != "gemini_api" {
		t.Fatalf("expected secret-free auth readiness configured/gemini_api, got %+v", cfgOut.Config)
	}

	// save
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "dreams_config",
		Arguments: map[string]any{
			"action":           "save",
			"default_model":    "fake-model-alpha",
			"theme_preference": "dark",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_config(save) failed: err=%v res=%+v", err, res)
	}
	savedCfg := decodeStructured[mcpserver.DreamsConfigOutput](t, res)
	if savedCfg.Config == nil || savedCfg.Config.ThemePreference != "dark" {
		t.Fatalf("unexpected saved config: %+v", savedCfg.Config)
	}

	// set_schedule with HH:MM, invalid HH:MM, and missing schedule_enabled
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "dreams_config",
		Arguments: map[string]any{
			"action":           "set_schedule",
			"schedule_enabled": true,
			"schedule_time":    "04:15",
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_config(set_schedule) failed: err=%v res=%+v", err, res)
	}
	schedOut := decodeStructured[mcpserver.DreamsConfigOutput](t, res)
	if schedOut.Schedule == nil || !schedOut.Schedule.ScheduleConfigured {
		t.Fatalf("unexpected schedule output: %+v", schedOut.Schedule)
	}

	for _, badArgs := range []map[string]any{
		{"action": "set_schedule"},
		{"action": "set_schedule", "schedule_enabled": true, "schedule_time": "25:99"},
		{"action": "bogus"},
	} {
		bad, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_config", Arguments: badArgs})
		if err == nil && !bad.IsError {
			t.Errorf("dreams_config(%v) expected error", badArgs)
		}
	}

	// list_models
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "list_models", "family_prefix": "fake-model"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_config(list_models) failed: err=%v res=%+v", err, res)
	}
	modelsOut := decodeStructured[mcpserver.DreamsConfigOutput](t, res)
	if modelsOut.Models == nil || len(modelsOut.Models.Models) != 2 {
		t.Fatalf("expected 2 models, got %+v", modelsOut.Models)
	}

	// 3. Credential tools MUST remain blocked for non-UI clients.
	for _, authTool := range []string{"app_get_settings", "app_configure_enterprise_auth", "app_refresh_auth"} {
		authRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: authTool, Arguments: map[string]any{}})
		if err == nil && !authRes.IsError {
			t.Errorf("credential tool %q should be blocked without UI capability", authTool)
		}
	}
}

func TestPublicTools_UnconfiguredAppAIFailsFast(t *testing.T) {
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	dataDir := t.TempDir()
	seedPublicBundle(t, okfDir)

	// Nil LLMClient + empty dataDir (.env missing) -> unconfigured App AI.
	_, cs, cleanup := connectPublicClient(t, okfDir, brainDir, dataDir, nil)
	defer cleanup()
	ctx := context.Background()

	cases := []struct {
		tool string
		args map[string]any
	}{
		{"dreams_research", map[string]any{"action": "dig_deeper", "rel_path": "atlas/dreams.md"}},
		{"dreams_research", map[string]any{"action": "combine", "rel_paths": []string{"insights/alpha.md", "insights/beta.md"}}},
		{"dreams_routine", map[string]any{"action": "run", "step": "nap"}},
		{"dreams_config", map[string]any{"action": "test_model", "model": "fake-model-alpha"}},
	}
	for _, tc := range cases {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
		if err == nil && !res.IsError {
			t.Errorf("%s(%v) should fail fast when App AI is unconfigured", tc.tool, tc.args)
			continue
		}
		var text string
		if res != nil {
			for _, c := range res.Content {
				if tcContent, ok := c.(*mcp.TextContent); ok {
					text += tcContent.Text
				}
			}
		}
		if err != nil {
			text += err.Error()
		}
		if !strings.Contains(text, "Configure App AI") {
			t.Errorf("%s(%v) error = %q, want pointer to Configure App AI", tc.tool, tc.args, text)
		}
	}
}

func TestPublicTools_DreamsMemoryRefresh(t *testing.T) {
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	dataDir := t.TempDir()
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	baseAtlas := `---
okf_version: "0.3"
type: territory
status: active
title: Dreams Architecture
description: Core architecture rules for Dreams.
when_to_read: When changing Dreams MCP tools.
generated:
  at: "2026-12-20T03:00:00Z"
---
# Dreams Architecture
`
	if err := os.WriteFile(filepath.Join(okfDir, "atlas", "dreams.md"), []byte(baseAtlas), 0o600); err != nil {
		t.Fatalf("write atlas: %v", err)
	}
	baseInsight := `---
okf_version: "0.3"
type: insight
origin: internal
status: active
title: Alpha Insight
description: Alpha cross-project playbook for parity.
when_to_read: When designing compact MCP tools.
score: 120
territories: [dreams]
generated:
  at: "2026-12-20T03:00:00Z"
---
# Alpha Insight
`
	if err := os.WriteFile(filepath.Join(okfDir, "insights", "alpha.md"), []byte(baseInsight), 0o600); err != nil {
		t.Fatalf("write insight: %v", err)
	}
	if _, err := store.RenderBundleViews(okfDir, true); err != nil {
		t.Fatalf("RenderBundleViews: %v", err)
	}

	_, cs, cleanup := connectPublicClient(t, okfDir, brainDir, dataDir, &blockingPublicLLM{})
	defer cleanup()
	ctx := context.Background()

	// 1. Initial baseline refresh (empty since) returns watermark + matching cards.
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "refresh", "territory": "dreams"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(refresh baseline) failed: err=%v res=%+v", err, res)
	}
	baseOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if baseOut.Refresh == nil || baseOut.Refresh.ManifestUpdatedAt == "" || baseOut.Refresh.Total == 0 {
		t.Fatalf("expected populated baseline refresh, got %+v", baseOut.Refresh)
	}
	watermark := baseOut.Refresh.ManifestUpdatedAt

	// 2. Refresh with unchanged watermark returns changed=false and total=0.
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "refresh", "since": watermark, "territory": "dreams"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(refresh unchanged) failed: err=%v res=%+v", err, res)
	}
	sameOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if sameOut.Refresh == nil || sameOut.Refresh.Changed || sameOut.Refresh.Total != 0 {
		t.Fatalf("expected unchanged refresh, got %+v", sameOut.Refresh)
	}

	// 3. Add a new episode + insight strictly newer than watermark, rebuild manifest, and pull delta.
	newEp := `---
okf_version: "0.3"
type: episode
status: active
title: Refresh MCP Episode
description: Verified on-demand refresh over MCP.
when_to_read: Checking recent MCP memory refreshes.
salience: high
territories: [dreams]
generated:
  at: "2099-01-01T00:00:00Z"
---
# Refresh MCP Episode
`
	if err := os.WriteFile(filepath.Join(okfDir, "episodes", "20261226_refresh_mcp.md"), []byte(newEp), 0o600); err != nil {
		t.Fatalf("write episode: %v", err)
	}
	newIns := `---
okf_version: "0.3"
type: insight
origin: internal
status: active
title: On-Demand Delta Refresh
description: Persistent agents call dreams_memory(action=refresh, since=...).
when_to_read: Pulling newly consolidated memories mid-session.
score: 85
territories: [dreams]
generated:
  at: "2099-01-01T00:00:00Z"
---
# On-Demand Delta Refresh
`
	if err := os.WriteFile(filepath.Join(okfDir, "insights", "on-demand-refresh.md"), []byte(newIns), 0o600); err != nil {
		t.Fatalf("write insight: %v", err)
	}
	if _, err := store.RenderBundleViews(okfDir, true); err != nil {
		t.Fatalf("RenderBundleViews after update: %v", err)
	}
	manifestPath := filepath.Join(okfDir, "manifest.json")
	rawM, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(rawM, &m); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	m["updated_at"] = "2099-01-01T00:00:05Z"
	newM, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(manifestPath, newM, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "refresh", "since": watermark, "territory": "dreams"},
	})
	if err != nil || res.IsError {
		t.Fatalf("dreams_memory(refresh delta) failed: err=%v res=%+v", err, res)
	}
	deltaOut := decodeStructured[mcpserver.DreamsMemoryOutput](t, res)
	if deltaOut.Refresh == nil || !deltaOut.Refresh.Changed {
		t.Fatalf("expected changed=true delta, got %+v", deltaOut.Refresh)
	}
	if len(deltaOut.Refresh.Episodes) != 1 || deltaOut.Refresh.Episodes[0].Title != "Refresh MCP Episode" {
		t.Fatalf("expected 1 refreshed episode, got %+v", deltaOut.Refresh.Episodes)
	}
	if len(deltaOut.Refresh.Insights) != 1 || deltaOut.Refresh.Insights[0].Title != "On-Demand Delta Refresh" {
		t.Fatalf("expected 1 refreshed insight, got %+v", deltaOut.Refresh.Insights)
	}

	// 4. Malformed since fails fast.
	res, err = cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "refresh", "since": "not-a-timestamp"},
	})
	if err == nil && !res.IsError {
		t.Fatalf("expected error on invalid since timestamp")
	}
}
