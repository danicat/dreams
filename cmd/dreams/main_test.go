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

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/setup"
	"github.com/danicat/dreams/internal/store"
)

func seedTestBundle(t *testing.T, okfDir string) {
	t.Helper()
	if err := store.EnsureBundle(okfDir); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	// Active insight card.
	err := okf.WriteDoc(okfDir, "insights/streaming-jsonl.md", okf.CardMeta{
		OKFVersion:  okf.Version,
		Type:        "insight",
		Origin:      "internal",
		Status:      "active",
		Title:       "Streaming JSONL Scanning",
		Description: "Use bufio.Reader.ReadBytes for arbitrary line lengths.",
		WhenToRead:  "Parsing large JSONL transcripts.",
		Score:       75,
		Territories: []string{"dreams"},
	}, "# Streaming JSONL Scanning\n\nBody text.\n")
	if err != nil {
		t.Fatalf("write schema: %v", err)
	}

	// Archived insight card in graveyard/.
	err = okf.WriteDoc(okfDir, "graveyard/old-pattern.md", okf.CardMeta{
		OKFVersion:  okf.Version,
		Type:        "insight",
		Origin:      "internal",
		Status:      "archived",
		Title:       "Old Pattern",
		Description: "Archived pattern ready to revive.",
		WhenToRead:  "Reviving legacy behavior.",
		Score:       10,
		Territories: []string{"dreams"},
	}, "# Old Pattern\n\nArchived body.\n")
	if err != nil {
		t.Fatalf("write graveyard card: %v", err)
	}

	if _, err := store.RenderBundleViews(okfDir, true); err != nil {
		t.Fatalf("RenderBundleViews: %v", err)
	}
}

func isolateCLIEnv(t *testing.T) {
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
	t.Setenv("DREAM_DISABLE_TELEMETRY", "1")
}

func TestCLIHookSessionStart(t *testing.T) {
	isolateCLIEnv(t)
	okfDir := t.TempDir()

	var stdout, stderr bytes.Buffer
	code := runCLI(context.Background(), []string{"--okf-dir", okfDir, "hook", "session-start"}, strings.NewReader(`{}`), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Not Yet Initialized") {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
}

func TestCLIStatusRecallTraceReviveStatsAndSyncDryRun(t *testing.T) {
	isolateCLIEnv(t)
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	seedTestBundle(t, okfDir)

	// 1. status --skip-transcript-check
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--okf-dir", okfDir, "--brain-dir", brainDir, "status", "--skip-transcript-check"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("status exit = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Insights:         1") || !strings.Contains(stdout.String(), "Graveyard:        1") {
			t.Fatalf("unexpected status output:\n%s", stdout.String())
		}
	}

	// 2. recall --all
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--okf-dir", okfDir, "recall", "--all"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("recall exit = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Streaming JSONL Scanning") {
			t.Fatalf("unexpected recall output:\n%s", stdout.String())
		}
	}

	// 3. trace streaming-jsonl
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--okf-dir", okfDir, "trace", "streaming-jsonl"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("trace exit = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "# Trace: Streaming JSONL Scanning") {
			t.Fatalf("unexpected trace output:\n%s", stdout.String())
		}
	}

	// 4. revive old-pattern
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--okf-dir", okfDir, "revive", "old-pattern"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("revive exit = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Revived old-pattern") {
			t.Fatalf("unexpected revive output:\n%s", stdout.String())
		}
		if _, err := os.Stat(filepath.Join(okfDir, "insights", "old-pattern.md")); err != nil {
			t.Fatalf("revived insight missing: %v", err)
		}
	}

	// 5. stats --json --no-harvest
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--okf-dir", okfDir, "--brain-dir", brainDir, "stats", "--json", "--no-harvest"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("stats exit = %d, stderr = %s", code, stderr.String())
		}
		var parsed map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
			t.Fatalf("invalid stats JSON: %v\n%s", err, stdout.String())
		}
	}

	// 6. run --sync-only --dry-run
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--okf-dir", okfDir, "--brain-dir", brainDir, "run", "--sync-only", "--dry-run"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("run --sync-only --dry-run exit = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Dry run (sync-only)") || !strings.Contains(stdout.String(), "insights=2") {
			t.Fatalf("unexpected sync-only dry-run output:\n%s", stdout.String())
		}
	}

	// 7. mcp starts cleanly and exits 0 when context is cancelled
	{
		var stdout, stderr bytes.Buffer
		cancelCtx, cancel := context.WithCancel(context.Background())
		cancel()
		code := runCLI(cancelCtx, []string{"--data-dir", t.TempDir(), "--okf-dir", okfDir, "--brain-dir", brainDir, "mcp"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("mcp cancelled exit = %d, stderr = %s", code, stderr.String())
		}
	}
}

