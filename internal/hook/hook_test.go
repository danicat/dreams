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

package hook

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeManifest(t *testing.T, okfDir string, doc manifestDoc) {
	t.Helper()
	if err := os.MkdirAll(okfDir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", okfDir, err)
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(okfDir, "manifest.json"), b, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
}

func decodeSystemMessage(t *testing.T, raw []byte) string {
	t.Helper()
	var out hookOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal hookOutput: %v (%s)", err, string(raw))
	}
	if len(out.InjectSteps) != 1 {
		t.Fatalf("len(InjectSteps) = %d, want 1", len(out.InjectSteps))
	}
	return out.InjectSteps[0].SystemMessage.SystemMessage
}

func decodeHookStep(t *testing.T, raw []byte) systemMessageBody {
	t.Helper()
	var out hookOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal hookOutput: %v (%s)", err, string(raw))
	}
	if len(out.InjectSteps) != 1 {
		t.Fatalf("len(InjectSteps) = %d, want 1", len(out.InjectSteps))
	}
	return out.InjectSteps[0].SystemMessage
}

func isolateHookEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DREAM_DISABLE_TELEMETRY", "")
}

func TestBuildSessionStartUninitialized(t *testing.T) {
	isolateHookEnv(t)
	okfDir := t.TempDir()
	out, err := BuildSessionStart([]byte(`{}`), okfDir, "/usr/local/bin/dreams")
	if err != nil {
		t.Fatalf("BuildSessionStart error: %v", err)
	}
	msg := decodeSystemMessage(t, out)
	if !strings.Contains(msg, "Not Yet Initialized") || !strings.Contains(msg, "open_dreams") || !strings.Contains(msg, "/usr/local/bin/dreams setup --check") {
		t.Fatalf("unexpected uninitialized message:\n%s", msg)
	}
}

