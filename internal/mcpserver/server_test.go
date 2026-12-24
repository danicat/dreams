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
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/danicat/mcp-app-kit/auth"
	"github.com/danicat/mcp-app-kit/auth/gemini"
	"github.com/danicat/mcp-app-kit/jobs"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/genai"

	"github.com/danicat/dreams/internal/engine"
	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/mcpserver"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/setup"
	"github.com/danicat/dreams/internal/store"
)

type noopCmdRunner struct{}

func (noopCmdRunner) Run(_ context.Context, _ string, _ string, _ ...string) (string, string, error) {
	return "", "", nil
}

// isolateTestEnv strips ambient user HOME, OS config roots, plugin env, and
// Google/Gemini credentials so tests behave identically on a populated dev
// machine and on a blank Linux/Windows CI runner.
func isolateTestEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	for _, k := range []string{
		"PLUGIN_DATA",
		"PLUGIN_ROOT",
		"DREAMS_APP_HTML",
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

var _ setup.CmdRunner = noopCmdRunner{}

type fakeSkillLLM struct{}

func (fakeSkillLLM) GenerateJSON(_ context.Context, req llm.JSONRequest) (llm.JSONResponse, error) {
	if req.Grounded {
		return llm.JSONResponse{
			Data: map[string]any{
				"worthy":       true,
				"title":        "Deep Dive: Atomic Writes",
				"description":  "OS-level durability tradeoffs for temp-file renames.",
				"when_to_read": "Writing durable state files.",
				"proof_tier":   "T1",
				"surprise":     "Directory fsync is also needed after rename on ext4.",
				"alternatives": []string{"Use sqlite WAL for structured state."},
				"external_sources": []map[string]any{
					{"url": "https://man7.org/linux/man-pages/man2/fsync.2.html", "title": "fsync(2) man page", "tier": "T1"},
				},
			},
		}, nil
	}
	summary := "Teaches safe atomic file writes."
	if strings.Contains(req.Prompt, "User feedback to apply:") {
		summary = "Revised skill incorporating user feedback."
	}
	return llm.JSONResponse{
		Data: map[string]any{
			"skill_name":     "atomic-file-writes",
			"skill_markdown": "---\nname: atomic-file-writes\ndescription: Safe atomic file writes.\nlicense: Apache-2.0\n---\n\n# Atomic File Writes\n\nWrite to a temp file and rename.\n",
			"summary":        summary,
		},
	}, nil
}

func (fakeSkillLLM) DeepResearch(_ context.Context, _ llm.DeepResearchRequest) (llm.DeepResearchResponse, error) {
	return llm.DeepResearchResponse{}, nil
}

func (fakeSkillLLM) ListModels(_ context.Context, prefix string) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{
		{ID: "gemini-4-argon", DisplayName: "Gemini 4 Argon"},
		{ID: "gemini-4-neon", DisplayName: "Gemini 4 Neon"},
	}, nil
}

func (fakeSkillLLM) CheckAuth(_ context.Context) llm.AuthStatus {
	return llm.AuthStatus{Configured: true, Backend: "fake"}
}

func newUITestClient(name string) *mcp.Client {
	caps := &mcp.ClientCapabilities{}
	caps.AddExtension("io.modelcontextprotocol/ui", map[string]any{})
	return mcp.NewClient(&mcp.Implementation{Name: name, Version: "1.0.0"}, &mcp.ClientOptions{
		Capabilities: caps,
	})
}

func connectTestServer(t *testing.T, okfDir, brainDir string) (*mcpserver.Server, *mcp.ClientSession, func()) {
	t.Helper()
	isolateTestEnv(t)
	ctx := context.Background()
	srv, err := mcpserver.New(mcpserver.Config{
		OKFDir:    okfDir,
		BrainDir:  brainDir,
		DataDir:   t.TempDir(),
		LLM:       fakeSkillLLM{},
		AppHTML:   "<!doctype html><html><body>Dreams Test UI</body></html>",
		CmdRunner: noopCmdRunner{},
		InstallSchedule: func(hour, minute int, okfDir, binPath, dataDir string) (string, error) {
			return "installed test schedule", nil
		},
		UninstallSchedule: func(binPath string) (string, error) {
			return "removed test schedule", nil
		},
	})
	if err != nil {
		t.Fatalf("mcpserver.New: %v", err)
	}

	t1, t2 := mcp.NewInMemoryTransports()
	srvSession, err := srv.MCPServer().Connect(ctx, t1, nil)
	if err != nil {
		srv.Close()
		t.Fatalf("server Connect: %v", err)
	}

	client := newUITestClient("test-client")
	clientSession, err := client.Connect(ctx, t2, nil)
	if err != nil {
		_ = srvSession.Close()
		srv.Close()
		t.Fatalf("client Connect: %v", err)
	}

	cleanup := func() {
		_ = clientSession.Close()
		_ = srvSession.Close()
		srv.Close()
	}
	return srv, clientSession, cleanup
}

func TestToolMetadataAndUIResource(t *testing.T) {
	base := t.TempDir()
	okfDir := filepath.Join(base, "dreams")
	brainDir := filepath.Join(base, "brain")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	_, cs, cleanup := connectTestServer(t, okfDir, brainDir)
	defer cleanup()

	ctx := context.Background()
	toolsRes, err := cs.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}

	expectedPublic := map[string]bool{
		"open_dreams":     true,
		"dreams_memory":   true,
		"dreams_research": true,
		"dreams_routine":  true,
		"dreams_skills":   true,
		"dreams_config":   true,
	}
	expectedAuthAppOnly := map[string]bool{
		"app_get_settings":              false,
		"app_configure_enterprise_auth": false,
		"app_refresh_auth":              false,
	}

	var modelVisible []string
	appOnlyCount := 0
	for _, tool := range toolsRes.Tools {
		uiMeta, _ := tool.Meta["ui"].(map[string]any)
		if tool.Name == "open_dreams" {
			modelVisible = append(modelVisible, tool.Name)
			if uiMeta["resourceUri"] != mcpserver.AppResourceURI {
				t.Errorf("open_dreams resourceUri = %v, want %s", uiMeta["resourceUri"], mcpserver.AppResourceURI)
			}
			agUI, _ := tool.Meta["com.google.antigravity/ui"].(map[string]any)
			if agUI == nil {
				t.Error("open_dreams missing com.google.antigravity/ui metadata")
			} else {
				eps, _ := agUI["entrypoints"].([]any)
				if len(eps) != 1 {
					t.Errorf("open_dreams entrypoints count = %d, want 1 (global only): %v", len(eps), eps)
				} else if ep, _ := eps[0].(map[string]any); ep["type"] != "global" {
					t.Errorf("open_dreams entrypoint type = %v, want global", ep["type"])
				}
			}
			continue
		}
		if expectedPublic[tool.Name] {
			modelVisible = append(modelVisible, tool.Name)
			if uiMeta != nil {
				if vis, ok := uiMeta["visibility"].([]any); ok && len(vis) == 1 && vis[0] == "app" {
					t.Errorf("public tool %q must be model-visible, not app-only", tool.Name)
				}
			}
			continue
		}
		vis, _ := uiMeta["visibility"].([]any)
		if len(vis) != 1 || vis[0] != "app" {
			t.Errorf("tool %q must have visibility [\"app\"], got %v", tool.Name, vis)
		} else {
			appOnlyCount++
			if _, isAuth := expectedAuthAppOnly[tool.Name]; isAuth {
				expectedAuthAppOnly[tool.Name] = true
			}
		}
	}

	if len(modelVisible) != len(expectedPublic) {
		t.Errorf("model-visible tools = %v, want %d tools (%v)", modelVisible, len(expectedPublic), expectedPublic)
	}
	for authTool, seen := range expectedAuthAppOnly {
		if !seen {
			t.Errorf("credential tool %q must be registered with visibility [\"app\"]", authTool)
		}
	}
	if appOnlyCount == 0 || appOnlyCount != len(toolsRes.Tools)-len(expectedPublic) {
		t.Errorf("app-only tool count = %d out of %d total tools, want %d", appOnlyCount, len(toolsRes.Tools), len(toolsRes.Tools)-len(expectedPublic))
	}

	// Read embedded UI resource.
	res, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: mcpserver.AppResourceURI})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	if len(res.Contents) != 1 || res.Contents[0].MIMEType != mcpserver.AppMIMEType {
		t.Fatalf("unexpected resource contents: %+v", res.Contents)
	}
	if !strings.Contains(res.Contents[0].Text, "Dreams Test UI") {
		t.Errorf("unexpected UI HTML: %q", res.Contents[0].Text)
	}

	// Verify DREAMS_APP_HTML env override.
	overridePath := filepath.Join(base, "override.html")
	if err := os.WriteFile(overridePath, []byte("<html>Override</html>"), 0o600); err != nil {
		t.Fatalf("write override: %v", err)
	}
	t.Setenv("DREAMS_APP_HTML", overridePath)
	res2, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: mcpserver.AppResourceURI})
	if err != nil {
		t.Fatalf("ReadResource override: %v", err)
	}
	if res2.Contents[0].Text != "<html>Override</html>" {
		t.Errorf("override HTML = %q", res2.Contents[0].Text)
	}

	// Verify default embedded ui.AppHTML is served when Config.AppHTML is empty.
	srvDefault, err := mcpserver.New(mcpserver.Config{OKFDir: okfDir, BrainDir: brainDir, DataDir: t.TempDir(), CmdRunner: noopCmdRunner{}})
	if err != nil {
		t.Fatalf("mcpserver.New default UI: %v", err)
	}
	defer srvDefault.Close()
	dt1, dt2 := mcp.NewInMemoryTransports()
	dss, err := srvDefault.MCPServer().Connect(ctx, dt1, nil)
	if err != nil {
		t.Fatalf("default server Connect: %v", err)
	}
	defer func() { _ = dss.Close() }()
	dClient := mcp.NewClient(&mcp.Implementation{Name: "default-ui-client", Version: "1.0.0"}, nil)
	dcs, err := dClient.Connect(ctx, dt2, nil)
	if err != nil {
		t.Fatalf("default client Connect: %v", err)
	}
	defer func() { _ = dcs.Close() }()
	t.Setenv("DREAMS_APP_HTML", "")
	dRes, err := dcs.ReadResource(ctx, &mcp.ReadResourceParams{URI: mcpserver.AppResourceURI})
	if err != nil {
		t.Fatalf("ReadResource default embedded UI: %v", err)
	}
	if len(dRes.Contents) != 1 || !strings.Contains(dRes.Contents[0].Text, "<html") {
		t.Errorf("embedded ui.AppHTML did not look like HTML (len=%d)", len(dRes.Contents[0].Text))
	}
}