func TestCLIStdioBootstrapAndSetupAuth(t *testing.T) {
	isolateCLIEnv(t)

	// 1. --version prints name and version and exits 0.
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--version"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("--version exit = %d, stderr = %s", code, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "dreams "+version {
			t.Fatalf("--version stdout = %q, want %q", got, "dreams "+version)
		}
	}

	// 2. Unexpanded ${PLUGIN_DATA} placeholder is rejected with exit code 2.
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", "${PLUGIN_DATA}", "setup", "auth", "--path"}, strings.NewReader(""), &stdout, &stderr)
		if code != 2 {
			t.Fatalf("unexpanded --data-dir exit = %d, want 2 (stderr=%s)", code, stderr.String())
		}
	}
	{
		t.Setenv("PLUGIN_DATA", "${PLUGIN_DATA}")
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"setup", "auth", "--path"}, strings.NewReader(""), &stdout, &stderr)
		if code != 2 {
			t.Fatalf("unexpanded PLUGIN_DATA exit = %d, want 2 (stderr=%s)", code, stderr.String())
		}
		t.Setenv("PLUGIN_DATA", "")
	}

	// 3. Zero-arg invocation starts MCP stdio server and exits 0 cleanly on stdin EOF.
	{
		dataDir := t.TempDir()
		okfDir := t.TempDir()
		brainDir := t.TempDir()
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "--okf-dir", okfDir, "--brain-dir", brainDir}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("zero-arg MCP EOF exit = %d, stderr = %s", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("zero-arg MCP EOF must keep stdout clean, got: %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "starting Dreams MCP stdio server") {
			t.Fatalf("expected structured startup log on stderr, got: %q", stderr.String())
		}
	}

	// 4. setup auth --path, --init, --enterprise, --check against --data-dir.
	dataDir := t.TempDir()
	wantEnvPath := filepath.Join(dataDir, ".env")

	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "setup", "auth", "--path"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("setup auth --path exit = %d, stderr = %s", code, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != wantEnvPath {
			t.Fatalf("setup auth --path = %q, want %q", got, wantEnvPath)
		}
	}

	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "setup", "auth", "--init"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("setup auth --init exit = %d, stderr = %s", code, stderr.String())
		}
		info, err := os.Stat(wantEnvPath)
		if err != nil {
			t.Fatalf("stat initialized .env: %v", err)
		}
		if runtime.GOOS != "windows" {
			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Errorf(".env perm = %04o, want 0600", perm)
			}
		}
	}

	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "setup", "auth", "--check"}, strings.NewReader(""), &stdout, &stderr)
		if code == 0 {
			t.Fatalf("setup auth --check on unconfigured .env should fail, stdout=%s", stdout.String())
		}
	}

	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "setup", "auth", "--enterprise", "demo-proj", "--location", "us-central1"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("setup auth --enterprise exit = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "demo-proj") || !strings.Contains(stdout.String(), "us-central1") {
			t.Fatalf("unexpected --enterprise output: %s", stdout.String())
		}
	}

	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "setup", "auth", "--check"}, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("setup auth --check after --enterprise exit = %d, stdout=%s stderr=%s", code, stdout.String(), stderr.String())
		}
		if !strings.Contains(stdout.String(), "Configured: true") || !strings.Contains(stdout.String(), "demo-proj") {
			t.Fatalf("unexpected --check output:\n%s", stdout.String())
		}
	}
}