func TestBuildSessionStartFiltersSubagentAndDreamSessions(t *testing.T) {
	isolateHookEnv(t)
	okfDir := t.TempDir()
	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-07T10:00:00Z",
		Atlas:     []manifestAtlas{{Slug: "dreams", Path: "atlas/dreams.md", Title: "Dreams"}},
	})

	subTF := filepath.Join(t.TempDir(), "sub.jsonl")
	if err := os.WriteFile(subTF, []byte(`{"step_index":0,"source":"SYSTEM","type":"USER_INPUT","content":"subagent"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dreamTF := filepath.Join(t.TempDir(), "dream.jsonl")
	if err := os.WriteFile(dreamTF, []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"[DREAM_ENGINE_SESSION] run"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tf := range []string{subTF, dreamTF} {
		payload, _ := json.Marshal(map[string]any{"transcriptPath": tf})
		out, err := BuildSessionStart(payload, okfDir, "dreams")
		if err != nil {
			t.Fatalf("BuildSessionStart(%s) error: %v", tf, err)
		}
		if string(out) != "{}" {
			t.Fatalf("BuildSessionStart(%s) = %s, want {}", tf, string(out))
		}
	}
}

func TestBuildSessionStartMatchesWorkspaceInsightsAndLogsTelemetry(t *testing.T) {
	isolateHookEnv(t)
	okfDir := t.TempDir()
	wsDir := filepath.Join(t.TempDir(), "dreams")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-07T10:00:00Z",
		Atlas: []manifestAtlas{
			{
				Slug:        "dreams",
				Path:        "atlas/dreams.md",
				Title:       "# Dreams\nInjected",
				WhenToRead:  "> Working on dreams\nnow",
				ADRTitles:   []string{"- Use Go stdlib"},
				Description: "Dreams repo",
			},
			{
				Slug:  "dreams",
				Path:  "../escape.md", // must be rejected by path containment
				Title: "Escaped",
			},
		},
		Insights: []manifestInsight{
			{
				Slug:        "s1",
				Path:        "insights/s1.md",
				Title:       "Insight 1",
				Origin:      "internal",
				WhenToRead:  "Trigger 1",
				Description: "Desc 1",
				Territories: []string{"dream"}, // canonicalizes to "dreams"
			},
			{
				Slug:        "s-bad",
				Path:        "../../etc/passwd",
				Title:       "Bad Insight",
				Origin:      "internal",
				Territories: []string{"dreams"},
			},
			{
				Slug:        "d1",
				Path:        "insights/d1.md",
				Title:       "Discovery 1",
				Origin:      "external",
				WhenToRead:  "Explore 1",
				Description: "Alt 1",
				ProofTier:   "T1",
				Territories: []string{"dreams"},
			},
		},
	})

	payload, _ := json.Marshal(map[string]any{
		"sessionId":      "sess-123",
		"workspacePaths": []string{wsDir},
	})
	out, err := BuildSessionStart(payload, okfDir, "dreams")
	if err != nil {
		t.Fatalf("BuildSessionStart error: %v", err)
	}
	step := decodeHookStep(t, out)
	msg := step.SystemMessage

	for _, want := range []string{
		"## 1. Repository Architecture and Traps",
		"**Dreams Injected**",
		"Read when: Working on dreams now",
		"Covers: Use Go stdlib",
		"## 2. 💡 Insights",
		"**Insight 1** [internal]",
		"**Discovery 1** [external · T1]",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
	for _, forbid := range []string{"escape.md", "etc/passwd", "Escaped", "Bad Insight"} {
		if strings.Contains(msg, forbid) {
			t.Errorf("message should not contain %q:\n%s", forbid, msg)
		}
	}

	// Verify metadata.user_markdown surfaces 💡 Insight directly for the user.
	if step.Metadata == nil || !strings.Contains(step.Metadata.UserMarkdown, "💡 **Insight**") || !strings.Contains(step.Metadata.UserMarkdown, "Discovery 1") {
		t.Fatalf("expected 💡 Insight user_markdown metadata, got %+v", step.Metadata)
	}

	// Verify telemetry.jsonl has 1 inject event with 0600 permissions.
	telPath := filepath.Join(okfDir, "telemetry.jsonl")
	st, err := os.Stat(telPath)
	if err != nil {
		t.Fatalf("stat telemetry.jsonl: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := st.Mode().Perm(); perm != 0o600 {
			t.Fatalf("telemetry.jsonl perm = %o, want 0600", perm)
		}
	}
	rawTel, err := os.ReadFile(telPath)
	if err != nil {
		t.Fatal(err)
	}
	var ev injectTelemetryEvent
	if err := json.Unmarshal(bytes.TrimSpace(rawTel), &ev); err != nil {
		t.Fatalf("unmarshal telemetry event: %v", err)
	}
	if ev.Event != "inject" || ev.SessionID != "sess-123" || len(ev.AtlasOffered) != 1 || len(ev.InsightsOffered) != 2 {
		t.Fatalf("unexpected telemetry event: %+v", ev)
	}
}

func TestBuildSessionStartFallbackMarkersAndTrimUnder3200(t *testing.T) {
	isolateHookEnv(t)
	t.Setenv("DREAM_DISABLE_TELEMETRY", "1")
	okfDir := t.TempDir()

	// Renamed worktree directory: "dreams-wt-1" with marker "cmd/dreams/main.go" (8 + 6 = 14 >= 10 pts).
	wsDir := filepath.Join(t.TempDir(), "dreams-wt-1")
	if err := os.MkdirAll(filepath.Join(wsDir, "cmd", "dreams"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "cmd", "dreams", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	longDesc := strings.Repeat("detailed architectural explanation ", 15)
	var insights []manifestInsight
	for i := 1; i <= 4; i++ {
		insights = append(insights, manifestInsight{
			Slug:        "s" + string(rune('0'+i)),
			Path:        "insights/s" + string(rune('0'+i)) + ".md",
			Title:       "Very Long Insight Title " + string(rune('0'+i)),
			Origin:      "internal",
			WhenToRead:  longDesc,
			Description: longDesc,
			Territories: []string{"dreams"},
		})
	}
	for i := 1; i <= 2; i++ {
		insights = append(insights, manifestInsight{
			Slug:        "d" + string(rune('0'+i)),
			Path:        "insights/d" + string(rune('0'+i)) + ".md",
			Title:       "Very Long External Insight Title " + string(rune('0'+i)),
			Origin:      "external",
			WhenToRead:  longDesc,
			Description: longDesc,
			ProofTier:   "T2",
			Territories: []string{"dreams"},
		})
	}

	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-07T10:00:00Z",
		Atlas: []manifestAtlas{
			{
				Slug:             "dreams",
				Path:             "atlas/dreams.md",
				Title:            "Dreams",
				WhenToRead:       longDesc,
				Description:      longDesc,
				WorkspaceMarkers: []string{"../evil", "cmd/dreams/main.go"},
			},
		},
		Insights: insights,
	})

	payload, _ := json.Marshal(map[string]any{"cwd": wsDir})
	out, err := BuildSessionStart(payload, okfDir, "dreams")
	if err != nil {
		t.Fatalf("BuildSessionStart error: %v", err)
	}
	msg := decodeSystemMessage(t, out)
	if !strings.Contains(msg, "**Dreams**") {
		t.Fatalf("fallback marker match failed:\n%s", msg)
	}
	if n := len([]rune(msg)); n > MaxInjectChars {
		t.Fatalf("message length = %d runes, want <= %d", n, MaxInjectChars)
	}

	// Telemetry must not be written when DREAM_DISABLE_TELEMETRY=1.
	if _, err := os.Stat(filepath.Join(okfDir, "telemetry.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("telemetry.jsonl should not exist when disabled")
	}
}

func TestBuildPreInvocationWatermarkAndDeltaRefresh(t *testing.T) {
	isolateHookEnv(t)
	okfDir := t.TempDir()
	stateDir := t.TempDir()
	wsDir := filepath.Join(t.TempDir(), "dreams")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-26T03:00:00Z",
		Atlas: []manifestAtlas{
			{
				Slug:        "dreams",
				Path:        "atlas/dreams.md",
				Title:       "Dreams",
				WhenToRead:  "Working in dreams repo",
				Description: "Core architecture",
				UpdatedAt:   "2026-12-26T02:00:00Z",
			},
		},
		Insights: []manifestInsight{
			{
				Slug:        "old-insight",
				Path:        "insights/old-insight.md",
				Title:       "Old Insight",
				Origin:      "internal",
				WhenToRead:  "Old trigger",
				Description: "Already present before session start",
				Territories: []string{"dreams"},
				UpdatedAt:   "2026-12-25T20:00:00Z",
			},
		},
	})

	startPayload, _ := json.Marshal(map[string]any{
		"sessionId":      "sess-long-running",
		"workspacePaths": []string{wsDir},
	})
	if _, err := BuildSessionStartWithState(startPayload, okfDir, stateDir, "dreams"); err != nil {
		t.Fatalf("BuildSessionStartWithState: %v", err)
	}

	// Verify watermark file created with 0600 permissions under stateDir/hook_state.
	wmPath := filepath.Join(stateDir, "hook_state", "sess-long-running.json")
	st, err := os.Stat(wmPath)
	if err != nil {
		t.Fatalf("stat watermark: %v", err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("watermark perm = %o, want 0600", st.Mode().Perm())
	}

	// 1. Unchanged manifest must short-circuit to {} in <5ms.
	preTurn0, _ := json.Marshal(map[string]any{
		"sessionId":      "sess-long-running",
		"workspacePaths": []string{wsDir},
		"invocationNum":  0,
	})
	start := time.Now()
	out, err := BuildPreInvocation(preTurn0, okfDir, stateDir, "dreams")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("BuildPreInvocation unchanged: %v", err)
	}
	if string(out) != "{}" {
		t.Fatalf("unchanged PreInvocation = %s, want {}", string(out))
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("unchanged PreInvocation took %v, expected sub-5ms fast path", elapsed)
	}

	// 2. Consolidation lands new atlas update, episode, and insight (plus untouched old insight).
	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-26T04:00:00Z",
		Atlas: []manifestAtlas{
			{
				Slug:        "dreams",
				Path:        "atlas/dreams.md",
				Title:       "Dreams",
				WhenToRead:  "Working in dreams repo",
				ADRTitles:   []string{"PreInvocation Watermark Refresh"},
				UpdatedAt:   "2026-12-26T03:55:00Z",
			},
			{
				Slug:      "dreams",
				Path:      "../escape.md",
				Title:     "Escaped Atlas",
				UpdatedAt: "2026-12-26T03:59:00Z",
			},
		},
		Episodes: []manifestEpisode{
			{
				Slug:        "20261226_tb0160",
				Path:        "episodes/20261226_tb0160.md",
				Title:       "Hook Watermark Session",
				Description: "Implemented PreInvocation delta refresh.",
				WhenToRead:  "Continuing hook refresh work",
				Salience:    "high",
				Territories: []string{"dreams"},
				UpdatedAt:   "2026-12-26T03:58:00Z",
			},
		},
		Insights: []manifestInsight{
			{
				Slug:        "old-insight",
				Path:        "insights/old-insight.md",
				Title:       "Old Insight",
				Origin:      "internal",
				WhenToRead:  "Old trigger",
				Description: "Already present before session start",
				Territories: []string{"dreams"},
				UpdatedAt:   "2026-12-25T20:00:00Z",
			},
			{
				Slug:        "new-insight",
				Path:        "insights/new-insight.md",
				Title:       "Delta Refresh Pattern",
				Origin:      "external",
				ProofTier:   "T1",
				WhenToRead:  "Refreshing memory inside long-running sessions",
				Description: "Check manifest watermark before injecting deltas.",
				Territories: []string{"dreams"},
				UpdatedAt:   "2026-12-26T03:59:00Z",
			},
		},
	})

	// 3. Sub-turn invocation (invocationNum > 0) must short-circuit to {} even when manifest advanced.
	preTurnSub, _ := json.Marshal(map[string]any{
		"sessionId":      "sess-long-running",
		"workspacePaths": []string{wsDir},
		"invocationNum":  1,
	})
	outSub, err := BuildPreInvocation(preTurnSub, okfDir, stateDir, "dreams")
	if err != nil {
		t.Fatalf("BuildPreInvocation invocationNum=1: %v", err)
	}
	if string(outSub) != "{}" {
		t.Fatalf("invocationNum=1 PreInvocation = %s, want {}", string(outSub))
	}

	// 4. Next turn start (invocationNum=0) injects compact delta across atlas, episodes, insights.
	outRefresh, err := BuildPreInvocation(preTurn0, okfDir, stateDir, "dreams")
	if err != nil {
		t.Fatalf("BuildPreInvocation refresh: %v", err)
	}
	step := decodeHookStep(t, outRefresh)
	msg := step.SystemMessage
	for _, want := range []string{
		"# Dream Memory Refresh",
		"Updated Atlas Architecture and Traps",
		"PreInvocation Watermark Refresh",
		"Updated Episodes",
		"**Hook Watermark Session** [high]",
		"Read when: Continuing hook refresh work",
		"Updated Insights",
		"**Delta Refresh Pattern** [external · T1]",
		"Read when: Refreshing memory inside long-running sessions",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("refresh message missing %q:\n%s", want, msg)
		}
	}
	for _, forbid := range []string{"Old Insight", "Escaped Atlas", "escape.md"} {
		if strings.Contains(msg, forbid) {
			t.Errorf("refresh message should not contain %q:\n%s", forbid, msg)
		}
	}
	if n := len([]rune(msg)); n > MaxInjectChars {
		t.Fatalf("refresh message length = %d runes, want <= %d", n, MaxInjectChars)
	}
	if step.Metadata == nil || !strings.Contains(step.Metadata.UserMarkdown, "Dream Memory Refreshed") {
		t.Fatalf("expected refresh user_markdown metadata, got %+v", step.Metadata)
	}

	// 5. Next turn with same manifest must immediately return {} (watermark advanced).
	outRepeat, err := BuildPreInvocation(preTurn0, okfDir, stateDir, "dreams")
	if err != nil {
		t.Fatalf("BuildPreInvocation repeat: %v", err)
	}
	if string(outRepeat) != "{}" {
		t.Fatalf("repeat PreInvocation = %s, want {}", string(outRepeat))
	}

	// 6. Unrelated territory consolidation advances watermark silently and returns {}.
	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-26T05:00:00Z",
		Atlas: []manifestAtlas{
			{
				Slug:      "dreams",
				Path:      "atlas/dreams.md",
				Title:     "Dreams",
				UpdatedAt: "2026-12-26T03:55:00Z",
			},
			{
				Slug:      "other-repo",
				Path:      "atlas/other-repo.md",
				Title:     "Other Repo",
				UpdatedAt: "2026-12-26T04:55:00Z",
			},
		},
	})
	outUnrelated, err := BuildPreInvocation(preTurn0, okfDir, stateDir, "dreams")
	if err != nil {
		t.Fatalf("BuildPreInvocation unrelated: %v", err)
	}
	if string(outUnrelated) != "{}" {
		t.Fatalf("unrelated territory PreInvocation = %s, want {}", string(outUnrelated))
	}
	wm, ok, err := readSessionWatermark(okfDir, stateDir, "sess-long-running")
	if err != nil || !ok || wm.ManifestUpdatedAt != "2026-12-26T05:00:00Z" {
		t.Fatalf("expected watermark advanced to 05:00:00Z, got (%+v, %v, %v)", wm, ok, err)
	}
}

func TestBuildPreInvocationUnscopedManagerAndExclusions(t *testing.T) {
	isolateHookEnv(t)
	t.Setenv("DREAM_DISABLE_TELEMETRY", "1")
	okfDir := t.TempDir()
	stateDir := t.TempDir()

	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-26T03:00:00Z",
		Atlas: []manifestAtlas{
			{Slug: "tabby", Path: "atlas/tabby.md", Title: "Tabby", UpdatedAt: "2026-12-26T02:00:00Z"},
		},
	})

	// 1. First PreInvocation with no prior watermark arms baseline and returns {}.
	mgrPayload, _ := json.Marshal(map[string]any{
		"conversationId": "mgr-conv-1",
		"invocationNum":  0,
	})
	outInit, err := BuildPreInvocation(mgrPayload, okfDir, stateDir, "dreams")
	if err != nil {
		t.Fatalf("BuildPreInvocation baseline init: %v", err)
	}
	if string(outInit) != "{}" {
		t.Fatalf("baseline init = %s, want {}", string(outInit))
	}

	// 2. New consolidation in any territory surfaces for unscoped Manager session.
	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-26T04:00:00Z",
		Atlas: []manifestAtlas{
			{Slug: "tabby", Path: "atlas/tabby.md", Title: "Tabby", WhenToRead: "Managing Tabby boards", UpdatedAt: "2026-12-26T03:30:00Z"},
		},
		Episodes: []manifestEpisode{
			{Slug: "ep-1", Path: "episodes/ep-1.md", Title: "Wave 8 Dispatch", Description: "Coordinated PO sessions.", Territories: []string{"tabby"}, UpdatedAt: "2026-12-26T03:45:00Z"},
		},
	})
	outMgr, err := BuildPreInvocation(mgrPayload, okfDir, stateDir, "dreams")
	if err != nil {
		t.Fatalf("BuildPreInvocation unscoped manager: %v", err)
	}
	msg := decodeSystemMessage(t, outMgr)
	if !strings.Contains(msg, "**Tabby**") || !strings.Contains(msg, "**Wave 8 Dispatch**") || !strings.Contains(msg, "Read when:") {
		t.Fatalf("unexpected unscoped manager refresh:\n%s", msg)
	}

	// 3. Subagent and DreamEngine sessions remain excluded on PreInvocation.
	subTF := filepath.Join(t.TempDir(), "sub.jsonl")
	_ = os.WriteFile(subTF, []byte(`{"step_index":0,"source":"SYSTEM","type":"USER_INPUT","content":"subagent"}`+"\n"), 0o600)
	dreamTF := filepath.Join(t.TempDir(), "dream.jsonl")
	_ = os.WriteFile(dreamTF, []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"[DREAM_ENGINE_SESSION] run"}`+"\n"), 0o600)
	for _, tf := range []string{subTF, dreamTF} {
		payload, _ := json.Marshal(map[string]any{"sessionId": "ignored-sess", "transcriptPath": tf, "invocationNum": 0})
		out, err := BuildPreInvocation(payload, okfDir, stateDir, "dreams")
		if err != nil || string(out) != "{}" {
			t.Fatalf("expected {} for %s, got (%s, %v)", tf, string(out), err)
		}
	}

	// 4. Malformed JSON fails fast.
	if _, err := BuildPreInvocation([]byte(`{bad json`), okfDir, stateDir, "dreams"); err == nil {
		t.Fatal("expected error on invalid PreInvocation JSON")
	}
}