func TestAppToolsEndToEnd(t *testing.T) {
	base := t.TempDir()
	okfDir := filepath.Join(base, "dreams")
	brainDir := filepath.Join(base, "brain")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	if err := os.MkdirAll(brainDir, 0o700); err != nil {
		t.Fatalf("mkdir brain: %v", err)
	}

	// Seed an insight and a graveyard card.
	if err := okf.WriteDoc(okfDir, "insights/clean-writes.md", okf.CardMeta{
		Type: "insight", Origin: "internal", Title: "Clean Writes", Description: "Use atomic write.", WhenToRead: "Writing files.", Status: "active", Score: 110, Territories: []string{"dreams"},
	}, "# Clean Writes\n\nBody."); err != nil {
		t.Fatalf("write insight: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "graveyard/old-pattern.md", okf.CardMeta{
		Type: "insight", Origin: "internal", Title: "Old Pattern", Description: "Retired.", Status: "graveyard", Score: 0, Territories: []string{"dreams"},
	}, "# Old Pattern\n\nRetired body."); err != nil {
		t.Fatalf("write graveyard: %v", err)
	}

	_, cs, cleanup := connectTestServer(t, okfDir, brainDir)
	defer cleanup()
	ctx := context.Background()

	// 1. open_dreams with empty args {} (must not leak debug init_caps).
	openRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "open_dreams", Arguments: map[string]any{}})
	if err != nil || openRes.IsError {
		t.Fatalf("open_dreams failed: err=%v res=%+v", err, openRes)
	}
	if openRaw, _ := json.Marshal(openRes.Content); strings.Contains(string(openRaw), "init_caps") {
		t.Fatalf("open_dreams leaked debug init_caps: %s", string(openRaw))
	}

	// 2. app_get_routine + app_save_routine (canonical "pipeline" key, no legacy "routine" alias).
	getRout, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_get_routine", Arguments: map[string]any{}})
	if err != nil || getRout.IsError {
		t.Fatalf("app_get_routine failed: err=%v res=%+v", err, getRout)
	}
	if getRoutRaw, _ := json.Marshal(getRout.StructuredContent); !strings.Contains(string(getRoutRaw), `"pipeline":`) || strings.Contains(string(getRoutRaw), `"routine":`) {
		t.Fatalf("app_get_routine unexpected JSON keys: %s", string(getRoutRaw))
	}
	cfg := engine.DefaultPipelineConfig()
	cfg.Steps[0].Enabled = false
	saveRout, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_save_routine",
		Arguments: map[string]any{"pipeline": cfg},
	})
	if err != nil || saveRout.IsError {
		t.Fatalf("app_save_routine failed: err=%v res=%+v", err, saveRout)
	}
	if saveRoutRaw, _ := json.Marshal(saveRout.StructuredContent); !strings.Contains(string(saveRoutRaw), `"pipeline":`) || strings.Contains(string(saveRoutRaw), `"routine":`) {
		t.Fatalf("app_save_routine unexpected JSON keys: %s", string(saveRoutRaw))
	}

	// 3. app_list_memory + app_read_card (including raw frontmatter + body) + app_revive_card.
	listRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_list_memory",
		Arguments: map[string]any{"kind": "insights"},
	})
	if err != nil || listRes.IsError {
		t.Fatalf("app_list_memory failed: err=%v res=%+v", err, listRes)
	}
	if listRaw, _ := json.Marshal(listRes.StructuredContent); !strings.Contains(string(listRaw), `"rel_path":"insights/clean-writes.md"`) || strings.Contains(string(listRaw), `"path":`) {
		t.Fatalf("app_list_memory unexpected JSON keys: %s", string(listRaw))
	}
	readRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_read_card",
		Arguments: map[string]any{"path": "insights/clean-writes.md"},
	})
	if err != nil || readRes.IsError {
		t.Fatalf("app_read_card failed: err=%v res=%+v", err, readRes)
	}
	readRaw, _ := json.Marshal(readRes.StructuredContent)
	var readOut mcpserver.ReadCardOutput
	if err := json.Unmarshal(readRaw, &readOut); err != nil {
		t.Fatalf("unmarshal app_read_card output: %v", err)
	}
	if !strings.HasPrefix(readOut.Raw, "---\n") || !strings.Contains(readOut.Raw, "title: Clean Writes") || !strings.Contains(readOut.Raw, "# Clean Writes") {
		t.Fatalf("app_read_card raw missing frontmatter or body: %q", readOut.Raw)
	}

	revRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_revive_card",
		Arguments: map[string]any{"slug": "old-pattern"},
	})
	if err != nil || revRes.IsError {
		t.Fatalf("app_revive_card failed: err=%v res=%+v", err, revRes)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "insights", "old-pattern.md")); err != nil {
		t.Fatalf("revived insight missing: %v", err)
	}

	// 4. app_get_stats + app_get_settings + app_get_app_config
	statsRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_get_stats",
		Arguments: map[string]any{"days": 30, "harvest": false},
	})
	if err != nil || statsRes.IsError {
		t.Fatalf("app_get_stats failed: err=%v res=%+v", err, statsRes)
	}

	settingsRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_get_settings",
		Arguments: map[string]any{},
	})
	if err != nil || settingsRes.IsError {
		t.Fatalf("app_get_settings failed: err=%v res=%+v", err, settingsRes)
	}
	if setRaw, _ := json.Marshal(settingsRes.StructuredContent); !strings.Contains(string(setRaw), `"env_path":`) || !strings.Contains(string(setRaw), `"auth":`) {
		t.Fatalf("app_get_settings missing expected auth.SettingsPayload keys: %s", string(setRaw))
	}

	cfgRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_get_app_config",
		Arguments: map[string]any{},
	})
	if err != nil || cfgRes.IsError {
		t.Fatalf("app_get_app_config failed: err=%v res=%+v", err, cfgRes)
	}
	if cfgRaw, _ := json.Marshal(cfgRes.StructuredContent); !strings.Contains(string(cfgRaw), `"schedule_backend":`) ||
		!strings.Contains(string(cfgRaw), `"config":`) ||
		strings.Contains(string(cfgRaw), `"binary_path":`) ||
		strings.Contains(string(cfgRaw), `"root_sessions":`) ||
		strings.Contains(string(cfgRaw), `"manifest_present":`) ||
		strings.Contains(string(cfgRaw), `"has_manifest":`) {
		t.Fatalf("app_get_app_config unexpected JSON keys: %s", string(cfgRaw))
	}

	// 5. app_run_step (dry-run map) + app_list_jobs + app_job_status + app_cancel_job
	runRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_run_step",
		Arguments: map[string]any{"step": "map", "dry_run": true},
	})
	if err != nil || runRes.IsError {
		t.Fatalf("app_run_step failed: err=%v res=%+v", err, runRes)
	}
	var runOut mcpserver.RunStepOutput
	runRaw, _ := json.Marshal(runRes.StructuredContent)
	if err := json.Unmarshal(runRaw, &runOut); err != nil {
		t.Fatalf("unmarshal app_run_step output: %v", err)
	}
	if runOut.RunID == "" || runOut.Job == nil || runOut.Job.ID != runOut.RunID {
		t.Fatalf("expected run_id and job snapshot in app_run_step output, got: %s", string(runRaw))
	}
	if runOut.Message != "Starting map" || runOut.StartedAt == "" || runOut.Job.Stage != "map" || runOut.Job.Meta["message"] != "Starting map" {
		t.Fatalf("expected synchronous message/started_at/stage/meta on frame 0, got: %s", string(runRaw))
	}

	// Poll via app_job_status until completed (should finish almost instantly).
	pollJob := func(jobID string) jobs.Snapshot {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			stRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
				Name:      "app_job_status",
				Arguments: map[string]any{"id": jobID},
			})
			if err != nil || stRes.IsError {
				t.Fatalf("app_job_status(%s) failed: err=%v res=%+v", jobID, err, stRes)
			}
			var snap jobs.Snapshot
			raw, _ := json.Marshal(stRes.StructuredContent)
			if err := json.Unmarshal(raw, &snap); err != nil {
				t.Fatalf("unmarshal app_job_status(%s): %v", jobID, err)
			}
			if snap.State != jobs.StateRunning {
				return snap
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for job %s to finish", jobID)
		return jobs.Snapshot{}
	}

	jobSnap := pollJob(runOut.RunID)
	if jobSnap.State != jobs.StateSucceeded || len(jobSnap.Logs) == 0 {
		t.Fatalf("expected succeeded job with logs from app_job_status, got: %+v", jobSnap)
	}

	// app_list_jobs returns log-free summaries (Logs == nil).
	listJobsRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_list_jobs", Arguments: map[string]any{}})
	if err != nil || listJobsRes.IsError {
		t.Fatalf("app_list_jobs failed: err=%v res=%+v", err, listJobsRes)
	}
	var listJobsOut mcpserver.ListJobsOutput
	ljRaw, _ := json.Marshal(listJobsRes.StructuredContent)
	if err := json.Unmarshal(ljRaw, &listJobsOut); err != nil {
		t.Fatalf("unmarshal app_list_jobs: %v", err)
	}
	if len(listJobsOut.Jobs) == 0 || listJobsOut.Jobs[0].ID != runOut.RunID {
		t.Fatalf("expected job %q in app_list_jobs, got %+v", runOut.RunID, listJobsOut.Jobs)
	}
	if listJobsOut.Jobs[0].Logs != nil {
		t.Fatalf("expected app_list_jobs summaries to have Logs == nil, got %d log entries", len(listJobsOut.Jobs[0].Logs))
	}

	// app_job_status and app_cancel_job return IsError on unknown job ID.
	missingJobRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_job_status",
		Arguments: map[string]any{"id": "job-does-not-exist"},
	})
	if err != nil || missingJobRes == nil || !missingJobRes.IsError {
		t.Fatalf("expected IsError for unknown job id in app_job_status, got err=%v res=%+v", err, missingJobRes)
	}
	cancelUnknownRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_cancel_job",
		Arguments: map[string]any{"id": "job-does-not-exist"},
	})
	if err != nil || cancelUnknownRes == nil || !cancelUnknownRes.IsError {
		t.Fatalf("expected IsError for unknown job id in app_cancel_job, got err=%v res=%+v", err, cancelUnknownRes)
	}

	// app_cancel_job on a finished job returns its final snapshot without error.
	cancelJobRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_cancel_job",
		Arguments: map[string]any{"id": runOut.RunID},
	})
	if err != nil || cancelJobRes.IsError {
		t.Fatalf("app_cancel_job on finished job failed: err=%v res=%+v", err, cancelJobRes)
	}

	// 6. app_run_step with step="nap" (dry-run)
	napRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_run_step",
		Arguments: map[string]any{"step": "nap", "dry_run": true},
	})
	if err != nil || napRes.IsError {
		t.Fatalf("app_run_step(nap) failed: err=%v res=%+v", err, napRes)
	}
	var napOut mcpserver.RunStepOutput
	napRaw, _ := json.Marshal(napRes.StructuredContent)
	if err := json.Unmarshal(napRaw, &napOut); err != nil {
		t.Fatalf("unmarshal app_run_step(nap): %v", err)
	}
	napSnap := pollJob(napOut.RunID)
	if napSnap.State != jobs.StateSucceeded {
		t.Fatalf("expected nap job to succeed, got: %+v", napSnap)
	}

	// 7. app_set_schedule enable and disable (canonical schedule_configured key, no legacy configured alias).
	schedOn, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_set_schedule",
		Arguments: map[string]any{"enabled": true, "hour": 3, "minute": 30},
	})
	if err != nil || schedOn.IsError {
		t.Fatalf("app_set_schedule(enable) failed: err=%v res=%+v", err, schedOn)
	}
	if schedRaw, _ := json.Marshal(schedOn.StructuredContent); !strings.Contains(string(schedRaw), `"schedule_configured":true`) ||
		!strings.Contains(string(schedRaw), `"schedule_needs_repair":false`) ||
		!strings.Contains(string(schedRaw), `"schedule_exit_code":0`) ||
		strings.Contains(string(schedRaw), `"configured":`) {
		t.Fatalf("app_set_schedule unexpected JSON keys: %s", string(schedRaw))
	}
	schedOff, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_set_schedule",
		Arguments: map[string]any{"enabled": false},
	})
	if err != nil || schedOff.IsError {
		t.Fatalf("app_set_schedule(disable) failed: err=%v res=%+v", err, schedOff)
	}

	// 8. app_list_skill_drafts (candidate before draft), app_preview_skill (persists 0600 draft), app_discard_skill_draft.
	listDrafts1, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_list_skill_drafts", Arguments: map[string]any{}})
	if err != nil || listDrafts1.IsError {
		t.Fatalf("app_list_skill_drafts (initial) failed: err=%v res=%+v", err, listDrafts1)
	}
	ld1Raw, _ := json.Marshal(listDrafts1.StructuredContent)
	if !strings.Contains(string(ld1Raw), `"clean-writes"`) {
		t.Fatalf("expected clean-writes in candidates: %s", string(ld1Raw))
	}

	prevRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_preview_skill",
		Arguments: map[string]any{"slug": "clean-writes"},
	})
	if err != nil || prevRes.IsError {
		t.Fatalf("app_preview_skill failed: err=%v res=%+v", err, prevRes)
	}
	prevRaw, _ := json.Marshal(prevRes.StructuredContent)
	if !strings.Contains(string(prevRaw), `"skill_name":"atomic-file-writes"`) {
		t.Fatalf("unexpected skill preview: %s", string(prevRaw))
	}
	draftInfo, err := os.Stat(filepath.Join(okfDir, "skill_drafts", "clean-writes.json"))
	if err != nil {
		t.Fatalf("stat persisted skill draft: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := draftInfo.Mode().Perm(); perm != 0o600 {
			t.Errorf("skill draft perm = %04o, want 0600", perm)
		}
	}

	revPrevRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "app_preview_skill",
		Arguments: map[string]any{
			"slug":           "clean-writes",
			"feedback":       "Make it shorter",
			"previous_draft": "# Old draft",
		},
	})
	if err != nil || revPrevRes.IsError {
		t.Fatalf("app_preview_skill revision failed: err=%v res=%+v", err, revPrevRes)
	}
	revPrevRaw, _ := json.Marshal(revPrevRes.StructuredContent)
	if !strings.Contains(string(revPrevRaw), "Revised skill") {
		t.Fatalf("expected revised summary, got: %s", string(revPrevRaw))
	}

	listDrafts2, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_list_skill_drafts", Arguments: map[string]any{}})
	if err != nil || listDrafts2.IsError {
		t.Fatalf("app_list_skill_drafts (after draft) failed: err=%v res=%+v", err, listDrafts2)
	}
	ld2Raw, _ := json.Marshal(listDrafts2.StructuredContent)
	if !strings.Contains(string(ld2Raw), `"atomic-file-writes"`) {
		t.Fatalf("expected saved draft in list: %s", string(ld2Raw))
	}

	discRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_discard_skill_draft",
		Arguments: map[string]any{"slug": "clean-writes"},
	})
	if err != nil || discRes.IsError {
		t.Fatalf("app_discard_skill_draft failed: err=%v res=%+v", err, discRes)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "skill_drafts", "clean-writes.json")); !os.IsNotExist(err) {
		t.Fatal("expected skill draft file to be deleted")
	}

	// 8b. app_dig_deeper runs grounded investigation and writes insights/deep-clean-writes.md with live logs.
	digRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_dig_deeper",
		Arguments: map[string]any{"rel_path": "insights/clean-writes.md", "focus": "ext4 durability"},
	})
	if err != nil || digRes.IsError {
		t.Fatalf("app_dig_deeper failed: err=%v res=%+v", err, digRes)
	}
	var digOut mcpserver.RunStepOutput
	digRaw, _ := json.Marshal(digRes.StructuredContent)
	if err := json.Unmarshal(digRaw, &digOut); err != nil {
		t.Fatalf("unmarshal app_dig_deeper output: %v", err)
	}
	digSnap := pollJob(digOut.RunID)
	digStatusRawBytes, _ := json.Marshal(digSnap)
	digStatusRaw := string(digStatusRawBytes)
	if digSnap.State != jobs.StateSucceeded || !strings.Contains(digStatusRaw, `"insights/deep-clean-writes.md"`) || len(digSnap.Logs) == 0 {
		t.Fatalf("unexpected dig_deeper job status: %s", digStatusRaw)
	}
	// app_get_routine cold-boot run_state reflects the completed dig_deeper run.
	routineAfterDig, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_get_routine", Arguments: map[string]any{}})
	if err != nil || routineAfterDig.IsError {
		t.Fatalf("app_get_routine(after dig) failed: err=%v res=%+v", err, routineAfterDig)
	}
	var routineOut mcpserver.GetRoutineOutput
	routineRaw, _ := json.Marshal(routineAfterDig.StructuredContent)
	if err := json.Unmarshal(routineRaw, &routineOut); err != nil {
		t.Fatalf("unmarshal app_get_routine: %v", err)
	}
	if routineOut.RunState.Status != "completed" || routineOut.RunState.ResultPath != "insights/deep-clean-writes.md" {
		t.Fatalf("expected completed dig_deeper in app_get_routine run_state, got: %+v", routineOut.RunState)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "insights", "deep-clean-writes.md")); err != nil {
		t.Fatalf("expected insights/deep-clean-writes.md on disk: %v", err)
	}

	// 8c. app_list_models (live + cached) and app_get_memory_graph
	modelsRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_list_models",
		Arguments: map[string]any{},
	})
	if err != nil || modelsRes.IsError {
		t.Fatalf("app_list_models failed: err=%v res=%+v", err, modelsRes)
	}
	modelsRaw, _ := json.Marshal(modelsRes.StructuredContent)
	if !strings.Contains(string(modelsRaw), `"gemini-4-neon"`) {
		t.Fatalf("unexpected models response: %s", string(modelsRaw))
	}

	graphRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_get_memory_graph",
		Arguments: map[string]any{},
	})
	if err != nil || graphRes.IsError {
		t.Fatalf("app_get_memory_graph failed: err=%v res=%+v", err, graphRes)
	}
	graphRaw, _ := json.Marshal(graphRes.StructuredContent)
	if !strings.Contains(string(graphRaw), `"clean-writes"`) || !strings.Contains(string(graphRaw), `"projects_dir"`) {
		t.Fatalf("unexpected graph response: %s", string(graphRaw))
	}

	// 9. app_save_settings persists 0600 config.json and hot-reloads app preferences (Layer 1 auth is strictly host-owned).
	saveSetRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "app_save_settings",
		Arguments: map[string]any{
			"default_model":        "gemini-4-neon",
			"skill_preview_prompt": "Custom plain-English skill prompt.",
		},
	})
	if err != nil || saveSetRes.IsError {
		t.Fatalf("app_save_settings failed: err=%v res=%+v", err, saveSetRes)
	}
	rawSettings, _ := json.Marshal(saveSetRes.StructuredContent)
	if !strings.Contains(string(rawSettings), `"default_model":"gemini-4-neon"`) {
		t.Fatalf("app_save_settings missing saved default_model: %s", string(rawSettings))
	}
	cfgInfo, err := os.Stat(filepath.Join(okfDir, "config.json"))
	if err != nil {
		t.Fatalf("stat config.json: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := cfgInfo.Mode().Perm(); perm != 0o600 {
			t.Errorf("config.json perm = %04o, want 0600", perm)
		}
	}
	// Saving non-secret settings must keep the existing LLM client and models cache warm.
	modelsAfterSave, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_list_models",
		Arguments: map[string]any{},
	})
	if err != nil || modelsAfterSave.IsError {
		t.Fatalf("app_list_models after save_settings failed: err=%v res=%+v", err, modelsAfterSave)
	}
	if mRaw, _ := json.Marshal(modelsAfterSave.StructuredContent); !strings.Contains(string(mRaw), `"cached":true`) {
		t.Fatalf("expected models cache to stay warm after app_save_settings, got: %s", string(mRaw))
	}

	// 10. app_delete_card moves active card to graveyard, and app_delete_all empties graveyard permanently.
	delRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_delete_card",
		Arguments: map[string]any{"rel_path": "insights/clean-writes.md"},
	})
	if err != nil || delRes.IsError {
		t.Fatalf("app_delete_card failed: err=%v res=%+v", err, delRes)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "graveyard", "clean-writes.md")); err != nil {
		t.Fatalf("expected clean-writes.md in graveyard: %v", err)
	}

	delAllRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_delete_all",
		Arguments: map[string]any{"kind": "graveyard"},
	})
	if err != nil || delAllRes.IsError {
		t.Fatalf("app_delete_all(graveyard) failed: err=%v res=%+v", err, delAllRes)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "graveyard", "clean-writes.md")); !os.IsNotExist(err) {
		t.Fatal("expected graveyard to be permanently emptied")
	}
}