func TestCLIRunUsesSettingsJSONAndIgnoresLegacyConfigJSON(t *testing.T) {
	isolateCLIEnv(t)
	dataDir := t.TempDir()
	okfDir := t.TempDir()
	brainDir := t.TempDir()
	seedTestBundle(t, okfDir)

	// Write intentionally corrupt legacy <okfDir>/config.json: if cmdRun ever reads it, it will fail.
	if err := os.WriteFile(filepath.Join(okfDir, "config.json"), []byte("{not-valid-json"), 0o600); err != nil {
		t.Fatalf("seed corrupt legacy config.json: %v", err)
	}

	// Write valid canonical ${PLUGIN_DATA}/settings.json.
	st, err := setup.NewSettingsStore(dataDir, "")
	if err != nil {
		t.Fatalf("NewSettingsStore: %v", err)
	}
	if _, err := setup.SaveSettings(st, setup.RuntimeConfig{
		DefaultModel: "fake-model-alpha",
		ProjectsDir:  filepath.Join(t.TempDir(), "projects"),
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	// dreams run --dry-run must succeed using ${PLUGIN_DATA}/settings.json and ignore <okfDir>/config.json.
	var stdout, stderr bytes.Buffer
	code := runCLI(context.Background(), []string{
		"--data-dir", dataDir,
		"--okf-dir", okfDir,
		"--brain-dir", brainDir,
		"run", "--dry-run",
	}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run --dry-run exit = %d, stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	// Corrupt ${PLUGIN_DATA}/settings.json must fail fast (zero silent fallback).
	if err := os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte("{corrupt"), 0o600); err != nil {
		t.Fatalf("write corrupt settings.json: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	code = runCLI(context.Background(), []string{
		"--data-dir", dataDir,
		"--okf-dir", okfDir,
		"--brain-dir", brainDir,
		"run", "--dry-run",
	}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 {
		t.Fatalf("expected non-zero exit on corrupt settings.json, stdout=%s", stdout.String())
	}
}

func TestCLIHookPreInvocationLifecycle(t *testing.T) {
	isolateCLIEnv(t)
	okfDir := t.TempDir()
	dataDir := t.TempDir()
	seedTestBundle(t, okfDir)

	// 1. Unknown hook subcommand fails fast with exit code 2.
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "--okf-dir", okfDir, "hook", "unknown"}, strings.NewReader(`{}`), &stdout, &stderr)
		if code != 2 {
			t.Fatalf("unknown hook exit = %d, want 2", code)
		}
	}

	// 2. session-start records initial watermark.
	sessionPayload := `{"sessionId":"cli-sess-1","invocationNum":0}`
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "--okf-dir", okfDir, "hook", "session-start"}, strings.NewReader(sessionPayload), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("hook session-start exit = %d, stderr = %s", code, stderr.String())
		}
	}

	// 3. Immediate pre-invocation with unchanged manifest returns {}.
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "--okf-dir", okfDir, "hook", "pre-invocation"}, strings.NewReader(sessionPayload), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("hook pre-invocation unchanged exit = %d, stderr = %s", code, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "{}" {
			t.Fatalf("unchanged pre-invocation stdout = %q, want {}", got)
		}
	}

	// 4. Write a new episode + insight strictly after the initial watermark and rebuild manifest.
	err := okf.WriteDoc(okfDir, "episodes/20261226_refresh_cli.md", okf.CardMeta{
		OKFVersion:  okf.Version,
		Type:        "episode",
		Status:      "active",
		Title:       "CLI Refresh Episode",
		Description: "Captured after session start.",
		WhenToRead:  "Testing CLI pre-invocation refresh",
		Salience:    "high",
		Territories: []string{"dreams"},
		Generated:   &okf.GeneratedInfo{At: "2099-01-01T00:00:00Z"},
	}, "# CLI Refresh Episode\n\nBody.\n")
	if err != nil {
		t.Fatalf("write episode: %v", err)
	}
	if _, err := store.RenderBundleViews(okfDir, true); err != nil {
		t.Fatalf("RenderBundleViews: %v", err)
	}
	// Advance manifest.json updated_at deterministically to avoid same-second timestamp collision.
	manifestPath := filepath.Join(okfDir, "manifest.json")
	rawM, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(rawM, &m); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	m["updated_at"] = "2099-01-01T00:00:01Z"
	newM, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(manifestPath, newM, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	// 5. Next pre-invocation injects the delta refresh.
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "--okf-dir", okfDir, "hook", "pre-invocation"}, strings.NewReader(sessionPayload), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("hook pre-invocation refresh exit = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Dream Memory Refresh") || !strings.Contains(stdout.String(), "CLI Refresh Episode") {
			t.Fatalf("unexpected pre-invocation refresh output:\n%s", stdout.String())
		}
	}

	// 6. Follow-up pre-invocation returns {} again.
	{
		var stdout, stderr bytes.Buffer
		code := runCLI(context.Background(), []string{"--data-dir", dataDir, "--okf-dir", okfDir, "hook", "pre-invocation"}, strings.NewReader(sessionPayload), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("hook pre-invocation second pass exit = %d, stderr = %s", code, stderr.String())
		}
		if got := strings.TrimSpace(stdout.String()); got != "{}" {
			t.Fatalf("second pre-invocation stdout = %q, want {}", got)
		}
	}
}