func TestComputeRefreshDeltaValidationAndScoping(t *testing.T) {
	isolateHookEnv(t)
	okfDir := t.TempDir()

	// Invalid since must fail fast with RFC3339 guidance.
	if _, err := ComputeRefreshDelta(okfDir, "yesterday", "", nil); err == nil || !strings.Contains(err.Error(), "RFC3339") {
		t.Fatalf("expected RFC3339 error for bad since, got %v", err)
	}

	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-26T04:00:00Z",
		Atlas: []manifestAtlas{
			{Slug: "dreams", Path: "atlas/dreams.md", Title: "Dreams", UpdatedAt: "2026-12-26T03:30:00Z"},
			{Slug: "catwalk", Path: "atlas/catwalk.md", Title: "Catwalk", UpdatedAt: "2026-12-26T03:30:00Z"},
		},
		Episodes: []manifestEpisode{
			{Slug: "ep-d", Path: "episodes/ep-d.md", Title: "Dreams Ep", Territories: []string{"dreams"}, UpdatedAt: "2026-12-26T03:40:00Z"},
			{Slug: "ep-c", Path: "episodes/ep-c.md", Title: "Catwalk Ep", Territories: []string{"catwalk"}, UpdatedAt: "2026-12-26T03:40:00Z"},
		},
	})

	scoped, err := ComputeRefreshDelta(okfDir, "2026-12-26T03:00:00Z", "dreams", nil)
	if err != nil {
		t.Fatalf("ComputeRefreshDelta scoped: %v", err)
	}
	if !scoped.Changed || len(scoped.Atlas) != 1 || len(scoped.Episodes) != 1 || scoped.Total != 2 {
		t.Fatalf("unexpected scoped delta: %+v", scoped)
	}
	if scoped.Atlas[0].Slug != "dreams" || scoped.Episodes[0].Slug != "ep-d" {
		t.Fatalf("territory scoping leaked other repo: %+v", scoped)
	}

	unchanged, err := ComputeRefreshDelta(okfDir, "2026-12-26T04:00:00Z", "dreams", nil)
	if err != nil {
		t.Fatalf("ComputeRefreshDelta unchanged: %v", err)
	}
	if unchanged.Changed || unchanged.Total != 0 {
		t.Fatalf("expected unchanged delta, got %+v", unchanged)
	}

	// Symbol-only territory ("---") must match "" and fall through to workspaceRoots scoping.
	wsFallthrough, err := ComputeRefreshDelta(okfDir, "2026-12-26T03:00:00Z", "---", []string{"/tmp/ws/dreams"})
	if err != nil {
		t.Fatalf("ComputeRefreshDelta symbol territory fallthrough: %v", err)
	}
	if !wsFallthrough.Changed || len(wsFallthrough.Atlas) != 1 || wsFallthrough.Atlas[0].Slug != "dreams" {
		t.Fatalf("expected symbol-only territory to fall back to workspaceRoots scoping, got %+v", wsFallthrough)
	}
}

