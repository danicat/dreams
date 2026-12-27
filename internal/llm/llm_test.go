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

package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danicat/mcp-app-kit/auth"
	"github.com/danicat/mcp-app-kit/auth/gemini"
	"google.golang.org/genai"
)

// Compile-time check that GenAIClient implements Client.
var _ Client = (*GenAIClient)(nil)

func isolateLLMEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, k := range []string{
		"PLUGIN_DATA",
		"GEMINI_API_KEY",
		"GOOGLE_API_KEY",
		"GOOGLE_GENAI_USE_ENTERPRISE",
		"GOOGLE_GENAI_USE_VERTEXAI",
		"GOOGLE_CLOUD_PROJECT",
		"GOOGLE_CLOUD_LOCATION",
		"GOOGLE_APPLICATION_CREDENTIALS",
	} {
		t.Setenv(k, "")
	}
}

func TestDryRunWithoutCredentials(t *testing.T) {
	isolateLLMEnv(t)

	cli, err := NewClient(context.Background())
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	resp, err := cli.GenerateJSON(context.Background(), JSONRequest{
		Model:         "fake-model-alpha",
		Prompt:        "hello world",
		ThinkingLevel: DefaultThinkingLevel,
		Grounded:      true,
		DryRun:        true,
	})
	if err != nil {
		t.Fatalf("GenerateJSON(DryRun) error = %v", err)
	}
	if !resp.DryRun {
		t.Fatalf("expected DryRun=true")
	}
	if resp.Data["_dry_run"] != true {
		t.Fatalf("expected _dry_run=true, got %#v", resp.Data["_dry_run"])
	}
	if resp.Data["model"] != "fake-model-alpha" {
		t.Fatalf("expected model=fake-model-alpha, got %#v", resp.Data["model"])
	}
	if len(resp.Raw) == 0 {
		t.Fatalf("expected non-empty raw JSON in dry run")
	}

	drResp, err := cli.DeepResearch(context.Background(), DeepResearchRequest{
		Prompt: "investigate something",
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("DeepResearch(DryRun) error = %v", err)
	}
	if !drResp.DryRun {
		t.Fatalf("expected DeepResearch DryRun=true")
	}
}

func TestGenerateJSONGroundedAndCitations(t *testing.T) {
	var capturedBody map[string]any
	var capturedPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if err := json.Unmarshal(body, &capturedBody); err != nil {
			t.Errorf("unmarshal request body: %v", err)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"candidates": [{
				"content": {
					"role": "model",
					"parts": [{"text": "{\"skip_reason\":\"\",\"episodes\":[]}"}]
				},
				"groundingMetadata": {
					"groundingChunks": [
						{"web": {"uri": "https://example.com/a", "title": "Doc A"}},
						{"web": {"uri": "https://example.com/a", "title": "Doc A Duplicate"}},
						{"web": {"uri": "https://example.com/b", "title": ""}}
					]
				},
				"urlContextMetadata": {
					"urlMetadata": [
						{"retrievedUrl": "https://example.com/b"},
						{"retrievedUrl": "https://example.com/c"}
					]
				}
			}],
			"usageMetadata": {
				"promptTokenCount": 120,
				"candidatesTokenCount": 45,
				"thoughtsTokenCount": 30,
				"totalTokenCount": 195
			}
		}`))
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("test-api-key-value"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	resp, err := cli.GenerateJSON(context.Background(), JSONRequest{
		Model:             "fake-model-alpha",
		SystemInstruction: "You are a test extractor.",
		Prompt:            "Analyze this delta.",
		Schema:            MapSchema(),
		ThinkingLevel:     DefaultThinkingLevel,
		Grounded:          true,
	})
	if err != nil {
		t.Fatalf("GenerateJSON() error = %v", err)
	}

	if !strings.Contains(capturedPath, "fake-model-alpha:generateContent") {
		t.Fatalf("unexpected request path %q", capturedPath)
	}

	// Verify generationConfig fields.
	genCfg, ok := capturedBody["generationConfig"].(map[string]any)
	if !ok {
		t.Fatalf("missing generationConfig in request: %#v", capturedBody)
	}
	if genCfg["responseMimeType"] != "application/json" {
		t.Fatalf("responseMimeType = %#v, want application/json", genCfg["responseMimeType"])
	}
	if genCfg["responseJsonSchema"] == nil {
		t.Fatalf("expected responseJsonSchema to be populated")
	}
	thinkingCfg, ok := genCfg["thinkingConfig"].(map[string]any)
	if !ok || thinkingCfg["thinkingLevel"] != "MEDIUM" {
		t.Fatalf("thinkingConfig = %#v, want thinkingLevel=MEDIUM", genCfg["thinkingConfig"])
	}

	// Verify grounded tools.
	tools, ok := capturedBody["tools"].([]any)
	if !ok || len(tools) != 2 {
		t.Fatalf("expected 2 grounded tools, got %#v", capturedBody["tools"])
	}

	// Verify parsed JSON and citations deduplication.
	if _, ok := resp.Data["episodes"]; !ok {
		t.Fatalf("expected episodes key in parsed response, got %#v", resp.Data)
	}
	if len(resp.Citations) != 3 {
		t.Fatalf("len(Citations) = %d, want 3: %#v", len(resp.Citations), resp.Citations)
	}
	if resp.Citations[0] != (Citation{Title: "Doc A", URL: "https://example.com/a"}) {
		t.Fatalf("Citations[0] = %#v", resp.Citations[0])
	}
	if resp.Citations[1] != (Citation{Title: "https://example.com/b", URL: "https://example.com/b"}) {
		t.Fatalf("Citations[1] = %#v", resp.Citations[1])
	}
	if resp.Citations[2] != (Citation{Title: "https://example.com/c", URL: "https://example.com/c"}) {
		t.Fatalf("Citations[2] = %#v", resp.Citations[2])
	}

	// Verify usage extraction.
	if resp.Usage.PromptTokens != 120 || resp.Usage.CandidatesTokens != 45 || resp.Usage.ThoughtsTokens != 30 || resp.Usage.TotalTokens != 195 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestGenerateJSONStripsMarkdownFenceAndFailsOnInvalidJSON(t *testing.T) {
	var mode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch mode.Load() {
		case 0:
			_, _ = w.Write([]byte(`{
				"candidates": [{
					"content": {
						"role": "model",
						"parts": [{"text": "` + "```json\\n{\\\"ok\\\":true}\\n```" + `"}]
					}
				}]
			}`))
		case 1:
			_, _ = w.Write([]byte(`{
				"candidates": [{
					"content": {
						"role": "model",
						"parts": [{"text": "not valid json GEMINI_API_KEY=test-secret-value-invalid-json"}]
					}
				}]
			}`))
		}
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("test-api-key-value"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	resp, err := cli.GenerateJSON(context.Background(), JSONRequest{Prompt: "fence"})
	if err != nil {
		t.Fatalf("GenerateJSON(fenced) error = %v", err)
	}
	if resp.Data["ok"] != true {
		t.Fatalf("expected ok=true, got %#v", resp.Data)
	}

	mode.Store(1)
	_, err = cli.GenerateJSON(context.Background(), JSONRequest{Prompt: "invalid"})
	if err == nil {
		t.Fatalf("expected error on invalid JSON")
	}
	if strings.Contains(err.Error(), "test-secret-value-invalid-json") {
		t.Fatalf("secret leaked in error message: %v", err)
	}
}

func TestGenerateJSONErrorClassifiesWithoutLeakingSecrets(t *testing.T) {
	secret := "test-super-secret-leak-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":401,"message":"API key invalid: ` + secret + `"}}`))
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey(secret),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	_, err = cli.GenerateJSON(context.Background(), JSONRequest{Prompt: "fail"})
	if err == nil {
		t.Fatalf("expected error on 401")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked in HTTP error: %v", err)
	}
	if !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("expected classified HTTP 401 error, got: %v", err)
	}
}