func TestServer_AuthSetupTools(t *testing.T) {
	isolateTestEnv(t)
	pluginData := t.TempDir()
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	probeFail := false
	srv, err := mcpserver.New(mcpserver.Config{
		OKFDir:    okfDir,
		BrainDir:  brainDir,
		DataDir:   pluginData,
		LLM:       fakeSkillLLM{},
		CmdRunner: noopCmdRunner{},
		AuthProvider: auth.StaticProvider{
			Classifier: auth.ClassifyGemini,
			Prober: func(_ context.Context, _ auth.Snapshot) error {
				if probeFail {
					return errors.New("API key was rejected (HTTP 401 Unauthorized)")
				}
				return nil
			},
		},
	})
	if err != nil {
		t.Fatalf("mcpserver.New: %v", err)
	}
	defer srv.Close()
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	if _, err := srv.MCPServer().Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := newUITestClient("test-client")
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer func() { _ = cs.Close() }()

	// 1. Before .env exists, env_exists is false and app_refresh_auth returns an error result.
	initRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_get_settings", Arguments: map[string]any{}})
	if err != nil || initRes.IsError {
		t.Fatalf("app_get_settings failed: err=%v res=%+v", err, initRes)
	}
	initRaw, _ := json.Marshal(initRes.StructuredContent)
	if !strings.Contains(string(initRaw), `"env_exists":false`) {
		t.Fatalf("expected env_exists:false before setup, got: %s", string(initRaw))
	}
	missingRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_refresh_auth",
		Arguments: map[string]any{"expected_backend": "gemini_api"},
	})
	if err == nil && (missingRes == nil || !missingRes.IsError) {
		t.Fatalf("expected error when .env is missing, got res=%+v", missingRes)
	}

	// 2. Missing project fails fast.
	badRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_configure_enterprise_auth",
		Arguments: map[string]any{"project": "   "},
	})
	if err == nil && (badRes == nil || !badRes.IsError) {
		t.Fatalf("expected error for blank project, got res=%+v", badRes)
	}

	// 3. Configure Enterprise auth writes .env (0600) and reports env_exists:true.
	entRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_configure_enterprise_auth",
		Arguments: map[string]any{"project": "test-gcp-proj", "location": "global"},
	})
	if err != nil || entRes.IsError {
		t.Fatalf("app_configure_enterprise_auth failed: err=%v res=%+v", err, entRes)
	}
	entRaw, _ := json.Marshal(entRes.StructuredContent)
	if !strings.Contains(string(entRaw), `"env_exists":true`) {
		t.Fatalf("expected env_exists:true after enterprise setup, got: %s", string(entRaw))
	}
	envPath := filepath.Join(pluginData, ".env")
	info, err := os.Stat(envPath)
	if err != nil {
		t.Fatalf("stat .env: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf(".env perm = %04o, want 0600", perm)
		}
	}

	// 3b. Testing Enterprise auth via app_refresh_auth verifies live connectivity.
	entTestRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_refresh_auth",
		Arguments: map[string]any{"expected_backend": "gemini_enterprise"},
	})
	if err != nil || entTestRes.IsError {
		t.Fatalf("app_refresh_auth(gemini_enterprise) failed: err=%v res=%+v", err, entTestRes)
	}

	// 4. Refreshing API key mode while .env is still configured for Enterprise MUST return an error.
	mismatchRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_refresh_auth",
		Arguments: map[string]any{"expected_backend": "gemini_api"},
	})
	if err == nil && (mismatchRes == nil || !mismatchRes.IsError) {
		t.Fatalf("expected error when refreshing API key against Enterprise .env, got res=%+v", mismatchRes)
	}

	// 5. Invalid API key fails live probe and returns a clean secret-free error.
	if err := os.WriteFile(envPath, []byte("GOOGLE_GENAI_USE_ENTERPRISE=false\nGEMINI_API_KEY=test-leaked-probe-secret\n"), 0o600); err != nil {
		t.Fatalf("write api key .env: %v", err)
	}
	probeFail = true
	invalidKeyRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_refresh_auth",
		Arguments: map[string]any{"expected_backend": "gemini_api"},
	})
	if err == nil && (invalidKeyRes == nil || !invalidKeyRes.IsError) {
		t.Fatalf("expected error for invalid API key, got res=%+v", invalidKeyRes)
	}
	if invalidKeyRes != nil {
		rawErr, _ := json.Marshal(invalidKeyRes.Content)
		if strings.Contains(string(rawErr), "test-leaked-probe-secret") {
			t.Fatalf("probeAuth leaked secret in error response: %s", string(rawErr))
		}
		if !strings.Contains(string(rawErr), "HTTP 401") {
			t.Fatalf("expected classified HTTP 401 error response, got: %s", string(rawErr))
		}
	}

	// 6. Valid API key passes live probe and reloads live auth.
	probeFail = false
	refRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_refresh_auth",
		Arguments: map[string]any{"expected_backend": "gemini_api"},
	})
	if err != nil || refRes.IsError {
		t.Fatalf("app_refresh_auth failed: err=%v res=%+v", err, refRes)
	}
	refRaw, _ := json.Marshal(refRes.StructuredContent)
	if !strings.Contains(string(refRaw), `"configured":true`) || !strings.Contains(string(refRaw), `"backend":"gemini_api"`) {
		t.Fatalf("expected live gemini_api auth after refresh, got: %s", string(refRaw))
	}

	// 7. External on-disk .env edit invalidates app_list_models cache and updates app_get_app_config live.
	m1, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_list_models", Arguments: map[string]any{}})
	if err != nil || m1.IsError {
		t.Fatalf("app_list_models #1 failed: err=%v res=%+v", err, m1)
	}
	m2, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_list_models", Arguments: map[string]any{}})
	if err != nil || m2.IsError {
		t.Fatalf("app_list_models #2 failed: err=%v res=%+v", err, m2)
	}
	if raw, _ := json.Marshal(m2.StructuredContent); !strings.Contains(string(raw), `"cached":true`) {
		t.Fatalf("expected cached models on repeat call, got: %s", string(raw))
	}
	if err := os.WriteFile(envPath, []byte("GOOGLE_GENAI_USE_ENTERPRISE=false\nGEMINI_API_KEY=externally-rotated-key\n"), 0o600); err != nil {
		t.Fatalf("external .env edit: %v", err)
	}
	m3, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_list_models", Arguments: map[string]any{}})
	if err != nil || m3.IsError {
		t.Fatalf("app_list_models #3 after external edit failed: err=%v res=%+v", err, m3)
	}
	if raw, _ := json.Marshal(m3.StructuredContent); strings.Contains(string(raw), `"cached":true`) {
		t.Fatalf("expected external .env edit to invalidate models cache, got: %s", string(raw))
	}
	// Removing .env externally is picked up immediately by app_get_app_config (via setup.Check).
	if err := os.Remove(envPath); err != nil {
		t.Fatalf("remove .env: %v", err)
	}
	cfgAfterRemove, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_get_app_config", Arguments: map[string]any{}})
	if err != nil || cfgAfterRemove.IsError {
		t.Fatalf("app_get_app_config after .env removal failed: err=%v res=%+v", err, cfgAfterRemove)
	}
	if raw, _ := json.Marshal(cfgAfterRemove.StructuredContent); !strings.Contains(string(raw), `"ok":false`) {
		t.Fatalf("expected app_get_app_config to reflect removed .env immediately, got: %s", string(raw))
	}
}

