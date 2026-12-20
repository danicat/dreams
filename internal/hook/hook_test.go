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

func TestBuildSessionStartUninitialized(t *testing.T) {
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
	t.Setenv("DREAM_DISABLE_TELEMETRY", "")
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

func TestRunSessionStartIO(t *testing.T) {
	t.Setenv("DREAM_DISABLE_TELEMETRY", "1")
	okfDir := t.TempDir()
	var buf bytes.Buffer
	if err := RunSessionStart(strings.NewReader(`{}`), &buf, okfDir); err != nil {
		t.Fatalf("RunSessionStart error: %v", err)
	}
	msg := decodeSystemMessage(t, bytes.TrimSpace(buf.Bytes()))
	if !strings.Contains(msg, "Not Yet Initialized") {
		t.Fatalf("unexpected RunSessionStart output: %s", msg)
	}
}