func TestDeepResearchPollingAndCitations(t *testing.T) {
	var polls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/interactions"):
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			if body["background"] != true {
				t.Errorf("expected background=true, got %#v", body["background"])
			}
			if body["agent"] != DefaultDeepResearchAgent() {
				t.Errorf("unexpected agent %#v, want %q", body["agent"], DefaultDeepResearchAgent())
			}
			_, _ = w.Write([]byte(`{"id":"dr-run-123","status":"queued"}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/interactions/dr-run-123"):
			n := polls.Add(1)
			if n == 1 {
				_, _ = w.Write([]byte(`{"id":"dr-run-123","status":"in_progress"}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"id": "dr-run-123",
				"status": "completed",
				"steps": [
					{
						"type": "model_output",
						"content": [
							{
								"type": "text",
								"text": "Deep research report body.",
								"annotations": [
									{"type": "url_citation", "url": "https://spec.example.org/1", "title": "Spec 1"},
									{"type": "url_citation", "url": "https://spec.example.org/1", "title": "Spec 1 Dup"},
									{"type": "url_citation", "url": "https://spec.example.org/2"}
								]
							}
						]
					}
				],
				"usage": {
					"total_input_tokens": 500,
					"total_output_tokens": 900,
					"total_tokens": 1400
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"unexpected route ` + r.Method + ` ` + r.URL.Path + `"}}`))
		}
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("test-api-key-value"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	resp, err := cli.DeepResearch(context.Background(), DeepResearchRequest{
		Prompt:       "Compare upstream approaches.",
		PollInterval: 5 * time.Millisecond,
		Timeout:      2 * time.Second,
	})
	if err != nil {
		t.Fatalf("DeepResearch() error = %v", err)
	}
	if resp.ID != "dr-run-123" {
		t.Fatalf("resp.ID = %q, want dr-run-123", resp.ID)
	}
	if resp.Report != "Deep research report body." {
		t.Fatalf("resp.Report = %q", resp.Report)
	}
	if len(resp.Citations) != 2 {
		t.Fatalf("len(Citations) = %d, want 2: %#v", len(resp.Citations), resp.Citations)
	}
	if resp.Citations[0] != (Citation{Title: "Spec 1", URL: "https://spec.example.org/1"}) {
		t.Fatalf("Citations[0] = %#v", resp.Citations[0])
	}
	if resp.Citations[1] != (Citation{Title: "https://spec.example.org/2", URL: "https://spec.example.org/2"}) {
		t.Fatalf("Citations[1] = %#v", resp.Citations[1])
	}
	if resp.Usage.PromptTokens != 500 || resp.Usage.CandidatesTokens != 900 || resp.Usage.TotalTokens != 1400 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
	if polls.Load() < 2 {
		t.Fatalf("expected at least 2 polls, got %d", polls.Load())
	}
}

func TestDeepResearchTerminalFailuresAndTimeout(t *testing.T) {
	terminalStatuses := []string{"failed", "cancelled", "incomplete", "budget_exceeded"}
	for _, status := range terminalStatuses {
		t.Run("status_"+status, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPost {
					_, _ = w.Write([]byte(`{"id":"dr-fail-1","status":"in_progress"}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"dr-fail-1","status":"` + status + `","errors":[{"code":"ERR","message":"bad token: test-terminal-secret-value"}]}`))
			}))
			defer srv.Close()

			cli, err := NewClient(context.Background(),
				WithAPIKey("test-api-key-value"),
				WithBaseURL(srv.URL),
				WithAPIVersion("v1beta"),
				WithHTTPClient(srv.Client()),
			)
			if err != nil {
				t.Fatalf("NewClient() error = %v", err)
			}

			_, err = cli.DeepResearch(context.Background(), DeepResearchRequest{
				Prompt:       "fail fast",
				PollInterval: 5 * time.Millisecond,
				Timeout:      2 * time.Second,
			})
			if err == nil {
				t.Fatalf("expected error for status %q", status)
			}
			if !strings.Contains(err.Error(), status) {
				t.Fatalf("expected status %q in error: %v", status, err)
			}
			if strings.Contains(err.Error(), "test-terminal-secret-value") {
				t.Fatalf("secret leaked in terminal error: %v", err)
			}
		})
	}

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"dr-slow-1","status":"in_progress"}`))
		}))
		defer srv.Close()

		cli, err := NewClient(context.Background(),
			WithAPIKey("test-api-key-value"),
			WithBaseURL(srv.URL),
			WithAPIVersion("v1beta"),
			WithHTTPClient(srv.Client()),
		)
		if err != nil {
			t.Fatalf("NewClient() error = %v", err)
		}

		_, err = cli.DeepResearch(context.Background(), DeepResearchRequest{
			Prompt:       "slow run",
			PollInterval: 5 * time.Millisecond,
			Timeout:      40 * time.Millisecond,
		})
		if err == nil {
			t.Fatalf("expected timeout error")
		}
		if !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("expected timeout message, got: %v", err)
		}
	})

	t.Run("invalid_run_id", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"../escape","status":"in_progress"}`))
		}))
		defer srv.Close()

		cli, err := NewClient(context.Background(),
			WithAPIKey("test-api-key-value"),
			WithBaseURL(srv.URL),
			WithAPIVersion("v1beta"),
			WithHTTPClient(srv.Client()),
		)
		if err != nil {
			t.Fatalf("NewClient() error = %v", err)
		}

		_, err = cli.DeepResearch(context.Background(), DeepResearchRequest{
			Prompt:       "bad id",
			PollInterval: 5 * time.Millisecond,
			Timeout:      time.Second,
		})
		if err == nil || !strings.Contains(err.Error(), "invalid interaction id") {
			t.Fatalf("expected invalid interaction id error, got: %v", err)
		}
	})
}

func TestClassifyRateLimitAndRetryable(t *testing.T) {
	if !isRetryableError(gemini.ErrRateLimited) {
		t.Fatal("expected gemini.ErrRateLimited to be retryable")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":429,"message":"quota exhausted for secret-key-429","status":"RESOURCE_EXHAUSTED"}}`))
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("secret-key-429"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
		WithRetryDelays(nil),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	_, err = cli.GenerateJSON(context.Background(), JSONRequest{Prompt: "rate limit"})
	if err == nil {
		t.Fatal("expected 429 error")
	}
	if !errors.Is(err, gemini.ErrRateLimited) {
		t.Fatalf("expected errors.Is(err, gemini.ErrRateLimited), got: %v", err)
	}
	if strings.Contains(err.Error(), "secret-key-429") {
		t.Fatalf("secret leaked in 429 error: %v", err)
	}
}