func TestServer_RejectsAppToolsWithoutUICapability(t *testing.T) {
	isolateTestEnv(t)
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	srv, err := mcpserver.New(mcpserver.Config{
		OKFDir:    okfDir,
		BrainDir:  brainDir,
		DataDir:   t.TempDir(),
		LLM:       fakeSkillLLM{},
		AppHTML:   "<html><body>Test</body></html>",
		CmdRunner: noopCmdRunner{},
		InstallSchedule: func(hour, minute int, okfDir, binPath, dataDir string) (string, error) {
			return "ok", nil
		},
		UninstallSchedule: func(binPath string) (string, error) {
			return "ok", nil
		},
	})
	if err != nil {
		t.Fatalf("mcpserver.New: %v", err)
	}
	defer srv.Close()

	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	srvSess, err := srv.MCPServer().Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer func() { _ = srvSess.Close() }()

	// Plain client without io.modelcontextprotocol/ui capability.
	plainClient := mcp.NewClient(&mcp.Implementation{Name: "plain-model-client", Version: "1.0.0"}, nil)
	cs, err := plainClient.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer func() { _ = cs.Close() }()

	// Model-visible open_dreams MUST remain callable without the UI extension.
	openRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "open_dreams", Arguments: map[string]any{}})
	if err != nil || openRes.IsError {
		t.Fatalf("open_dreams should succeed without UI capability: err=%v res=%+v", err, openRes)
	}

	// App-only tools MUST be rejected.
	appCalls := []struct {
		name string
		args map[string]any
	}{
		{"app_configure_enterprise_auth", map[string]any{"project": "p1"}},
		{"app_refresh_auth", map[string]any{}},
		{"app_get_app_config", map[string]any{}},
		{"app_list_jobs", map[string]any{}},
		{"app_job_status", map[string]any{"id": "job-1"}},
		{"app_cancel_job", map[string]any{"id": "job-1"}},
		{"app_delete_card", map[string]any{"rel_path": "insights/foo.md"}},
		{"app_delete_all", map[string]any{"kind": "graveyard"}},
		{"app_set_schedule", map[string]any{"enabled": false}},
		{"app_save_settings", map[string]any{"default_model": "gemini-4-neon"}},
		{"app_get_settings", map[string]any{}},
		{"app_get_routine", map[string]any{}},
		{"app_save_routine", map[string]any{"routine": engine.DefaultPipelineConfig()}},
		{"app_run_step", map[string]any{"step": "map", "dry_run": true}},
		{"app_list_memory", map[string]any{}},
		{"app_read_card", map[string]any{"path": "insights/foo.md"}},
		{"app_revive_card", map[string]any{"slug": "foo"}},
		{"app_get_stats", map[string]any{"harvest": false}},
		{"app_preview_skill", map[string]any{"slug": "foo"}},
		{"app_list_skill_drafts", map[string]any{}},
		{"app_discard_skill_draft", map[string]any{"slug": "foo"}},
		{"app_list_models", map[string]any{}},
		{"app_test_model", map[string]any{"model": "gemini-4-neon"}},
		{"app_dig_deeper", map[string]any{"rel_path": "insights/foo.md"}},
		{"app_combine_cards", map[string]any{"rel_paths": []string{"insights/a.md", "insights/b.md"}}},
		{"app_mark_skill_promoted", map[string]any{"slug": "foo"}},
		{"app_get_memory_graph", map[string]any{}},
	}
	for _, tc := range appCalls {
		res, callErr := cs.CallTool(ctx, &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
		if callErr != nil {
			t.Errorf("expected %s to return tool ErrorResult (err==nil, IsError==true), got protocol error: %v", tc.name, callErr)
		} else if res == nil || !res.IsError {
			t.Errorf("expected %s to be rejected with IsError==true without io.modelcontextprotocol/ui capability, got res=%+v", tc.name, res)
		}
	}

	// Client advertising io.modelcontextprotocol/ui via Experimental MUST be accepted.
	st2, ct2 := mcp.NewInMemoryTransports()
	srvSess2, err := srv.MCPServer().Connect(ctx, st2, nil)
	if err != nil {
		t.Fatalf("server connect 2: %v", err)
	}
	defer func() { _ = srvSess2.Close() }()
	expClient := mcp.NewClient(&mcp.Implementation{Name: "experimental-ui-client", Version: "1.0.0"}, &mcp.ClientOptions{
		Capabilities: &mcp.ClientCapabilities{
			Experimental: map[string]any{"io.modelcontextprotocol/ui": map[string]any{}},
		},
	})
	cs2, err := expClient.Connect(ctx, ct2, nil)
	if err != nil {
		t.Fatalf("exp client connect: %v", err)
	}
	defer func() { _ = cs2.Close() }()

	okRes, err := cs2.CallTool(ctx, &mcp.CallToolParams{Name: "app_get_settings", Arguments: map[string]any{}})
	if err != nil || okRes.IsError {
		t.Fatalf("expected Experimental io.modelcontextprotocol/ui client to succeed: err=%v res=%+v", err, okRes)
	}

	// Restricted projects_dir must be rejected by app_save_settings, while worktrees dir is allowed.
	for _, badDir := range []string{"/etc", "~/.ssh", `C:\Windows`, "/tmp/bad\x00dir"} {
		badRes, badErr := cs2.CallTool(ctx, &mcp.CallToolParams{
			Name:      "app_save_settings",
			Arguments: map[string]any{"projects_dir": badDir},
		})
		if badErr == nil && (badRes == nil || !badRes.IsError) {
			t.Errorf("expected app_save_settings to reject projects_dir=%q", badDir)
		}
	}
	goodRes, goodErr := cs2.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_save_settings",
		Arguments: map[string]any{"projects_dir": "~/.gemini/antigravity/worktrees"},
	})
	if goodErr != nil || goodRes.IsError {
		t.Fatalf("expected ~/.gemini/antigravity/worktrees to be accepted: err=%v res=%+v", goodErr, goodRes)
	}

	// Invalid slugs must be explicitly rejected without silent slugify fallback.
	for _, badSlug := range []string{"../escape", "a/b", `a\b`, "bad\x00slug"} {
		r1, e1 := cs2.CallTool(ctx, &mcp.CallToolParams{Name: "app_discard_skill_draft", Arguments: map[string]any{"slug": badSlug}})
		if e1 == nil && (r1 == nil || !r1.IsError) {
			t.Errorf("expected app_discard_skill_draft(%q) to fail", badSlug)
		}
		r2, e2 := cs2.CallTool(ctx, &mcp.CallToolParams{Name: "app_mark_skill_promoted", Arguments: map[string]any{"slug": badSlug}})
		if e2 == nil && (r2 == nil || !r2.IsError) {
			t.Errorf("expected app_mark_skill_promoted(%q) to fail", badSlug)
		}
	}
}

