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
	if props, _ := req.Schema["properties"].(map[string]any); props != nil {
		if _, isReview := props["approved"]; isReview {
			return llm.JSONResponse{Data: map[string]any{
				"approved": true, "reason": "Clear, grounded external insight.", "cuts": []any{},
				"title": "", "description": "", "when_to_read": "", "summary": "",
			}}, nil
		}
	}
	if req.Grounded {
		return llm.JSONResponse{
			Data: map[string]any{
				"worthy":       true,
				"title":        "Deep Dive: Atomic Writes",
				"description":  "OS-level durability tradeoffs for temp-file renames.",
				"when_to_read": "Writing durable state files.",
				"proof_tier":   "T1",
				"summary":      "Temp-file renames prevent torn reads, but ext4 and APFS require syncing the parent directory to survive power loss.",
				"surprise":     []string{"Directory fsync is also needed after rename on ext4 to persist directory entries."},
				"alternatives": []string{"Use SQLite WAL mode for structured state that needs crash-safe transactions."},
				"boundaries":   "Applies to Linux ext4 and macOS APFS state files.",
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
		{ID: "fake-model-beta", DisplayName: "Fake Model Beta"},
		{ID: "fake-model-alpha", DisplayName: "Fake Model Alpha"},
		{ID: "fake-model-fast", DisplayName: "Fake Model Fast"},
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
		"dreams_config":   true,
	}
	expectedAuthAppOnly := map[string]bool{
		"app_get_settings":              false,
		"app_configure_enterprise_auth": false,
		"app_refresh_auth":              false,
	}

	if len(toolsRes.Tools) != len(expectedPublic)+len(expectedAuthAppOnly) {
		var names []string
		for _, tool := range toolsRes.Tools {
			names = append(names, tool.Name)
		}
		t.Fatalf("registered tools = %d (%v), want strictly 8 (open_dreams + 4 dreams_* + 3 auth app_*)", len(toolsRes.Tools), names)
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
	if appOnlyCount != len(expectedAuthAppOnly) {
		t.Errorf("app-only tool count = %d out of %d total tools, want strictly %d auth-only tools", appOnlyCount, len(toolsRes.Tools), len(expectedAuthAppOnly))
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

	// 2. dreams_routine get + save (canonical "pipeline" key).
	getRout, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_routine", Arguments: map[string]any{"action": "get"}})
	if err != nil || getRout.IsError {
		t.Fatalf("dreams_routine(get) failed: err=%v res=%+v", err, getRout)
	}
	if getRoutRaw, _ := json.Marshal(getRout.StructuredContent); !strings.Contains(string(getRoutRaw), `"pipeline":`) {
		t.Fatalf("dreams_routine(get) unexpected JSON keys: %s", string(getRoutRaw))
	}
	cfg := engine.DefaultPipelineConfig()
	cfg.Steps[0].Enabled = false
	saveRout, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "save", "pipeline": cfg},
	})
	if err != nil || saveRout.IsError {
		t.Fatalf("dreams_routine(save) failed: err=%v res=%+v", err, saveRout)
	}
	if saveRoutRaw, _ := json.Marshal(saveRout.StructuredContent); !strings.Contains(string(saveRoutRaw), `"pipeline":`) || strings.Contains(string(saveRoutRaw), `"routine":`) {
		t.Fatalf("dreams_routine(save) unexpected JSON keys: %s", string(saveRoutRaw))
	}

	// 3. dreams_memory list + read (including raw frontmatter + body) + revive.
	listRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "list", "kind": "insights"},
	})
	if err != nil || listRes.IsError {
		t.Fatalf("dreams_memory(list) failed: err=%v res=%+v", err, listRes)
	}
	if listRaw, _ := json.Marshal(listRes.StructuredContent); !strings.Contains(string(listRaw), `"rel_path":"insights/clean-writes.md"`) || strings.Contains(string(listRaw), `"path":`) {
		t.Fatalf("dreams_memory(list) unexpected JSON keys: %s", string(listRaw))
	}
	readRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "read", "rel_path": "insights/clean-writes.md"},
	})
	if err != nil || readRes.IsError {
		t.Fatalf("dreams_memory(read) failed: err=%v res=%+v", err, readRes)
	}
	readRaw, _ := json.Marshal(readRes.StructuredContent)
	var readEnv mcpserver.DreamsMemoryOutput
	if err := json.Unmarshal(readRaw, &readEnv); err != nil || readEnv.Card == nil {
		t.Fatalf("unmarshal dreams_memory(read) output: %v (raw=%s)", err, string(readRaw))
	}
	if !strings.HasPrefix(readEnv.Card.Raw, "---\n") || !strings.Contains(readEnv.Card.Raw, "title: Clean Writes") || !strings.Contains(readEnv.Card.Raw, "# Clean Writes") {
		t.Fatalf("dreams_memory(read) raw missing frontmatter or body: %q", readEnv.Card.Raw)
	}

	revRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "revive", "slug": "old-pattern"},
	})
	if err != nil || revRes.IsError {
		t.Fatalf("dreams_memory(revive) failed: err=%v res=%+v", err, revRes)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "insights", "old-pattern.md")); err != nil {
		t.Fatalf("revived insight missing: %v", err)
	}

	// 4. dreams_memory stats + app_get_settings + dreams_config get
	statsRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "stats", "days": 30, "harvest": false},
	})
	if err != nil || statsRes.IsError {
		t.Fatalf("dreams_memory(stats) failed: err=%v res=%+v", err, statsRes)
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
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "get"},
	})
	if err != nil || cfgRes.IsError {
		t.Fatalf("dreams_config(get) failed: err=%v res=%+v", err, cfgRes)
	}
	if cfgRaw, _ := json.Marshal(cfgRes.StructuredContent); !strings.Contains(string(cfgRaw), `"schedule_backend":`) ||
		!strings.Contains(string(cfgRaw), `"config":`) ||
		strings.Contains(string(cfgRaw), `"binary_path":`) ||
		strings.Contains(string(cfgRaw), `"root_sessions":`) ||
		strings.Contains(string(cfgRaw), `"manifest_present":`) ||
		strings.Contains(string(cfgRaw), `"has_manifest":`) {
		t.Fatalf("dreams_config(get) unexpected JSON keys: %s", string(cfgRaw))
	}

	// 5. dreams_routine run (dry-run map) + jobs + job_status + cancel
	runRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "run", "step": "map", "dry_run": true},
	})
	if err != nil || runRes.IsError {
		t.Fatalf("dreams_routine(run) failed: err=%v res=%+v", err, runRes)
	}
	var runEnv mcpserver.DreamsRoutineOutput
	runRaw, _ := json.Marshal(runRes.StructuredContent)
	if err := json.Unmarshal(runRaw, &runEnv); err != nil || runEnv.Run == nil {
		t.Fatalf("unmarshal dreams_routine(run) output: %v (raw=%s)", err, string(runRaw))
	}
	runOut := *runEnv.Run
	if runOut.RunID == "" || runOut.Job == nil || runOut.Job.ID != runOut.RunID {
		t.Fatalf("expected run_id and job snapshot in dreams_routine(run) output, got: %s", string(runRaw))
	}
	if runOut.Message != "Starting map" || runOut.StartedAt == "" || runOut.Job.Stage != "map" || runOut.Job.Meta["message"] != "Starting map" {
		t.Fatalf("expected synchronous message/started_at/stage/meta on frame 0, got: %s", string(runRaw))
	}

	// Poll via dreams_routine(job_status) until completed (should finish almost instantly).
	pollJob := func(jobID string) jobs.Snapshot {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			stRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
				Name:      "dreams_routine",
				Arguments: map[string]any{"action": "job_status", "job_id": jobID},
			})
			if err != nil || stRes.IsError {
				t.Fatalf("dreams_routine(job_status, %s) failed: err=%v res=%+v", jobID, err, stRes)
			}
			var env mcpserver.DreamsRoutineOutput
			raw, _ := json.Marshal(stRes.StructuredContent)
			if err := json.Unmarshal(raw, &env); err != nil || env.Job == nil {
				t.Fatalf("unmarshal dreams_routine(job_status, %s): %v (raw=%s)", jobID, err, string(raw))
			}
			if env.Job.State != jobs.StateRunning {
				return *env.Job
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for job %s to finish", jobID)
		return jobs.Snapshot{}
	}

	jobSnap := pollJob(runOut.RunID)
	if jobSnap.State != jobs.StateSucceeded || len(jobSnap.Logs) == 0 {
		t.Fatalf("expected succeeded job with logs from dreams_routine(job_status), got: %+v", jobSnap)
	}

	// dreams_routine(jobs) returns log-free summaries (Logs == nil).
	listJobsRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_routine", Arguments: map[string]any{"action": "jobs"}})
	if err != nil || listJobsRes.IsError {
		t.Fatalf("dreams_routine(jobs) failed: err=%v res=%+v", err, listJobsRes)
	}
	var listJobsEnv mcpserver.DreamsRoutineOutput
	ljRaw, _ := json.Marshal(listJobsRes.StructuredContent)
	if err := json.Unmarshal(ljRaw, &listJobsEnv); err != nil || listJobsEnv.Jobs == nil {
		t.Fatalf("unmarshal dreams_routine(jobs): %v (raw=%s)", err, string(ljRaw))
	}
	listJobsOut := *listJobsEnv.Jobs
	if len(listJobsOut.Jobs) == 0 || listJobsOut.Jobs[0].ID != runOut.RunID {
		t.Fatalf("expected job %q in dreams_routine(jobs), got %+v", runOut.RunID, listJobsOut.Jobs)
	}
	if listJobsOut.Jobs[0].Logs != nil {
		t.Fatalf("expected dreams_routine(jobs) summaries to have Logs == nil, got %d log entries", len(listJobsOut.Jobs[0].Logs))
	}

	// dreams_routine job_status and cancel return IsError on unknown job ID.
	missingJobRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "job_status", "job_id": "job-does-not-exist"},
	})
	if err != nil || missingJobRes == nil || !missingJobRes.IsError {
		t.Fatalf("expected IsError for unknown job id in dreams_routine(job_status), got err=%v res=%+v", err, missingJobRes)
	}
	cancelUnknownRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "cancel", "job_id": "job-does-not-exist"},
	})
	if err != nil || cancelUnknownRes == nil || !cancelUnknownRes.IsError {
		t.Fatalf("expected IsError for unknown job id in dreams_routine(cancel), got err=%v res=%+v", err, cancelUnknownRes)
	}

	// dreams_routine(cancel) on a finished job returns its final snapshot without error.
	cancelJobRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "cancel", "job_id": runOut.RunID},
	})
	if err != nil || cancelJobRes.IsError {
		t.Fatalf("dreams_routine(cancel) on finished job failed: err=%v res=%+v", err, cancelJobRes)
	}

	// 6. dreams_routine run with step="nap" (dry-run)
	napRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_routine",
		Arguments: map[string]any{"action": "run", "step": "nap", "dry_run": true},
	})
	if err != nil || napRes.IsError {
		t.Fatalf("dreams_routine(run nap) failed: err=%v res=%+v", err, napRes)
	}
	var napEnv mcpserver.DreamsRoutineOutput
	napRaw, _ := json.Marshal(napRes.StructuredContent)
	if err := json.Unmarshal(napRaw, &napEnv); err != nil || napEnv.Run == nil {
		t.Fatalf("unmarshal dreams_routine(run nap): %v (raw=%s)", err, string(napRaw))
	}
	napSnap := pollJob(napEnv.Run.RunID)
	if napSnap.State != jobs.StateSucceeded {
		t.Fatalf("expected nap job to succeed, got: %+v", napSnap)
	}

	// 7. dreams_config set_schedule enable and disable (canonical schedule_configured key, no legacy configured alias).
	schedOn, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "set_schedule", "schedule_enabled": true, "hour": 3, "minute": 30},
	})
	if err != nil || schedOn.IsError {
		t.Fatalf("dreams_config(set_schedule enable) failed: err=%v res=%+v", err, schedOn)
	}
	if schedRaw, _ := json.Marshal(schedOn.StructuredContent); !strings.Contains(string(schedRaw), `"schedule_configured":true`) ||
		!strings.Contains(string(schedRaw), `"schedule_needs_repair":false`) ||
		!strings.Contains(string(schedRaw), `"schedule_exit_code":0`) ||
		strings.Contains(string(schedRaw), `"configured":`) {
		t.Fatalf("dreams_config(set_schedule) unexpected JSON keys: %s", string(schedRaw))
	}
	schedOff, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "set_schedule", "schedule_enabled": false},
	})
	if err != nil || schedOff.IsError {
		t.Fatalf("dreams_config(set_schedule disable) failed: err=%v res=%+v", err, schedOff)
	}

	// 8. dreams_research(dig_deeper) runs grounded investigation and writes insights/deep-clean-writes.md with live logs.
	digRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_research",
		Arguments: map[string]any{"action": "dig_deeper", "rel_path": "insights/clean-writes.md", "focus": "ext4 durability"},
	})
	if err != nil || digRes.IsError {
		t.Fatalf("dreams_research(dig_deeper) failed: err=%v res=%+v", err, digRes)
	}
	var digEnv mcpserver.DreamsResearchOutput
	digRaw, _ := json.Marshal(digRes.StructuredContent)
	if err := json.Unmarshal(digRaw, &digEnv); err != nil || digEnv.DigDeeper == nil {
		t.Fatalf("unmarshal dreams_research(dig_deeper) output: %v (raw=%s)", err, string(digRaw))
	}
	digSnap := pollJob(digEnv.DigDeeper.RunID)
	digStatusRawBytes, _ := json.Marshal(digSnap)
	digStatusRaw := string(digStatusRawBytes)
	if digSnap.State != jobs.StateSucceeded || !strings.Contains(digStatusRaw, `"insights/deep-clean-writes.md"`) || len(digSnap.Logs) == 0 {
		t.Fatalf("unexpected dig_deeper job status: %s", digStatusRaw)
	}
	// dreams_routine(get) cold-boot run_state reflects the completed dig_deeper run.
	routineAfterDig, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_routine", Arguments: map[string]any{"action": "get"}})
	if err != nil || routineAfterDig.IsError {
		t.Fatalf("dreams_routine(get after dig) failed: err=%v res=%+v", err, routineAfterDig)
	}
	var routineEnv mcpserver.DreamsRoutineOutput
	routineRaw, _ := json.Marshal(routineAfterDig.StructuredContent)
	if err := json.Unmarshal(routineRaw, &routineEnv); err != nil || routineEnv.Routine == nil {
		t.Fatalf("unmarshal dreams_routine(get): %v (raw=%s)", err, string(routineRaw))
	}
	if routineEnv.Routine.RunState.Status != "completed" || routineEnv.Routine.RunState.ResultPath != "insights/deep-clean-writes.md" {
		t.Fatalf("expected completed dig_deeper in dreams_routine(get) run_state, got: %+v", routineEnv.Routine.RunState)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "insights", "deep-clean-writes.md")); err != nil {
		t.Fatalf("expected insights/deep-clean-writes.md on disk: %v", err)
	}

	// 8c. dreams_config(list_models) (live + cached) and dreams_memory(graph)
	modelsRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "list_models"},
	})
	if err != nil || modelsRes.IsError {
		t.Fatalf("dreams_config(list_models) failed: err=%v res=%+v", err, modelsRes)
	}
	modelsRaw, _ := json.Marshal(modelsRes.StructuredContent)
	if !strings.Contains(string(modelsRaw), `"fake-model-alpha"`) {
		t.Fatalf("unexpected models response: %s", string(modelsRaw))
	}

	graphRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "graph"},
	})
	if err != nil || graphRes.IsError {
		t.Fatalf("dreams_memory(graph) failed: err=%v res=%+v", err, graphRes)
	}
	graphRaw, _ := json.Marshal(graphRes.StructuredContent)
	if !strings.Contains(string(graphRaw), `"clean-writes"`) || !strings.Contains(string(graphRaw), `"projects_dir"`) {
		t.Fatalf("unexpected graph response: %s", string(graphRaw))
	}

	// 9. dreams_config(save) persists strictly 0600 ${PLUGIN_DATA}/settings.json (never <okfDir>/config.json)
	// and hot-reloads app preferences in-process without restart.
	customProjects := filepath.Join(t.TempDir(), "repos")
	saveSetRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "dreams_config",
		Arguments: map[string]any{
			"action":           "save",
			"default_model":    "fake-model-alpha",
			"projects_dir":     customProjects,
			"theme_preference": "dark",
		},
	})
	if err != nil || saveSetRes.IsError {
		t.Fatalf("dreams_config(save) failed: err=%v res=%+v", err, saveSetRes)
	}
	rawSettings, _ := json.Marshal(saveSetRes.StructuredContent)
	if !strings.Contains(string(rawSettings), `"default_model":"fake-model-alpha"`) ||
		!strings.Contains(string(rawSettings), `"theme_preference":"dark"`) {
		t.Fatalf("dreams_config(save) missing saved preferences: %s", string(rawSettings))
	}
	var saveCfgEnv mcpserver.DreamsConfigOutput
	if err := json.Unmarshal(rawSettings, &saveCfgEnv); err != nil || saveCfgEnv.Config == nil {
		t.Fatalf("unmarshal dreams_config(save): %v (raw=%s)", err, string(rawSettings))
	}
	if filepath.Base(saveCfgEnv.Config.SettingsPath) != "settings.json" {
		t.Fatalf("settings_path = %q, want settings.json", saveCfgEnv.Config.SettingsPath)
	}
	cfgInfo, err := os.Stat(saveCfgEnv.Config.SettingsPath)
	if err != nil {
		t.Fatalf("stat settings.json (%s): %v", saveCfgEnv.Config.SettingsPath, err)
	}
	if runtime.GOOS != "windows" {
		if perm := cfgInfo.Mode().Perm(); perm != 0o600 {
			t.Errorf("settings.json perm = %04o, want 0600", perm)
		}
	}
	if _, err := os.Stat(filepath.Join(okfDir, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("must not write legacy <okfDir>/config.json, stat err=%v", err)
	}
	// Verify in-process hot-reload: graph immediately reflects updated projects_dir without server restart.
	graphAfterSave, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "graph"},
	})
	if err != nil || graphAfterSave.IsError {
		t.Fatalf("dreams_memory(graph) after save failed: err=%v res=%+v", err, graphAfterSave)
	}
	var graphAfterEnv mcpserver.DreamsMemoryOutput
	graphAfterRaw, _ := json.Marshal(graphAfterSave.StructuredContent)
	if err := json.Unmarshal(graphAfterRaw, &graphAfterEnv); err != nil || graphAfterEnv.Graph == nil {
		t.Fatalf("unmarshal graph after save: %v (raw=%s)", err, string(graphAfterRaw))
	}
	if graphAfterEnv.Graph.ProjectsDir != customProjects {
		t.Fatalf("graph.projects_dir after hot-reload = %q, want %q", graphAfterEnv.Graph.ProjectsDir, customProjects)
	}
	// Saving non-secret settings must keep the existing LLM client and models cache warm.
	modelsAfterSave, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "list_models"},
	})
	if err != nil || modelsAfterSave.IsError {
		t.Fatalf("dreams_config(list_models) after save failed: err=%v res=%+v", err, modelsAfterSave)
	}
	if mRaw, _ := json.Marshal(modelsAfterSave.StructuredContent); !strings.Contains(string(mRaw), `"cached":true`) {
		t.Fatalf("expected models cache to stay warm after dreams_config(save), got: %s", string(mRaw))
	}

	// 10. dreams_memory(delete) moves active card to graveyard, and dreams_memory(delete_all, confirm: true) empties graveyard permanently.
	delRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "delete", "rel_path": "insights/clean-writes.md"},
	})
	if err != nil || delRes.IsError {
		t.Fatalf("dreams_memory(delete) failed: err=%v res=%+v", err, delRes)
	}
	if _, err := os.Stat(filepath.Join(okfDir, "graveyard", "clean-writes.md")); err != nil {
		t.Fatalf("expected clean-writes.md in graveyard: %v", err)
	}

	delAllRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "delete_all", "kind": "graveyard", "confirm": true},
	})
	if err != nil || delAllRes.IsError {
		t.Fatalf("dreams_memory(delete_all graveyard) failed: err=%v res=%+v", err, delAllRes)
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

	// 7. External on-disk .env edit invalidates dreams_config(list_models) cache and updates dreams_config(get) live.
	m1, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_config", Arguments: map[string]any{"action": "list_models"}})
	if err != nil || m1.IsError {
		t.Fatalf("dreams_config(list_models) #1 failed: err=%v res=%+v", err, m1)
	}
	m2, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_config", Arguments: map[string]any{"action": "list_models"}})
	if err != nil || m2.IsError {
		t.Fatalf("dreams_config(list_models) #2 failed: err=%v res=%+v", err, m2)
	}
	if raw, _ := json.Marshal(m2.StructuredContent); !strings.Contains(string(raw), `"cached":true`) {
		t.Fatalf("expected cached models on repeat call, got: %s", string(raw))
	}
	if err := os.WriteFile(envPath, []byte("GOOGLE_GENAI_USE_ENTERPRISE=false\nGEMINI_API_KEY=externally-rotated-key\n"), 0o600); err != nil {
		t.Fatalf("external .env edit: %v", err)
	}
	m3, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_config", Arguments: map[string]any{"action": "list_models"}})
	if err != nil || m3.IsError {
		t.Fatalf("dreams_config(list_models) #3 after external edit failed: err=%v res=%+v", err, m3)
	}
	if raw, _ := json.Marshal(m3.StructuredContent); strings.Contains(string(raw), `"cached":true`) {
		t.Fatalf("expected external .env edit to invalidate models cache, got: %s", string(raw))
	}
	// Removing .env externally is picked up immediately by dreams_config(get) (via setup.Check).
	if err := os.Remove(envPath); err != nil {
		t.Fatalf("remove .env: %v", err)
	}
	cfgAfterRemove, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_config", Arguments: map[string]any{"action": "get"}})
	if err != nil || cfgAfterRemove.IsError {
		t.Fatalf("dreams_config(get) after .env removal failed: err=%v res=%+v", err, cfgAfterRemove)
	}
	if raw, _ := json.Marshal(cfgAfterRemove.StructuredContent); !strings.Contains(string(raw), `"ok":false`) {
		t.Fatalf("expected dreams_config(get) to reflect removed .env immediately, got: %s", string(raw))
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

	// Auth-only app_* tools MUST be rejected without io.modelcontextprotocol/ui capability.
	appCalls := []struct {
		name string
		args map[string]any
	}{
		{"app_get_settings", map[string]any{}},
		{"app_configure_enterprise_auth", map[string]any{"project": "p1"}},
		{"app_refresh_auth", map[string]any{}},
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

	// Restricted projects_dir must be rejected by dreams_config(save), while worktrees dir is allowed.
	for _, badDir := range []string{"/etc", "~/.ssh", `C:\Windows`, "/tmp/bad\x00dir"} {
		badRes, badErr := cs2.CallTool(ctx, &mcp.CallToolParams{
			Name:      "dreams_config",
			Arguments: map[string]any{"action": "save", "projects_dir": badDir},
		})
		if badErr == nil && (badRes == nil || !badRes.IsError) {
			t.Errorf("expected dreams_config(save) to reject projects_dir=%q", badDir)
		}
	}
	goodRes, goodErr := cs2.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "save", "projects_dir": "~/.gemini/antigravity/worktrees"},
	})
	if goodErr != nil || goodRes.IsError {
		t.Fatalf("expected ~/.gemini/antigravity/worktrees to be accepted: err=%v res=%+v", goodErr, goodRes)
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
		{"removed skills tab falls back to insights", map[string]any{"tab": "skills"}, "insights", ""},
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

	// 2. dreams_memory list and read expose timestamps and supporting_episodes.
	listRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_memory", Arguments: map[string]any{"action": "list", "kind": "insights"}})
	if err != nil || listRes.IsError {
		t.Fatalf("dreams_memory(list) failed: err=%v res=%+v", err, listRes)
	}
	var listEnv mcpserver.DreamsMemoryOutput
	lRaw, _ := json.Marshal(listRes.StructuredContent)
	if err := json.Unmarshal(lRaw, &listEnv); err != nil || listEnv.List == nil {
		t.Fatalf("unmarshal dreams_memory(list): %v (raw=%s)", err, string(lRaw))
	}
	listOut := *listEnv.List
	if len(listOut.Cards) != 1 || listOut.Cards[0].GeneratedAt != "2026-12-10T04:00:00Z" || listOut.Cards[0].UpdatedAt == "" || listOut.Cards[0].EpisodeCount != 1 || len(listOut.Cards[0].SupportingEpisodes) != 1 || listOut.Cards[0].SupportingEpisodes[0].Title != "Episode One" {
		t.Fatalf("unexpected dreams_memory(list) freshness/episodes: %+v", listOut.Cards)
	}

	readRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_memory", Arguments: map[string]any{"action": "read", "rel_path": "insights/grounded-card.md"}})
	if err != nil || readRes.IsError {
		t.Fatalf("dreams_memory(read) failed: err=%v res=%+v", err, readRes)
	}
	var readEnv mcpserver.DreamsMemoryOutput
	rRaw, _ := json.Marshal(readRes.StructuredContent)
	if err := json.Unmarshal(rRaw, &readEnv); err != nil || readEnv.Card == nil {
		t.Fatalf("unmarshal dreams_memory(read): %v (raw=%s)", err, string(rRaw))
	}
	readOut := *readEnv.Card
	if readOut.GeneratedAt != "2026-12-10T04:00:00Z" || readOut.UpdatedAt == "" || len(readOut.SupportingEpisodes) != 1 || !readOut.SupportingEpisodes[0].Exists {
		t.Fatalf("unexpected dreams_memory(read) freshness/episodes: %+v", readOut)
	}

	// 3. AppConfigOutput last_run_* freshness picks freshest timestamp across .run_state.json and pipeline.json.
	cfgRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_config", Arguments: map[string]any{"action": "get"}})
	if err != nil || cfgRes.IsError {
		t.Fatalf("dreams_config(get) failed: err=%v res=%+v", err, cfgRes)
	}
	var cfgEnv mcpserver.DreamsConfigOutput
	cRaw, _ := json.Marshal(cfgRes.StructuredContent)
	if err := json.Unmarshal(cRaw, &cfgEnv); err != nil || cfgEnv.Config == nil {
		t.Fatalf("unmarshal dreams_config(get): %v (raw=%s)", err, string(cRaw))
	}
	cfgOut := *cfgEnv.Config
	if cfgOut.LastRunAt != "2026-12-19T03:05:00Z" || cfgOut.LastRunStatus != "completed" || cfgOut.LastRunStep != engine.StepAssociative || cfgOut.LastRunSummary != "Updated 4 insights" {
		t.Errorf("unexpected last_run_* fields: at=%q status=%q step=%q summary=%q", cfgOut.LastRunAt, cfgOut.LastRunStatus, cfgOut.LastRunStep, cfgOut.LastRunSummary)
	}
	wantSettingsPath := filepath.Join(dataDir, "settings.json")
	if cfgOut.SettingsPath != wantSettingsPath {
		t.Errorf("SettingsPath = %q, want %q", cfgOut.SettingsPath, wantSettingsPath)
	}

	// 4. mcp-app-kit/settings Global store round-trip + invalid theme_preference rejection.
	badThemeRes, badThemeErr := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "save", "theme_preference": "ultraviolet"},
	})
	if badThemeErr == nil && (badThemeRes == nil || !badThemeRes.IsError) {
		t.Fatalf("expected invalid theme_preference to be rejected, got res=%+v", badThemeRes)
	}

	saveRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "dreams_config",
		Arguments: map[string]any{
			"action":           "save",
			"theme_preference": "dark",
			"default_model":    "fake-model-alpha",
			"projects_dir":     "~/projects",
		},
	})
	if err != nil || saveRes.IsError {
		t.Fatalf("dreams_config(save) failed: err=%v res=%+v", err, saveRes)
	}
	var savedEnv mcpserver.DreamsConfigOutput
	sRaw, _ := json.Marshal(saveRes.StructuredContent)
	if err := json.Unmarshal(sRaw, &savedEnv); err != nil || savedEnv.Config == nil {
		t.Fatalf("unmarshal dreams_config(save): %v (raw=%s)", err, string(sRaw))
	}
	savedOut := *savedEnv.Config
	if savedOut.ThemePreference != "dark" || savedOut.Config.ThemePreference != "dark" || savedOut.Config.DefaultModel != "fake-model-alpha" || savedOut.SettingsPath != wantSettingsPath {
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
	cfgRes2, err := cs2.CallTool(ctx, &mcp.CallToolParams{Name: "dreams_config", Arguments: map[string]any{"action": "get"}})
	if err != nil || cfgRes2.IsError {
		t.Fatalf("dreams_config(get) after restart failed: err=%v res=%+v", err, cfgRes2)
	}
	var cfgEnv2 mcpserver.DreamsConfigOutput
	c2Raw, _ := json.Marshal(cfgRes2.StructuredContent)
	if err := json.Unmarshal(c2Raw, &cfgEnv2); err != nil || cfgEnv2.Config == nil {
		t.Fatalf("unmarshal dreams_config(get) after restart: %v (raw=%s)", err, string(c2Raw))
	}
	if cfgEnv2.Config.ThemePreference != "dark" || cfgEnv2.Config.Config.DefaultModel != "fake-model-alpha" {
		t.Errorf("cold-boot AppConfigOutput lost settings: %+v", cfgEnv2.Config)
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

		const wantModel = "fake-model-alpha"
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "dreams_config",
			Arguments: map[string]any{"action": "test_model", "model": "  " + wantModel + "  "},
		})
		if err != nil || res.IsError {
			t.Fatalf("dreams_config(test_model) failed: err=%v res=%+v text=%s", err, res, resultText(res))
		}
		if len(gotModels) != 1 || gotModels[0] != wantModel {
			t.Fatalf("testModelFn called with %v, want exact single call [%q]", gotModels, wantModel)
		}
		var env mcpserver.DreamsConfigOutput
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, &env); err != nil || env.TestModel == nil {
			t.Fatalf("unmarshal DreamsConfigOutput(test_model): %v (raw=%s)", err, string(raw))
		}
		out := *env.TestModel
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

		const missingModel = "fake-model-missing-404"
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
			Name:      "dreams_config",
			Arguments: map[string]any{"action": "test_model", "model": missingModel},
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
				Name:      "dreams_config",
				Arguments: map[string]any{"action": "test_model", "model": bad},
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
			Name:      "dreams_config",
			Arguments: map[string]any{"action": "test_model", "model": "fake-model-alpha"},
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
			Name:      "dreams_config",
			Arguments: map[string]any{"action": "save", "default_model": "bad model id"},
		})
		if badErr == nil && (badRes == nil || !badRes.IsError) {
			t.Fatalf("expected dreams_config(save) to reject malformed default_model, got res=%+v", badRes)
		}

		badNapRes, badNapErr := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "dreams_config",
			Arguments: map[string]any{"action": "save", "nap_model": "../escape"},
		})
		if badNapErr == nil && (badNapRes == nil || !badNapRes.IsError) {
			t.Fatalf("expected dreams_config(save) to reject malformed nap_model, got res=%+v", badNapRes)
		}

		// Valid model with surrounding whitespace is normalized and stored.
		okRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name: "dreams_config",
			Arguments: map[string]any{
				"action":        "save",
				"default_model": "  fake-model-alpha  ",
				"nap_model":     "  fake-model-fast  ",
			},
		})
		if err != nil || okRes.IsError {
			t.Fatalf("dreams_config(save) valid models failed: err=%v res=%+v", err, okRes)
		}
		var env mcpserver.DreamsConfigOutput
		raw, _ := json.Marshal(okRes.StructuredContent)
		if err := json.Unmarshal(raw, &env); err != nil || env.Config == nil {
			t.Fatalf("unmarshal DreamsConfigOutput(save): %v (raw=%s)", err, string(raw))
		}
		if env.Config.Config.DefaultModel != "fake-model-alpha" || env.Config.Config.NapModel != "fake-model-fast" {
			t.Fatalf("unexpected saved models: default=%q nap=%q", env.Config.Config.DefaultModel, env.Config.Config.NapModel)
		}

		// Empty string resets back to default cleanly.
		resetRes, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name: "dreams_config",
			Arguments: map[string]any{
				"action":        "save",
				"default_model": "",
				"nap_model":     "   ",
			},
		})
		if err != nil || resetRes.IsError {
			t.Fatalf("dreams_config(save) empty reset failed: err=%v res=%+v", err, resetRes)
		}
		var resetEnv mcpserver.DreamsConfigOutput
		resetRaw, _ := json.Marshal(resetRes.StructuredContent)
		if err := json.Unmarshal(resetRaw, &resetEnv); err != nil || resetEnv.Config == nil {
			t.Fatalf("unmarshal reset DreamsConfigOutput(save): %v (raw=%s)", err, string(resetRaw))
		}
		if resetEnv.Config.Config.DefaultModel != "" || resetEnv.Config.Config.NapModel != "" {
			t.Fatalf("expected empty models after reset, got default=%q nap=%q", resetEnv.Config.Config.DefaultModel, resetEnv.Config.Config.NapModel)
		}
	})
}