func TestWithAuthStoreHotReloadAndNoEnvLeak(t *testing.T) {
	isolateLLMEnv(t)
	// Even when process env has credentials, auth.Store must ignore os.Environ().
	t.Setenv("GEMINI_API_KEY", "ambient-env-key-ignored")

	var seenKeys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("x-goog-api-key")
		if key == "" {
			key = r.URL.Query().Get("key")
		}
		seenKeys = append(seenKeys, key)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"{\"ok\":true}"}]}}]}`))
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	prov := gemini.NewProvider(
		gemini.WithBaseURL(srv.URL),
		gemini.WithAPIVersion("v1beta"),
		gemini.WithHTTPClient(srv.Client()),
	)
	store, err := auth.NewStore(auth.StoreOptions{
		DataDir:  dataDir,
		Provider: prov,
	})
	if err != nil {
		t.Fatalf("auth.NewStore: %v", err)
	}

	cli, err := NewClient(context.Background(),
		WithAuthStore(store),
		WithProvider(prov),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	// Unconfigured store must report unconfigured despite ambient env var.
	st := cli.CheckAuth(context.Background())
	if st.Configured || st.Backend != auth.BackendNone {
		t.Fatalf("unconfigured CheckAuth() = %+v", st)
	}

	// Write first API key to .env and reload.
	envPath := filepath.Join(dataDir, ".env")
	if err := os.WriteFile(envPath, []byte("GEMINI_API_KEY=key-revision-1\n"), 0o600); err != nil {
		t.Fatalf("write .env v1: %v", err)
	}
	if _, err := store.Reload(); err != nil {
		t.Fatalf("store.Reload v1: %v", err)
	}
	st = cli.CheckAuth(context.Background())
	if !st.Configured || st.Backend != auth.BackendAPIKey || st.Source != auth.EnvGeminiAPIKey {
		t.Fatalf("v1 CheckAuth() = %+v", st)
	}
	rawJSON, _ := json.Marshal(st)
	if strings.Contains(string(rawJSON), "key-revision-1") {
		t.Fatalf("AuthStatus leaked raw API key: %s", string(rawJSON))
	}

	if _, err := cli.GenerateJSON(context.Background(), JSONRequest{Prompt: "call 1"}); err != nil {
		t.Fatalf("GenerateJSON call 1: %v", err)
	}

	// Rotate API key in .env and reload -> client must rebuild on new snapshot revision.
	if err := os.WriteFile(envPath, []byte("GEMINI_API_KEY=key-revision-2\n"), 0o600); err != nil {
		t.Fatalf("write .env v2: %v", err)
	}
	if _, err := store.Reload(); err != nil {
		t.Fatalf("store.Reload v2: %v", err)
	}
	if _, err := cli.GenerateJSON(context.Background(), JSONRequest{Prompt: "call 2"}); err != nil {
		t.Fatalf("GenerateJSON call 2: %v", err)
	}

	if len(seenKeys) != 2 || seenKeys[0] != "key-revision-1" || seenKeys[1] != "key-revision-2" {
		t.Fatalf("expected live client hot-reload across key revisions, got keys=%v", seenKeys)
	}

	// Switch to Gemini Enterprise config -> CheckAuth reflects Enterprise cleanly without secrets.
	if _, err := store.ConfigureEnterprise("my-gcp-project", "us-central1"); err != nil {
		t.Fatalf("ConfigureEnterprise: %v", err)
	}
	st = cli.CheckAuth(context.Background())
	if !st.Configured || st.Backend != auth.BackendEnterprise || st.Project != "my-gcp-project" || st.Location != "us-central1" {
		t.Fatalf("enterprise CheckAuth() = %+v", st)
	}

	// Inline client options (without authStore) also never leak secrets or read os.Environ.
	inlineCli, err := NewClient(context.Background(),
		WithBackend(genai.BackendGeminiAPI),
		WithAPIKey("inline-secret-key"),
	)
	if err != nil {
		t.Fatalf("NewClient inline: %v", err)
	}
	st = inlineCli.CheckAuth(context.Background())
	if !st.Configured || st.Backend != auth.BackendAPIKey {
		t.Fatalf("inline CheckAuth() = %+v", st)
	}
	rawJSON, _ = json.Marshal(st)
	if strings.Contains(string(rawJSON), "inline-secret-key") {
		t.Fatalf("inline AuthStatus leaked raw API key: %s", string(rawJSON))
	}

	// WithSnapshot binds a fixed offline auth.Snapshot cleanly.
	snapCli, err := NewClient(context.Background(),
		WithSnapshot(auth.NewSnapshot(map[string]string{
			auth.EnvUseEnterprise: "true",
			auth.EnvCloudProject:  "snap-proj",
			auth.EnvCloudLocation: "global",
		}, prov)),
		WithProvider(prov),
	)
	if err != nil {
		t.Fatalf("NewClient WithSnapshot: %v", err)
	}
	st = snapCli.CheckAuth(context.Background())
	if !st.Configured || st.Backend != auth.BackendEnterprise || st.Project != "snap-proj" {
		t.Fatalf("WithSnapshot CheckAuth() = %+v", st)
	}
}

func TestWithAuthStoreAutoReloadsExternalEnvEdits(t *testing.T) {
	isolateLLMEnv(t)
	var seenKeys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("x-goog-api-key")
		if key == "" {
			key = r.URL.Query().Get("key")
		}
		seenKeys = append(seenKeys, key)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"{\"ok\":true}"}]}}]}`))
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	prov := gemini.NewProvider(
		gemini.WithBaseURL(srv.URL),
		gemini.WithAPIVersion("v1beta"),
		gemini.WithHTTPClient(srv.Client()),
	)
	store, err := auth.NewStore(auth.StoreOptions{
		DataDir:  dataDir,
		Provider: prov,
	})
	if err != nil {
		t.Fatalf("auth.NewStore: %v", err)
	}
	cli, err := NewClient(context.Background(),
		WithAuthStore(store),
		WithProvider(prov),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	if st := cli.CheckAuth(context.Background()); st.Configured {
		t.Fatalf("expected initially unconfigured auth, got %+v", st)
	}

	// External on-disk edit #1 WITHOUT calling store.Reload().
	envPath := filepath.Join(dataDir, ".env")
	if err := os.WriteFile(envPath, []byte("GEMINI_API_KEY=external-key-v1\n"), 0o600); err != nil {
		t.Fatalf("write .env v1: %v", err)
	}
	if st := cli.CheckAuth(context.Background()); !st.Configured || st.Backend != auth.BackendAPIKey {
		t.Fatalf("CheckAuth did not pick up external .env creation: %+v", st)
	}
	if _, err := cli.GenerateJSON(context.Background(), JSONRequest{Prompt: "ext 1"}); err != nil {
		t.Fatalf("GenerateJSON ext 1: %v", err)
	}

	// External on-disk edit #2 WITHOUT calling store.Reload() — sdkClient must reload automatically.
	if err := os.WriteFile(envPath, []byte("GEMINI_API_KEY=external-key-v2\n"), 0o600); err != nil {
		t.Fatalf("write .env v2: %v", err)
	}
	if _, err := cli.GenerateJSON(context.Background(), JSONRequest{Prompt: "ext 2"}); err != nil {
		t.Fatalf("GenerateJSON ext 2: %v", err)
	}

	if len(seenKeys) != 2 || seenKeys[0] != "external-key-v1" || seenKeys[1] != "external-key-v2" {
		t.Fatalf("expected external .env edit to auto-reload sdkClient, got keys=%v", seenKeys)
	}
}