func TestServer_OpenDreamsTabsSettingsStoreAndFreshness(t *testing.T) {
	isolateTestEnv(t)
	base := t.TempDir()
	okfDir := filepath.Join(base, "dreams")
	brainDir := filepath.Join(base, "brain")
	dataDir := filepath.Join(base, "plugin_data")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	if err := os.MkdirAll(brainDir, 0o700); err != nil {
		t.Fatalf("mkdir brain: %v", err)
	}

	// Seed an episode and an insight referencing it.
	if err := okf.WriteDoc(okfDir, "episodes/20261210_ep1.md", okf.CardMeta{
		Type: "episode", Title: "Episode One", Description: "Grounded episode.", Status: "active", Territories: []string{"dreams"},
	}, "# Episode One\n\nBody."); err != nil {
		t.Fatalf("write episode: %v", err)
	}
	if err := okf.WriteDoc(okfDir, "insights/grounded-card.md", okf.CardMeta{
		Type: "insight", Origin: "internal", Title: "Grounded Card", Description: "Has supporting episode.", Status: "active", Score: 85, Territories: []string{"dreams"},
		Generated: &okf.GeneratedInfo{At: "2026-12-10T04:00:00Z", By: "dream/associative"},
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: "20261210_ep1", Date: "2026-12-10", Evidence: "direct", Territory: "dreams", Takeaway: "Confirmed behavior"},
		},
	}, "# Grounded Card\n\nBody."); err != nil {
		t.Fatalf("write insight: %v", err)
	}

	// Seed .run_state.json and pipeline.json (with pipeline step newer than run_state).
	if err := engine.SaveRunState(okfDir, engine.RunState{
		RunID:      "run-older",
		Step:       "map",
		Status:     "completed",
		Message:    "Mapped 2 episodes",
		StartedAt:  "2026-12-18T03:00:00Z",
		FinishedAt: "2026-12-18T03:01:00Z",
	}); err != nil {
		t.Fatalf("SaveRunState: %v", err)
	}
	if err := engine.UpdateStepLastRun(okfDir, engine.StepAssociative, engine.StepLastRun{
		At:      "2026-12-19T03:05:00Z",
		Status:  "completed",
		Summary: "Updated 4 insights",
	}); err != nil {
		t.Fatalf("UpdateStepLastRun: %v", err)
	}

	ctx := context.Background()
	startClient := func() (*mcpserver.Server, *mcp.ClientSession, func()) {
		srv, err := mcpserver.New(mcpserver.Config{
			OKFDir:    okfDir,
			BrainDir:  brainDir,
			DataDir:   dataDir,
			LLM:       fakeSkillLLM{},
			AppHTML:   "<html><body>Test</body></html>",
			CmdRunner: noopCmdRunner{},
			InstallSchedule: func(hour, minute int, okfDir, binPath, dataDir string) (string, error) {
				return "ok", nil
			},
			UninstallSchedule: func(binPath string) (string, error) {
				return "ok", nil
			},
		})
		if err != nil {
			t.Fatalf("mcpserver.New: %v", err)
		}
		t1, t2 := mcp.NewInMemoryTransports()
		srvSess, err := srv.MCPServer().Connect(ctx, t1, nil)
		if err != nil {
			srv.Close()
			t.Fatalf("server connect: %v", err)
		}
		client := newUITestClient("test-v024-client")
		cs, err := client.Connect(ctx, t2, nil)
		if err != nil {
			_ = srvSess.Close()
			srv.Close()
			t.Fatalf("client connect: %v", err)
		}
		return srv, cs, func() {
			_ = cs.Close()
			_ = srvSess.Close()
			srv.Close()
		}
	}

	_, cs, cleanup := startClient()

	// 1. open_dreams tab & Atlas view routing & defaults.
	openCases := []struct {
		name     string
		args     map[string]any
		wantTab  string
		wantView string
	}{
		{"empty defaults to insights", map[string]any{}, "insights", ""},
		{"legacy memory maps to insights", map[string]any{"tab": "memory"}, "insights", ""},
		{"explicit routine", map[string]any{"tab": "routine"}, "routine", ""},
		{"explicit episodes", map[string]any{"tab": "episodes"}, "episodes", ""},
		{"explicit atlas", map[string]any{"tab": "atlas"}, "atlas", ""},
		{"explicit atlas tree", map[string]any{"tab": "atlas", "view": "tree"}, "atlas", "tree"},
		{"explicit atlas cosmos", map[string]any{"tab": "atlas", "view": "cosmos"}, "atlas", "cosmos"},
		{"explicit atlas list", map[string]any{"tab": "atlas", "view": "list"}, "atlas", "list"},
		{"view cosmos infers atlas tab", map[string]any{"view": "cosmos"}, "atlas", "cosmos"},
		{"view ignored on non-atlas tab", map[string]any{"tab": "insights", "view": "tree"}, "insights", ""},
		{"explicit graveyard", map[string]any{"tab": "graveyard"}, "graveyard", ""},
		{"explicit skills", map[string]any{"tab": "skills"}, "skills", ""},
		{"card episodes routes to episodes", map[string]any{"card": "episodes/20261210_ep1.md"}, "episodes", ""},
		{"card atlas routes to atlas", map[string]any{"card": "atlas/dreams.md"}, "atlas", ""},
		{"card graveyard routes to graveyard", map[string]any{"card": "graveyard/old-card.md"}, "graveyard", ""},
		{"card insights routes to insights", map[string]any{"card": "insights/grounded-card.md"}, "insights", ""},
	}
	for _, tc := range openCases {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "open_dreams", Arguments: tc.args})
		if err != nil || res.IsError {
			t.Fatalf("open_dreams (%s) failed: err=%v res=%+v", tc.name, err, res)
		}
		var out mcpserver.OpenDreamsOutput
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal open_dreams (%s): %v", tc.name, err)
		}
		if out.Tab != tc.wantTab || out.View != tc.wantView {
			t.Errorf("open_dreams (%s) = (tab=%q, view=%q), want (%q, %q)", tc.name, out.Tab, out.View, tc.wantTab, tc.wantView)
		}
	}

	// 2. app_list_memory and app_read_card expose timestamps and supporting_episodes.
	listRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_list_memory", Arguments: map[string]any{"kind": "insights"}})
	if err != nil || listRes.IsError {
		t.Fatalf("app_list_memory failed: err=%v res=%+v", err, listRes)
	}
	var listOut mcpserver.ListMemoryOutput
	lRaw, _ := json.Marshal(listRes.StructuredContent)
	if err := json.Unmarshal(lRaw, &listOut); err != nil {
		t.Fatalf("unmarshal app_list_memory: %v", err)
	}
	if len(listOut.Cards) != 1 || listOut.Cards[0].GeneratedAt != "2026-12-10T04:00:00Z" || listOut.Cards[0].UpdatedAt == "" || listOut.Cards[0].EpisodeCount != 1 || len(listOut.Cards[0].SupportingEpisodes) != 1 || listOut.Cards[0].SupportingEpisodes[0].Title != "Episode One" {
		t.Fatalf("unexpected app_list_memory freshness/episodes: %+v", listOut.Cards)
	}

	readRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_read_card", Arguments: map[string]any{"path": "insights/grounded-card.md"}})
	if err != nil || readRes.IsError {
		t.Fatalf("app_read_card failed: err=%v res=%+v", err, readRes)
	}
	var readOut mcpserver.ReadCardOutput
	rRaw, _ := json.Marshal(readRes.StructuredContent)
	if err := json.Unmarshal(rRaw, &readOut); err != nil {
		t.Fatalf("unmarshal app_read_card: %v", err)
	}
	if readOut.GeneratedAt != "2026-12-10T04:00:00Z" || readOut.UpdatedAt == "" || len(readOut.SupportingEpisodes) != 1 || !readOut.SupportingEpisodes[0].Exists {
		t.Fatalf("unexpected app_read_card freshness/episodes: %+v", readOut)
	}

	// 3. AppConfigOutput last_run_* freshness picks freshest timestamp across .run_state.json and pipeline.json.
	cfgRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "app_get_app_config", Arguments: map[string]any{}})
	if err != nil || cfgRes.IsError {
		t.Fatalf("app_get_app_config failed: err=%v res=%+v", err, cfgRes)
	}
	var cfgOut mcpserver.AppConfigOutput
	cRaw, _ := json.Marshal(cfgRes.StructuredContent)
	if err := json.Unmarshal(cRaw, &cfgOut); err != nil {
		t.Fatalf("unmarshal app_get_app_config: %v", err)
	}
	if cfgOut.LastRunAt != "2026-12-19T03:05:00Z" || cfgOut.LastRunStatus != "completed" || cfgOut.LastRunStep != engine.StepAssociative || cfgOut.LastRunSummary != "Updated 4 insights" {
		t.Errorf("unexpected last_run_* fields: at=%q status=%q step=%q summary=%q", cfgOut.LastRunAt, cfgOut.LastRunStatus, cfgOut.LastRunStep, cfgOut.LastRunSummary)
	}
	wantSettingsPath := filepath.Join(dataDir, "settings.json")
	if cfgOut.SettingsPath != wantSettingsPath {
		t.Errorf("SettingsPath = %q, want %q", cfgOut.SettingsPath, wantSettingsPath)
	}

	// 4. mcp-app-kit/settings Global store round-trip + invalid theme_preference rejection.
	badThemeRes, badThemeErr := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "app_save_settings",
		Arguments: map[string]any{"theme_preference": "ultraviolet"},
	})
	if badThemeErr == nil && (badThemeRes == nil || !badThemeRes.IsError) {
		t.Fatalf("expected invalid theme_preference to be rejected, got res=%+v", badThemeRes)
	}

	saveRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "app_save_settings",
		Arguments: map[string]any{
			"theme_preference": "dark",
			"default_model":    "gemini-4-neon",
			"projects_dir":     "~/projects",
		},
	})
	if err != nil || saveRes.IsError {
		t.Fatalf("app_save_settings failed: err=%v res=%+v", err, saveRes)
	}
	var savedOut mcpserver.AppConfigOutput
	sRaw, _ := json.Marshal(saveRes.StructuredContent)
	if err := json.Unmarshal(sRaw, &savedOut); err != nil {
		t.Fatalf("unmarshal app_save_settings: %v", err)
	}
	if savedOut.ThemePreference != "dark" || savedOut.Config.ThemePreference != "dark" || savedOut.Config.DefaultModel != "gemini-4-neon" || savedOut.SettingsPath != wantSettingsPath {
		t.Errorf("unexpected saved AppConfigOutput: %+v", savedOut)
	}

	settingsInfo, err := os.Stat(wantSettingsPath)
	if err != nil {
		t.Fatalf("stat settings.json: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := settingsInfo.Mode().Perm(); perm != 0o600 {
			t.Errorf("settings.json perm = %04o, want 0600", perm)
		}
	}
	cleanup()

	// 5. Cold-booting a new server instance loads theme_preference and model prefs from ${PLUGIN_DATA}/settings.json.
	_, cs2, cleanup2 := startClient()
	defer cleanup2()
	cfgRes2, err := cs2.CallTool(ctx, &mcp.CallToolParams{Name: "app_get_app_config", Arguments: map[string]any{}})
	if err != nil || cfgRes2.IsError {
		t.Fatalf("app_get_app_config after restart failed: err=%v res=%+v", err, cfgRes2)
	}
	var cfgOut2 mcpserver.AppConfigOutput
	c2Raw, _ := json.Marshal(cfgRes2.StructuredContent)
	if err := json.Unmarshal(c2Raw, &cfgOut2); err != nil {
		t.Fatalf("unmarshal app_get_app_config after restart: %v", err)
	}
	if cfgOut2.ThemePreference != "dark" || cfgOut2.Config.DefaultModel != "gemini-4-neon" {
		t.Errorf("cold-boot AppConfigOutput lost settings: %+v", cfgOut2)
	}
}

