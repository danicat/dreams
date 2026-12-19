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
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/genai"

	"github.com/danicat/dreams/internal/fsutil"
)

// Compile-time check that GenAIClient implements Client.
var _ Client = (*GenAIClient)(nil)

func TestModelDefaultsAndOverrides(t *testing.T) {
	t.Setenv("DREAM_MODEL", "")
	t.Setenv("DREAM_NAP_MODEL", "")
	t.Setenv("DREAM_DEEP_RESEARCH_AGENT", "")

	if got := DefaultModel(); got != "gemini-4-neon" {
		t.Fatalf("DefaultModel() = %q, want %q", got, "gemini-4-neon")
	}
	if got := DefaultNapModel(); got != "gemini-4-hydrogen" {
		t.Fatalf("DefaultNapModel() = %q, want %q", got, "gemini-4-hydrogen")
	}
	if got := DefaultDeepResearchAgent(); got != "deep-research-preview-04-2026" {
		t.Fatalf("DefaultDeepResearchAgent() = %q, want %q", got, "deep-research-preview-04-2026")
	}
	if DefaultThinkingLevel != "medium" {
		t.Fatalf("DefaultThinkingLevel = %q, want %q", DefaultThinkingLevel, "medium")
	}

	t.Setenv("DREAM_MODEL", "gemini-custom-flash")
	t.Setenv("DREAM_NAP_MODEL", "gemini-custom-lite")
	t.Setenv("DREAM_DEEP_RESEARCH_AGENT", "custom-deep-research-agent")

	if got := DefaultModel(); got != "gemini-custom-flash" {
		t.Fatalf("DefaultModel() override = %q, want %q", got, "gemini-custom-flash")
	}
	if got := DefaultNapModel(); got != "gemini-custom-lite" {
		t.Fatalf("DefaultNapModel() override = %q, want %q", got, "gemini-custom-lite")
	}
	if got := DefaultDeepResearchAgent(); got != "custom-deep-research-agent" {
		t.Fatalf("DefaultDeepResearchAgent() override = %q, want %q", got, "custom-deep-research-agent")
	}
}