func TestGenerateJSONRetry429ThenSucceed(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := attempts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":429,"message":"TPM quota exhausted for ?key=test-retry-leak-secret","status":"RESOURCE_EXHAUSTED"}}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"candidates": [{
				"content": {
					"role": "model",
					"parts": [{"text": "{\"ok\":true}"}]
				}
			}]
		}`))
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("test-api-key-value"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
		WithRetryDelays([]time.Duration{5 * time.Millisecond, 10 * time.Millisecond, 20 * time.Millisecond}),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	var retries int
	resp, err := cli.GenerateJSON(context.Background(), JSONRequest{
		Prompt: "retry me",
		OnRetry: func(attempt, maxRetries int, wait time.Duration, retryErr error) {
			retries++
			if attempt != retries || maxRetries != 3 {
				t.Errorf("OnRetry(attempt=%d, max=%d) want attempt=%d, max=3", attempt, maxRetries, retries)
			}
			if wait <= 0 {
				t.Errorf("expected positive wait, got %v", wait)
			}
			if retryErr == nil || strings.Contains(retryErr.Error(), "test-retry-leak-secret") {
				t.Errorf("expected redacted retry error, got %v", retryErr)
			}
		},
	})
	if err != nil {
		t.Fatalf("GenerateJSON() error = %v", err)
	}
	if resp.Data["ok"] != true {
		t.Fatalf("expected ok=true, got %#v", resp.Data)
	}
	if attempts.Load() != 3 || retries != 2 {
		t.Fatalf("attempts=%d retries=%d, want 3 and 2", attempts.Load(), retries)
	}
}

func TestGenerateJSONFailFastOn400(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":400,"message":"invalid argument","status":"INVALID_ARGUMENT"}}`))
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("test-api-key-value"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
		WithRetryDelays([]time.Duration{5 * time.Millisecond, 10 * time.Millisecond}),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	var retries int
	_, err = cli.GenerateJSON(context.Background(), JSONRequest{
		Prompt: "bad request",
		OnRetry: func(_, _ int, _ time.Duration, _ error) {
			retries++
		},
	})
	if err == nil {
		t.Fatalf("expected error on 400")
	}
	if attempts.Load() != 1 || retries != 0 {
		t.Fatalf("400 must fail fast: attempts=%d retries=%d, want 1 and 0", attempts.Load(), retries)
	}
}