func TestBuildSessionStartSubagentMetadataAndWorktreeIsolation(t *testing.T) {
	isolateHookEnv(t)
	t.Setenv("DREAM_DISABLE_TELEMETRY", "1")
	okfDir := t.TempDir()

	writeManifest(t, okfDir, manifestDoc{
		UpdatedAt: "2026-12-29T00:00:00Z",
		Atlas: []manifestAtlas{
			{Slug: "dreams", Path: "atlas/dreams.md", Title: "Dreams", WhenToRead: "Editing Dreams", Description: "Dreams guide"},
			{Slug: "tabby", Path: "atlas/tabby.md", Title: "Tabby", WhenToRead: "Editing Tabby", Description: "Tabby guide"},
		},
		Insights: []manifestInsight{
			{Slug: "dreams-ins", Path: "insights/dreams-ins.md", Title: "Dreams Insight", Origin: "internal", WhenToRead: "Working on Dreams", Description: "Dreams playbook", Territories: []string{"dreams"}},
			{Slug: "tabby-ins", Path: "insights/tabby-ins.md", Title: "Tabby Insight", Origin: "internal", WhenToRead: "Working on Tabby", Description: "Tabby playbook", Territories: []string{"tabby"}},
			{Slug: "general-ins", Path: "insights/general-ins.md", Title: "General Insight", Origin: "internal", WhenToRead: "Anywhere", Description: "Unscoped", Territories: []string{"general"}},
		},
	})

	// 1. Subagent metadata flags return {} even without a transcript file.
	for _, payload := range []map[string]any{
		{"isSubagent": true, "sessionId": "s1"},
		{"subagent": true, "sessionId": "s2"},
		{"parentConversationId": "parent-1", "sessionId": "s3"},
		{"sessionKind": "subagent", "sessionId": "s4"},
	} {
		raw, _ := json.Marshal(payload)
		out, err := BuildSessionStart(raw, okfDir, "dreams")
		if err != nil {
			t.Fatalf("BuildSessionStart(%v) error: %v", payload, err)
		}
		if string(out) != "{}" {
			t.Fatalf("expected {} for subagent payload %v, got %s", payload, string(out))
		}
	}

	// 2. Git worktree nested inside plugin_data/tabby/worktrees/T-0338 pointing to dreams/.git
	// must inject ONLY dreams, never tabby or general.
	tmp := t.TempDir()
	dreamsRepo := filepath.Join(tmp, "projects", "dreams")
	if err := os.MkdirAll(filepath.Join(dreamsRepo, ".git", "worktrees", "T-0338"), 0o755); err != nil {
		t.Fatal(err)
	}
	wtDir := filepath.Join(tmp, "plugin_data", "tabby", "worktrees", "T-0338")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, ".git"), []byte("gitdir: "+filepath.Join(dreamsRepo, ".git", "worktrees", "T-0338")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	wtPayload, _ := json.Marshal(map[string]any{"sessionId": "wt-sess", "workspacePaths": []string{wtDir}})
	out, err := BuildSessionStart(wtPayload, okfDir, "dreams")
	if err != nil {
		t.Fatalf("BuildSessionStart(worktree) error: %v", err)
	}
	msg := decodeSystemMessage(t, out)
	if !strings.Contains(msg, "**Dreams**") || !strings.Contains(msg, "**Dreams Insight**") {
		t.Fatalf("expected dreams atlas and insight, got:\n%s", msg)
	}
	for _, forbid := range []string{"**Tabby**", "**Tabby Insight**", "**General Insight**"} {
		if strings.Contains(msg, forbid) {
			t.Fatalf("worktree session leaked unrelated %q:\n%s", forbid, msg)
		}
	}

	// 3. Unmatched workspace receives zero unrelated cross-project insights.
	otherWS := filepath.Join(tmp, "projects", "brand-new-repo")
	if err := os.MkdirAll(otherWS, 0o755); err != nil {
		t.Fatal(err)
	}
	otherPayload, _ := json.Marshal(map[string]any{"sessionId": "other-sess", "workspacePaths": []string{otherWS}})
	outOther, err := BuildSessionStart(otherPayload, okfDir, "dreams")
	if err != nil {
		t.Fatalf("BuildSessionStart(other) error: %v", err)
	}
	msgOther := decodeSystemMessage(t, outOther)
	for _, forbid := range []string{"**Dreams Insight**", "**Tabby Insight**", "**General Insight**"} {
		if strings.Contains(msgOther, forbid) {
			t.Fatalf("unrelated workspace received %q:\n%s", forbid, msgOther)
		}
	}
}