func TestServer_TestModelTool(t *testing.T) {
	isolateTestEnv(t)

	newServerClient := func(t *testing.T, dataDir string, provider *gemini.Provider) (*mcp.ClientSession, func()) {
		t.Helper()
		okfDir := filepath.Join(t.TempDir(), "dreams")
		brainDir := filepath.Join(t.TempDir(), "brain")
		if err := store.EnsureBundle(okfDir); err != nil {
			t.Fatalf("EnsureBundle: %v", err)
		}
		srv, err := mcpserver.New(mcpserver.Config{
			OKFDir:       okfDir,
			BrainDir:     brainDir,
			DataDir:      dataDir,
			AuthProvider: provider,
			LLM:          fakeSkillLLM{},
			AppHTML:      "<html><body>Test</body></html>",
			CmdRunner:    noopCmdRunner{},
		})
		if err != nil {
			t.Fatalf("mcpserver.New: %v", err)
		}
		ctx := context.Background()
		st, ct := mcp.NewInMemoryTransports()
		srvSess, err := srv.MCPServer().Connect(ctx, st, nil)
		if err != nil {
			srv.Close()
			t.Fatalf("server connect: %v", err)
		}
		client := newUITestClient("test-model-client")
		cs, err := client.Connect(ctx, ct, nil)
		if err != nil {
			_ = srvSess.Close()
			srv.Close()
			t.Fatalf("client connect: %v", err)
		}
		return cs, func() {
			_ = cs.Close()
			_ = srvSess.Close()
			srv.Close()
		}
	}

	resultText := func(res *mcp.CallToolResult) string {
		if res == nil {
			return ""
		}
		raw, _ := json.Marshal(res.Content)
		return string(raw)
	}

	t.Run("valid_configured_model_succeeds_exact_match", func(t *testing.T) {
		dataDir := t.TempDir()
		envPath := filepath.Join(dataDir, ".env")
		if err := os.WriteFile(envPath, []byte("GOOGLE_GENAI_USE_ENTERPRISE=false\nGEMINI_API_KEY=test-api-key-value\n"), 0o600); err != nil {
			t.Fatalf("write .env: %v", err)
		}

		var gotModels []string
		provider := gemini.NewProvider(gemini.WithTestModelFunc(func(_ context.Context, _ *genai.Client, modelID string) error {
			gotModels = append(gotModels, modelID)
			return nil
		}))
		cs, cleanup := newServerClient(t, dataDir, provider)
		defer cleanup()

		const wantModel = "gemini-4-neon"
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "app_test_model",
			Arguments: map[string]any{"model": "  " + wantModel + "  "},
		})
		if err != nil || res.IsError {
			t.Fatalf("app_test_model failed: err=%v res=%+v text=%s", err, res, resultText(res))
		}
		if len(gotModels) != 1 || gotModels[0] != wantModel {
			t.Fatalf("testModelFn called with %v, want exact single call [%q]", gotModels, wantModel)
		}
		var out mcpserver.TestModelOutput
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal TestModelOutput: %v (raw=%s)", err, string(raw))
		}
		if !out.OK {
			t.Errorf("out.OK = false, want true (out=%+v)", out)
		}
		if out.Model != wantModel {
			t.Errorf("out.Model = %q, want %q", out.Model, wantModel)
		}
		if out.Backend != string(auth.BackendAPIKey) {
			t.Errorf("out.Backend = %q, want %q", out.Backend, auth.BackendAPIKey)
		}
		if strings.TrimSpace(out.Message) == "" {
			t.Errorf("out.Message is empty, want non-empty confirmation")
		}
	})

	t.Run("model_not_found_returns_actionable_error_without_fallback", func(t *testing.T) {
		dataDir := t.TempDir()
		envPath := filepath.Join(dataDir, ".env")
		if err := os.WriteFile(envPath, []byte("GOOGLE_GENAI_USE_ENTERPRISE=false\nGEMINI_API_KEY=test-api-key-value\n"), 0o600); err != nil {
			t.Fatalf("write .env: %v", err)
		}

		const missingModel = "gemini-99-nonexistent"
		var calls int
		provider := gemini.NewProvider(gemini.WithTestModelFunc(func(_ context.Context, _ *genai.Client, modelID string) error {
			calls++
			if modelID != missingModel {
				t.Errorf("unexpected fallback model probed: %q", modelID)
			}
			return genai.APIError{Code: 404, Status: "NOT_FOUND", Message: "model not found"}
		}))
		cs, cleanup := newServerClient(t, dataDir, provider)
		defer cleanup()

		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "app_test_model",
			Arguments: map[string]any{"model": missingModel},
		})
		if err != nil {
			t.Fatalf("expected tool ErrorResult, got protocol error: %v", err)
		}
		if res == nil || !res.IsError {
			t.Fatalf("expected IsError==true for 404 model, got res=%+v", res)
		}
		if calls != 1 {
			t.Errorf("testModelFn calls = %d, want 1 (zero fallback)", calls)
		}
		text := resultText(res)
		if !strings.Contains(text, missingModel) {
			t.Errorf("error text %s must name exact model ID %q", text, missingModel)
		}
		if strings.Contains(text, "test-api-key-value") {
			t.Errorf("error text leaked secret: %s", text)
		}
	})

	t.Run("invalid_model_ids_fail_fast_before_probing", func(t *testing.T) {
		dataDir := t.TempDir()
		envPath := filepath.Join(dataDir, ".env")
		if err := os.WriteFile(envPath, []byte("GOOGLE_GENAI_USE_ENTERPRISE=false\nGEMINI_API_KEY=test-api-key-value\n"), 0o600); err != nil {
			t.Fatalf("write .env: %v", err)
		}

		probed := false
		provider := gemini.NewProvider(gemini.WithTestModelFunc(func(_ context.Context, _ *genai.Client, _ string) error {
			probed = true
			return nil
		}))
		cs, cleanup := newServerClient(t, dataDir, provider)
		defer cleanup()

		for _, bad := range []string{"", "   ", "bad model", "../etc"} {
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
				Name:      "app_test_model",
				Arguments: map[string]any{"model": bad},
			})
			if err != nil {
				t.Errorf("model=%q: expected tool ErrorResult, got protocol error: %v", bad, err)
				continue
			}
			if res == nil || !res.IsError {
				t.Errorf("model=%q: expected IsError==true, got res=%+v", bad, res)
			}
		}
		if probed {
			t.Fatal("testModelFn must not be called for invalid model IDs")
		}
	})

	t.Run("unconfigured_auth_fails_fast", func(t *testing.T) {
		dataDir := t.TempDir()
		probed := false
		provider := gemini.NewProvider(gemini.WithTestModelFunc(func(_ context.Context, _ *genai.Client, _ string) error {
			probed = true
			return nil
		}))
		cs, cleanup := newServerClient(t, dataDir, provider)
		defer cleanup()

		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "app_test_model",
			Arguments: map[string]any{"model": "gemini-4-neon"},
		})
		if err != nil {
			t.Fatalf("expected tool ErrorResult, got protocol error: %v", err)
		}
		if res == nil || !res.IsError {
			t.Fatalf("expected IsError==true when auth is unconfigured, got res=%+v", res)
		}
		if probed {
			t.Fatal("testModelFn must not be called when App AI is unconfigured")
		}
		text := resultText(res)
		if !strings.Contains(text, "Configure App AI") {
			t.Errorf("expected error prompting Configure App AI, got: %s", text)
		}
	})

	t.Run("save_settings_validates_model_ids_and_allows_empty_reset", func(t *testing.T) {
		dataDir := t.TempDir()
		provider := gemini.NewProvider()
		cs, cleanup := newServerClient(t, dataDir, provider)
		defer cleanup()

		badRes, badErr := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "app_save_settings",
			Arguments: map[string]any{"default_model": "bad model id"},
		})
		if badErr == nil && (badRes == nil || !badRes.IsError) {
			t.Fatalf("expected app_save_settings to reject malformed default_model, got res=%+v", badRes)
		}

		badNapRes, badNapErr := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "app_save_settings",
			Arguments: map[string]any{"nap_model": "../escape"},
		})
		if badNapErr == nil && (badNapRes == nil || !badNapRes.IsError) {
			t.Fatalf("expected app_save_settings to reject malformed nap_model, got res=%+v", badNapRes)
		}

		// Valid model with surrounding whitespace is normalized and stored.
		okRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name: "app_save_settings",
			Arguments: map[string]any{
				"default_model": "  gemini-4-neon  ",
				"nap_model":     "  gemini-4-hydrogen  ",
			},
		})
		if err != nil || okRes.IsError {
			t.Fatalf("app_save_settings valid models failed: err=%v res=%+v", err, okRes)
		}
		var out mcpserver.AppConfigOutput
		raw, _ := json.Marshal(okRes.StructuredContent)
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("unmarshal AppConfigOutput: %v", err)
		}
		if out.Config.DefaultModel != "gemini-4-neon" || out.Config.NapModel != "gemini-4-hydrogen" {
			t.Fatalf("unexpected saved models: default=%q nap=%q", out.Config.DefaultModel, out.Config.NapModel)
		}

		// Empty string resets back to default cleanly.
		resetRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name: "app_save_settings",
			Arguments: map[string]any{
				"default_model": "",
				"nap_model":     "   ",
			},
		})
		if err != nil || resetRes.IsError {
			t.Fatalf("app_save_settings empty reset failed: err=%v res=%+v", err, resetRes)
		}
		var resetOut mcpserver.AppConfigOutput
		resetRaw, _ := json.Marshal(resetRes.StructuredContent)
		if err := json.Unmarshal(resetRaw, &resetOut); err != nil {
			t.Fatalf("unmarshal reset AppConfigOutput: %v", err)
		}
		if resetOut.Config.DefaultModel != "" || resetOut.Config.NapModel != "" {
			t.Fatalf("expected empty models after reset, got default=%q nap=%q", resetOut.Config.DefaultModel, resetOut.Config.NapModel)
		}
	})
}