func TestGenerateJSONCancelAbortsRetrySleep(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":429,"message":"quota exhausted","status":"RESOURCE_EXHAUSTED"}}`))
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("test-api-key-value"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
		WithRetryDelays([]time.Duration{10 * time.Second}),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()

	_, err = cli.GenerateJSON(ctx, JSONRequest{Prompt: "cancel during backoff"})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("expected cancellation error")
	}
	if elapsed > 1*time.Second {
		t.Fatalf("retry sleep did not abort promptly on cancel: elapsed=%v", elapsed)
	}
}

func TestDeepResearchRetry429OnCreateAndGet(t *testing.T) {
	var createCalls, getCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			if createCalls.Add(1) == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"code":"RESOURCE_EXHAUSTED","message":"quota exhausted"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"dr-retry-1","status":"in_progress"}`))
			return
		}
		if getCalls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAVAILABLE","message":"temporarily unavailable"}}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"id": "dr-retry-1",
			"status": "completed",
			"output_text": "Recovered deep research report."
		}`))
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("test-api-key-value"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
		WithRetryDelays([]time.Duration{5 * time.Millisecond, 10 * time.Millisecond}),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	var retries int
	resp, err := cli.DeepResearch(context.Background(), DeepResearchRequest{
		Prompt:       "investigate retry resilience",
		PollInterval: 5 * time.Millisecond,
		Timeout:      2 * time.Second,
		OnRetry: func(_, _ int, _ time.Duration, _ error) {
			retries++
		},
	})
	if err != nil {
		t.Fatalf("DeepResearch() error = %v", err)
	}
	if resp.Report != "Recovered deep research report." {
		t.Fatalf("unexpected report: %q", resp.Report)
	}
	if createCalls.Load() != 2 || getCalls.Load() != 2 || retries != 2 {
		t.Fatalf("createCalls=%d getCalls=%d retries=%d, want 2, 2, 2", createCalls.Load(), getCalls.Load(), retries)
	}
}