func TestDryRunWithoutCredentials(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("GOOGLE_GENAI_USE_ENTERPRISE", "")
	t.Setenv("GOOGLE_GENAI_USE_VERTEXAI", "")

	cli, err := NewClient(context.Background())
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	resp, err := cli.GenerateJSON(context.Background(), JSONRequest{
		Model:         "gemini-4-neon",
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
	if resp.Data["model"] != "gemini-4-neon" {
		t.Fatalf("expected model=gemini-4-neon, got %#v", resp.Data["model"])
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
		WithAPIKey("AIzaTestKey12345678901234567890"),
		WithBaseURL(srv.URL),
		WithAPIVersion("v1beta"),
		WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	resp, err := cli.GenerateJSON(context.Background(), JSONRequest{
		Model:             "gemini-4-neon",
		SystemInstruction: "You are a test extractor.",
		Prompt:            "Analyze this delta.",
		Schema:            MapSchema(),
		ThinkingLevel:     DefaultThinkingLevel,
		Grounded:          true,
	})
	if err != nil {
		t.Fatalf("GenerateJSON() error = %v", err)
	}

	if !strings.Contains(capturedPath, "gemini-4-neon:generateContent") {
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
						"parts": [{"text": "not valid json AIzaSySecretKey01234567890123456"}]
					}
				}]
			}`))
		}
	}))
	defer srv.Close()

	cli, err := NewClient(context.Background(),
		WithAPIKey("AIzaTestKey12345678901234567890"),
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
	if strings.Contains(err.Error(), "AIzaSySecretKey") {
		t.Fatalf("secret leaked in error message: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in error message: %v", err)
	}
}

func TestGenerateJSONErrorRedactsSecrets(t *testing.T) {
	secret := "AIzaSySuperSecretLeak9876543210987654"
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
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in HTTP error: %v", err)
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
			if body["agent"] != "deep-research-preview-04-2026" {
				t.Errorf("unexpected agent %#v", body["agent"])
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
		WithAPIKey("AIzaTestKey12345678901234567890"),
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
				_, _ = w.Write([]byte(`{"id":"dr-fail-1","status":"` + status + `","errors":[{"code":"ERR","message":"bad token sk-secret12345678901234567890"}]}`))
			}))
			defer srv.Close()

			cli, err := NewClient(context.Background(),
				WithAPIKey("AIzaTestKey12345678901234567890"),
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
			if strings.Contains(err.Error(), "sk-secret") {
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
			WithAPIKey("AIzaTestKey12345678901234567890"),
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
			WithAPIKey("AIzaTestKey12345678901234567890"),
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

func TestRedactSecrets(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		secret string
	}{
		{"google_api_key", "failed with AIzaSyAbCdEfGhIjKlMnOpQrStUvWxYz12345", "AIzaSyAbCdEfGhIjKlMnOpQrStUvWxYz12345"},
		{"openai_key", "key=sk-abcdefghijklmnopqrstuvwx123456", "sk-abcdefghijklmnopqrstuvwx123456"},
		{"github_pat", "token ghp_1234567890abcdefghij1234567890", "ghp_1234567890abcdefghij1234567890"},
		{"oauth_token", "ya29.a0AfH6SMBx1234567890abcdefghijklmno", "ya29.a0AfH6SMBx1234567890abcdefghijklmno"},
		{"bearer", "Authorization: Bearer eyJhbGciOiJSUzI1NiJ9.payload.sig", "eyJhbGciOiJSUzI1NiJ9.payload.sig"},
		{"env_assignment", "GEMINI_API_KEY=super-secret-value-123", "super-secret-value-123"},
		{"pem_block", "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq\n-----END PRIVATE KEY-----", "MIIEvQIBADANBgkq"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := fsutil.RedactSecrets(tc.input)
			if strings.Contains(got, tc.secret) {
				t.Fatalf("RedactSecrets(%q) leaked %q -> %q", tc.input, tc.secret, got)
			}
			if !strings.Contains(got, "[REDACTED]") {
				t.Fatalf("RedactSecrets(%q) = %q, expected [REDACTED]", tc.input, got)
			}
		})
	}
}

func TestCheckAuthNeverLeaksSecrets(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("GOOGLE_GENAI_USE_ENTERPRISE", "")
	t.Setenv("GOOGLE_GENAI_USE_VERTEXAI", "")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "")
	t.Setenv("GOOGLE_CLOUD_LOCATION", "")
	t.Setenv("GOOGLE_CLOUD_REGION", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")

	st := CheckAuth(context.Background())
	if st.Configured || st.Backend != "none" {
		t.Fatalf("unconfigured CheckAuth() = %+v", st)
	}

	secret := "AIzaSyDoNotReturnMe123456789012345678"
	t.Setenv("GEMINI_API_KEY", secret)
	st = CheckAuth(context.Background())
	if !st.Configured || st.Backend != "gemini_api" || st.Source != "GEMINI_API_KEY" {
		t.Fatalf("GEMINI_API_KEY CheckAuth() = %+v", st)
	}
	rawJSON, _ := json.Marshal(st)
	if strings.Contains(string(rawJSON), secret) {
		t.Fatalf("AuthStatus leaked raw API key: %s", string(rawJSON))
	}

	// GOOGLE_API_KEY takes precedence over GEMINI_API_KEY in genai.NewClient.
	t.Setenv("GOOGLE_API_KEY", "AIzaSyGoogleKey1234567890123456789012")
	st = CheckAuth(context.Background())
	if !st.Configured || st.Source != "GOOGLE_API_KEY" {
		t.Fatalf("GOOGLE_API_KEY CheckAuth() = %+v", st)
	}

	// Gemini Enterprise with temp credentials file.
	credFile := filepath.Join(t.TempDir(), "adc.json")
	if err := os.WriteFile(credFile, []byte(`{"type":"authorized_user"}`), 0o600); err != nil {
		t.Fatalf("write temp adc: %v", err)
	}
	t.Setenv("GOOGLE_GENAI_USE_ENTERPRISE", "true")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "my-gcp-project")
	t.Setenv("GOOGLE_CLOUD_LOCATION", "us-central1")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", credFile)

	st = CheckAuth(context.Background())
	if !st.Configured || st.Backend != "gemini_enterprise" || st.Source != "GOOGLE_APPLICATION_CREDENTIALS" || st.Project != "my-gcp-project" || st.Location != "us-central1" {
		t.Fatalf("Gemini Enterprise CheckAuth() = %+v", st)
	}

	// Explicit client option API key overrides env when backend is Gemini API.
	cli, err := NewClient(context.Background(),
		WithBackend(genai.BackendGeminiAPI),
		WithAPIKey(secret),
	)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	st = cli.CheckAuth(context.Background())
	if !st.Configured || st.Backend != "gemini_api" || st.Source != "explicit_api_key" {
		t.Fatalf("explicit CheckAuth() = %+v", st)
	}
	rawJSON, _ = json.Marshal(st)
	if strings.Contains(string(rawJSON), secret) {
		t.Fatalf("explicit AuthStatus leaked raw API key: %s", string(rawJSON))
	}
}

func TestStrictJSONSchemas(t *testing.T) {
	schemas := map[string]struct {
		fn       func() map[string]any
		required []string
	}{
		"map":                 {MapSchema, []string{"episodes", "skip_reason"}},
		"spatial":             {SpatialSchema, []string{"title", "status", "description", "when_to_read", "workspace_markers", "decisions"}},
		"associative":         {AssociativeSchema, []string{"patterns", "disconfirmations", "retire_slugs"}},
		"research_gate":       {ResearchGateSchema, []string{"skip_reason", "leads"}},
		"research_sweep":      {ResearchSweepSchema, []string{"findings", "synthesis_notes"}},
		"discovery_synthesis": {DiscoverySynthesisSchema, []string{"worthy", "skip_reason", "title", "description", "when_to_read", "proof_tier", "summary", "surprise", "alternatives", "boundaries", "external_sources"}},
	}

	for name, tc := range schemas {
		t.Run(name, func(t *testing.T) {
			s1 := tc.fn()
			if s1["type"] != "object" {
				t.Fatalf("%s schema type = %#v, want object", name, s1["type"])
			}
			props, ok := s1["properties"].(map[string]any)
			if !ok || len(props) == 0 {
				t.Fatalf("%s schema missing properties", name)
			}
			req, ok := s1["required"].([]string)
			if !ok || len(req) != len(tc.required) {
				t.Fatalf("%s schema required = %#v, want %#v", name, s1["required"], tc.required)
			}
			for _, field := range tc.required {
				if _, exists := props[field]; !exists {
					t.Fatalf("%s schema required field %q missing from properties", name, field)
				}
			}
			if _, err := json.Marshal(s1); err != nil {
				t.Fatalf("%s schema failed json.Marshal: %v", name, err)
			}
			// Verify fresh copy is returned so mutations do not leak.
			s1["mutated"] = true
			s2 := tc.fn()
			if _, leaked := s2["mutated"]; leaked {
				t.Fatalf("%s schema returned shared mutable map", name)
			}
		})
	}
}

func TestGenerateJSONRetry429ThenSucceed(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := attempts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":429,"message":"TPM quota exhausted for key AIzaSyLeak01234567890123456789","status":"RESOURCE_EXHAUSTED"}}`))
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
		WithAPIKey("AIzaTestKey12345678901234567890"),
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
			if retryErr == nil || strings.Contains(retryErr.Error(), "AIzaSyLeak") {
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
		WithAPIKey("AIzaTestKey12345678901234567890"),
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
		WithAPIKey("AIzaTestKey12345678901234567890"),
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
		WithAPIKey("AIzaTestKey12345678901234567890"),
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
		WithAPIKey("AIzaTestKey12345678901234567890"),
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