func TestServer_StrictSettingsJSONIgnoresLegacyConfigJSON(t *testing.T) {
	isolateTestEnv(t)
	base := t.TempDir()
	okfDir := filepath.Join(base, "dreams")
	brainDir := filepath.Join(base, "brain")
	dataDir := filepath.Join(base, "plugin_data")
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	// Pre-seed a legacy <okfDir>/config.json that must be completely ignored.
	legacyPath := filepath.Join(okfDir, "config.json")
	if err := os.WriteFile(legacyPath, []byte(`{"default_model":"legacy-model-never-read","projects_dir":"/legacy/projects"}`), 0o600); err != nil {
		t.Fatalf("seed legacy config.json: %v", err)
	}

	ctx := context.Background()
	srv, err := mcpserver.New(mcpserver.Config{
		OKFDir:    okfDir,
		BrainDir:  brainDir,
		DataDir:   dataDir,
		LLM:       fakeSkillLLM{},
		AppHTML:   "<!doctype html><html><body>Dreams Test UI</body></html>",
		CmdRunner: noopCmdRunner{},
	})
	if err != nil {
		t.Fatalf("mcpserver.New: %v", err)
	}
	defer srv.Close()

	t1, t2 := mcp.NewInMemoryTransports()
	ss, err := srv.MCPServer().Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server Connect: %v", err)
	}
	defer ss.Close()
	cs, err := newUITestClient("settings-client").Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client Connect: %v", err)
	}
	defer cs.Close()

	// 1. dreams_config(get) ignores <okfDir>/config.json completely.
	getRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_config",
		Arguments: map[string]any{"action": "get"},
	})
	if err != nil || getRes.IsError {
		t.Fatalf("dreams_config(get) failed: err=%v res=%+v", err, getRes)
	}
	var getEnv mcpserver.DreamsConfigOutput
	getRaw, _ := json.Marshal(getRes.StructuredContent)
	if err := json.Unmarshal(getRaw, &getEnv); err != nil || getEnv.Config == nil {
		t.Fatalf("unmarshal dreams_config(get): %v (raw=%s)", err, string(getRaw))
	}
	if getEnv.Config.Config.DefaultModel != "" {
		t.Fatalf("default_model = %q, want empty (must ignore legacy config.json)", getEnv.Config.Config.DefaultModel)
	}
	if getEnv.Config.Config.ProjectsDir == "/legacy/projects" {
		t.Fatalf("projects_dir = %q, must ignore legacy config.json", getEnv.Config.Config.ProjectsDir)
	}
	wantSettingsPath := filepath.Join(dataDir, "settings.json")
	if getEnv.Config.SettingsPath != wantSettingsPath {
		t.Fatalf("settings_path = %q, want %q", getEnv.Config.SettingsPath, wantSettingsPath)
	}

	// 2. dreams_config(save) writes strictly ${PLUGIN_DATA}/settings.json and hot-reloads in-process.
	freshProjects := filepath.Join(base, "my-projects")
	saveRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "dreams_config",
		Arguments: map[string]any{
			"action":                 "save",
			"default_model":          "fake-model-beta",
			"nap_model":              "fake-model-fast",
			"default_thinking_level": "high",
			"nap_thinking_level":     "low",
			"deep_research_agent":    "fake-agent-deep",
			"projects_dir":           freshProjects,
			"theme_preference":       "light",
		},
	})
	if err != nil || saveRes.IsError {
		t.Fatalf("dreams_config(save) failed: err=%v res=%+v", err, saveRes)
	}
	if _, err := os.Stat(wantSettingsPath); err != nil {
		t.Fatalf("expected %s to exist: %v", wantSettingsPath, err)
	}
	// Legacy config.json must remain untouched (not rewritten or migrated).
	legacyBytes, err := os.ReadFile(legacyPath)
	if err != nil || !strings.Contains(string(legacyBytes), "legacy-model-never-read") {
		t.Fatalf("legacy config.json should not be modified by server, got err=%v content=%q", err, string(legacyBytes))
	}

	// Graph tool immediately reflects hot-reloaded projects_dir without restart.
	graphRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "dreams_memory",
		Arguments: map[string]any{"action": "graph"},
	})
	if err != nil || graphRes.IsError {
		t.Fatalf("dreams_memory(graph) failed: err=%v res=%+v", err, graphRes)
	}
	var graphEnv mcpserver.DreamsMemoryOutput
	graphRaw, _ := json.Marshal(graphRes.StructuredContent)
	if err := json.Unmarshal(graphRaw, &graphEnv); err != nil || graphEnv.Graph == nil {
		t.Fatalf("unmarshal dreams_memory(graph): %v (raw=%s)", err, string(graphRaw))
	}
	if graphEnv.Graph.ProjectsDir != freshProjects {
		t.Fatalf("graph.projects_dir = %q, want %q", graphEnv.Graph.ProjectsDir, freshProjects)
	}
}