func TestDeepResearchFailFastOn400(t *testing.T) {
	var createCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		createCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"INVALID_ARGUMENT","message":"invalid agent request"}}`))
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("test-api-key-value"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
		WithRetryDelays([]time.Duration{5 * time.Millisecond, 10 * time.Millisecond}),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	var retries int
	_, err = cli.DeepResearch(context.Background(), DeepResearchRequest{
		Prompt:       "bad request",
		PollInterval: 5 * time.Millisecond,
		Timeout:      2 * time.Second,
		OnRetry: func(_, _ int, _ time.Duration, _ error) {
			retries++
		},
	})
	if err == nil {
		t.Fatalf("expected error on 400")
	}
	if createCalls.Load() != 1 || retries != 0 {
		t.Fatalf("400 must fail fast: createCalls=%d retries=%d, want 1 and 0", createCalls.Load(), retries)
	}
}

func TestDefaultModelsAndListModelsUnfiltered(t *testing.T) {
	t.Setenv("DREAM_MODEL", "")
	t.Setenv("DREAM_NAP_MODEL", "")
	t.Setenv("DREAM_DEEP_RESEARCH_AGENT", "")

	if got := DefaultModel(); got != defaultModelValue || got == "" {
		t.Fatalf("DefaultModel() = %q, want non-empty %q", got, defaultModelValue)
	}
	if got := DefaultNapModel(); got != defaultNapModelValue || got == "" {
		t.Fatalf("DefaultNapModel() = %q, want non-empty %q", got, defaultNapModelValue)
	}
	if got := DefaultDeepResearchAgent(); got != defaultDeepResearchAgentValue || got == "" {
		t.Fatalf("DefaultDeepResearchAgent() = %q, want non-empty %q", got, defaultDeepResearchAgentValue)
	}

	// Verify env overrides take precedence over compiled defaults.
	t.Setenv("DREAM_MODEL", "fake-override-main")
	t.Setenv("DREAM_NAP_MODEL", "fake-override-nap")
	t.Setenv("DREAM_DEEP_RESEARCH_AGENT", "fake-override-agent")
	if got := DefaultModel(); got != "fake-override-main" {
		t.Fatalf("DefaultModel() env override = %q, want fake-override-main", got)
	}
	if got := DefaultNapModel(); got != "fake-override-nap" {
		t.Fatalf("DefaultNapModel() env override = %q, want fake-override-nap", got)
	}
	if got := DefaultDeepResearchAgent(); got != "fake-override-agent" {
		t.Fatalf("DefaultDeepResearchAgent() env override = %q, want fake-override-agent", got)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		payload := map[string]any{
			"models": []map[string]any{
				{"name": "models/fake-model-fast", "displayName": "Fake Fast"},
				{"name": "models/fake-model-alpha", "displayName": "Fake Alpha"},
				{"name": "models/fake-model-beta", "displayName": "Fake Beta"},
				{"name": "models/other-vendor-x", "displayName": "Other Vendor X"},
				{"name": "publishers/google/models/custom-tuned-v1", "displayName": "Custom Tuned"},
			},
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("test-api-key-value"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	// Default ListModels("") returns EVERY model from the live API unfiltered (API is source of truth).
	models, err := cli.ListModels(context.Background(), "")
	if err != nil {
		t.Fatalf("ListModels('') error = %v", err)
	}
	gotIDs := make([]string, 0, len(models))
	for _, m := range models {
		gotIDs = append(gotIDs, m.ID)
	}
	wantIDs := []string{"custom-tuned-v1", "fake-model-alpha", "fake-model-beta", "fake-model-fast", "other-vendor-x"}
	if strings.Join(gotIDs, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("unfiltered ListModels('') = %v, want %v", gotIDs, wantIDs)
	}

	// Explicit prefix filters only when caller explicitly requests it.
	fastOnly, err := cli.ListModels(context.Background(), "fake-model-fast")
	if err != nil {
		t.Fatalf("ListModels('fake-model-fast') error = %v", err)
	}
	if len(fastOnly) != 1 || fastOnly[0].ID != "fake-model-fast" {
		t.Fatalf("ListModels('fake-model-fast') = %+v, want [fake-model-fast]", fastOnly)
	}
}
