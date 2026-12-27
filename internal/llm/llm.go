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

// Package llm provides the Gemini API client interface, structured JSON
// generation, grounded search, Deep Research polling, secret-free error
// classification, and strict JSON schemas for the Dream tri-memory engine.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danicat/mcp-app-kit/auth"
	"github.com/danicat/mcp-app-kit/auth/gemini"
	"google.golang.org/genai"
	"google.golang.org/genai/interactions/models/interactions"
	"google.golang.org/genai/interactions/models/operations"
	"google.golang.org/genai/interactions/retry"
)

const (
	defaultModelValue             = "gemini-4-neon"
	defaultNapModelValue          = "gemini-helium"
	defaultDeepResearchAgentValue = "deep-research-preview-04-2026"
	defaultGenerateTimeout        = 5 * time.Minute
	defaultDeepResearchPoll       = 10 * time.Second
	defaultDeepResearchTimeout    = 10 * time.Minute
	defaultInteractionsAPIVersion = "v1beta"
	DefaultThinkingLevel          = "medium"
)

// DefaultModel returns the configured model from DREAM_MODEL or the default.
func DefaultModel() string {
	if v := strings.TrimSpace(os.Getenv("DREAM_MODEL")); v != "" {
		return v
	}
	return defaultModelValue
}

// DefaultNapModel returns the configured nap model from DREAM_NAP_MODEL or the default.
func DefaultNapModel() string {
	if v := strings.TrimSpace(os.Getenv("DREAM_NAP_MODEL")); v != "" {
		return v
	}
	return defaultNapModelValue
}

// DefaultDeepResearchAgent returns the configured agent from
// DREAM_DEEP_RESEARCH_AGENT or the default.
func DefaultDeepResearchAgent() string {
	if v := strings.TrimSpace(os.Getenv("DREAM_DEEP_RESEARCH_AGENT")); v != "" {
		return v
	}
	return defaultDeepResearchAgentValue
}

// Citation represents a deduplicated external web source returned by grounded
// search or Deep Research.
type Citation struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Usage captures token accounting returned by Gemini generation or interaction calls.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens,omitempty"`
	CandidatesTokens int `json:"candidates_tokens,omitempty"`
	ThoughtsTokens   int `json:"thoughts_tokens,omitempty"`
	ToolUseTokens    int `json:"tool_use_tokens,omitempty"`
	CachedTokens     int `json:"cached_tokens,omitempty"`
	TotalTokens      int `json:"total_tokens,omitempty"`
}

var defaultRetryDelays = []time.Duration{
	10 * time.Second,
	20 * time.Second,
	40 * time.Second,
	65 * time.Second,
}

// JSONRequest configures a stateless structured JSON generation call.
type JSONRequest struct {
	Model             string
	SystemInstruction string
	Prompt            string
	Schema            map[string]any
	ThinkingLevel     string
	Grounded          bool
	Timeout           time.Duration
	DryRun            bool
	OnRetry           func(attempt, maxRetries int, wait time.Duration, err error)
}

// JSONResponse holds the parsed JSON object, citations, and usage from GenerateJSON.
type JSONResponse struct {
	Raw       []byte
	Data      map[string]any
	Citations []Citation
	Usage     Usage
	DryRun    bool
}

// DeepResearchRequest configures a background Deep Research agent run.
type DeepResearchRequest struct {
	Agent        string
	Prompt       string
	PollInterval time.Duration
	Timeout      time.Duration
	DryRun       bool
	OnRetry      func(attempt, maxRetries int, wait time.Duration, err error)
}

// DeepResearchResponse holds the completed Deep Research report, citations, and usage.
type DeepResearchResponse struct {
	ID        string
	Report    string
	Citations []Citation
	Usage     Usage
	DryRun    bool
}

// AuthStatus describes whether Gemini API or Vertex AI credentials are
// configured without exposing any raw secret values.
type AuthStatus = auth.Status

// ModelInfo describes a Gemini model returned by the live Models API.
type ModelInfo struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
	Description string `json:"description,omitempty"`
}

// Client defines the LLM operations used by the Dream engine so callers can
// substitute fakes in unit tests.
type Client interface {
	GenerateJSON(ctx context.Context, req JSONRequest) (JSONResponse, error)
	DeepResearch(ctx context.Context, req DeepResearchRequest) (DeepResearchResponse, error)
	ListModels(ctx context.Context, familyPrefix string) ([]ModelInfo, error)
	CheckAuth(ctx context.Context) AuthStatus
}

// Option customizes a GenAIClient.
type Option func(*clientOptions)

type clientOptions struct {
	authStore   *auth.Store
	snapshot    *auth.Snapshot
	provider    *gemini.Provider
	apiKey      string
	backend     genai.Backend
	baseURL     string
	apiVersion  string
	httpClient  *http.Client
	retryDelays []time.Duration
	retrySet    bool
}

// WithAuthStore binds the client to an isolated file-backed auth.Store so live
// credential updates take effect automatically on the next SDK call.
func WithAuthStore(store *auth.Store) Option {
	return func(o *clientOptions) { o.authStore = store }
}

// WithSnapshot binds the client to a fixed auth.Snapshot (primarily for offline unit tests).
func WithSnapshot(snap auth.Snapshot) Option {
	return func(o *clientOptions) {
		cp := snap
		o.snapshot = &cp
	}
}

// WithProvider injects a custom Gemini auth provider (for HTTP overrides or tests).
func WithProvider(provider *gemini.Provider) Option {
	return func(o *clientOptions) { o.provider = provider }
}

// WithAPIKey sets an explicit Gemini API key.
func WithAPIKey(key string) Option {
	return func(o *clientOptions) { o.apiKey = key }
}

// WithBackend selects the GenAI backend (BackendGeminiAPI or BackendVertexAI).
func WithBackend(backend genai.Backend) Option {
	return func(o *clientOptions) { o.backend = backend }
}

// WithBaseURL overrides the API base URL (primarily for testing).
func WithBaseURL(baseURL string) Option {
	return func(o *clientOptions) { o.baseURL = baseURL }
}

// WithAPIVersion overrides the API version (for example "v1beta").
func WithAPIVersion(version string) Option {
	return func(o *clientOptions) { o.apiVersion = version }
}

// WithHTTPClient sets a custom HTTP client.
func WithHTTPClient(hc *http.Client) Option {
	return func(o *clientOptions) { o.httpClient = hc }
}

// WithRetryDelays overrides the transient retry backoff schedule (primarily for testing).
// Pass an empty slice to disable retries.
func WithRetryDelays(delays []time.Duration) Option {
	return func(o *clientOptions) {
		o.retrySet = true
		o.retryDelays = append([]time.Duration(nil), delays...)
	}
}

func (c *GenAIClient) retrySchedule() []time.Duration {
	if c.opts.retrySet {
		return c.opts.retryDelays
	}
	return defaultRetryDelays
}

// GenAIClient implements Client backed by google.golang.org/genai.
type GenAIClient struct {
	opts     clientOptions
	provider *gemini.Provider

	mu        sync.Mutex
	client    *genai.Client
	clientRev uint64
}

// NewClient creates a new GenAIClient. The underlying SDK client is initialized
// lazily on the first live network call so DryRun and CheckAuth work without
// configured credentials.
func NewClient(_ context.Context, opts ...Option) (*GenAIClient, error) {
	var o clientOptions
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	prov := o.provider
	if prov == nil {
		var pOpts []gemini.Option
		if o.httpClient != nil {
			pOpts = append(pOpts, gemini.WithHTTPClient(o.httpClient))
		}
		if o.baseURL != "" {
			pOpts = append(pOpts, gemini.WithBaseURL(o.baseURL))
		}
		if o.apiVersion != "" {
			pOpts = append(pOpts, gemini.WithAPIVersion(o.apiVersion))
		}
		prov = gemini.NewProvider(pOpts...)
	}
	return &GenAIClient{
		opts:     o,
		provider: prov,
	}, nil
}

func (c *GenAIClient) inlineSnapshot() auth.Snapshot {
	if c.opts.snapshot != nil {
		return *c.opts.snapshot
	}
	vals := make(map[string]string)
	if c.opts.backend == genai.BackendEnterprise || c.opts.backend == genai.BackendVertexAI {
		vals[auth.EnvUseEnterprise] = "true"
	} else if k := strings.TrimSpace(c.opts.apiKey); k != "" {
		vals[auth.EnvGeminiAPIKey] = k
	}
	return auth.NewSnapshot(vals, c.provider)
}

func (c *GenAIClient) activeBackend() auth.Backend {
	return c.CheckAuth(context.Background()).Backend
}

func (c *GenAIClient) sdkClient(ctx context.Context) (*genai.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.opts.authStore != nil {
		snap, err := c.opts.authStore.Reload()
		if err != nil {
			return nil, gemini.ClassifyError("reload auth configuration", c.opts.authStore.Status().Backend, err)
		}
		if c.client != nil && c.clientRev == snap.Revision() {
			return c.client, nil
		}
		cli, err := c.provider.NewClient(ctx, snap)
		if err != nil {
			return nil, err
		}
		c.client = cli
		c.clientRev = snap.Revision()
		return cli, nil
	}

	if c.client != nil {
		return c.client, nil
	}

	cli, err := c.provider.NewClient(ctx, c.inlineSnapshot())
	if err != nil {
		return nil, err
	}
	c.client = cli
	return cli, nil
}

// CheckAuth inspects configured credentials without returning raw secret values.
func (c *GenAIClient) CheckAuth(_ context.Context) AuthStatus {
	if c.opts.authStore != nil {
		return c.opts.authStore.Settings().Auth
	}
	return c.inlineSnapshot().Status()
}

// ListModels queries the live Gemini Models API and returns models sorted by ID.
// When familyPrefix is empty, every model returned by the live API is returned
// unfiltered (the API is the single source of truth). When a caller explicitly
// passes familyPrefix, results are filtered strictly by that prefix.
func (c *GenAIClient) ListModels(ctx context.Context, familyPrefix string) ([]ModelInfo, error) {
	prefix := strings.ToLower(strings.TrimSpace(familyPrefix))
	client, err := c.sdkClient(ctx)
	if err != nil {
		return nil, err
	}
	backend := c.activeBackend()

	delays := c.retrySchedule()
	maxRetries := len(delays)
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		listCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		seen := make(map[string]struct{})
		out := make([]ModelInfo, 0)
		var iterErr error

		for m, err := range client.Models.All(listCtx) {
			if err != nil {
				iterErr = err
				break
			}
			if m == nil {
				continue
			}
			id := strings.TrimSpace(m.Name)
			if idx := strings.LastIndex(id, "/models/"); idx != -1 {
				id = id[idx+len("/models/"):]
			} else {
				id = strings.TrimPrefix(id, "models/")
			}
			if id == "" {
				continue
			}
			if prefix != "" && !strings.HasPrefix(strings.ToLower(id), prefix) {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, ModelInfo{
				ID:          id,
				DisplayName: strings.TrimSpace(m.DisplayName),
				Description: strings.TrimSpace(m.Description),
			})
		}
		cancel()

		if iterErr == nil {
			sort.Slice(out, func(i, j int) bool {
				return out[i].ID < out[j].ID
			})
			return out, nil
		}
		lastErr = iterErr
		if ctx.Err() != nil || !isRetryableError(iterErr) || attempt == maxRetries {
			return nil, gemini.ClassifyError("list models", backend, iterErr)
		}
		wait := computeRetryWait(delays[attempt], iterErr)
		if err := sleepWithContext(ctx, wait); err != nil {
			return nil, gemini.ClassifyError("list models", backend, err)
		}
	}
	return nil, gemini.ClassifyError("list models", backend, lastErr)
}

// GenerateJSON executes a stateless structured JSON generation call.
func (c *GenAIClient) GenerateJSON(ctx context.Context, req JSONRequest) (JSONResponse, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = DefaultModel()
	}

	if req.DryRun {
		tools := []string{}
		if req.Grounded {
			tools = []string{"google_search", "url_context"}
		}
		dryData := map[string]any{
			"_dry_run":       true,
			"model":          model,
			"thinking_level": req.ThinkingLevel,
			"tools":          tools,
			"prompt_chars":   len(req.Prompt),
		}
		raw, err := json.Marshal(dryData)
		if err != nil {
			return JSONResponse{}, fmt.Errorf("marshal dry-run payload: %w", err)
		}
		return JSONResponse{
			Raw:    raw,
			Data:   dryData,
			DryRun: true,
		}, nil
	}

	cfg := &genai.GenerateContentConfig{
		ResponseMIMEType: "application/json",
	}
	if req.SystemInstruction != "" {
		cfg.SystemInstruction = genai.NewContentFromText(req.SystemInstruction, genai.RoleUser)
	}
	if req.Schema != nil {
		cfg.ResponseJsonSchema = req.Schema
	}
	if level, ok, err := parseThinkingLevel(req.ThinkingLevel); err != nil {
		return JSONResponse{}, err
	} else if ok {
		cfg.ThinkingConfig = &genai.ThinkingConfig{
			ThinkingLevel: level,
		}
	}
	if req.Grounded {
		cfg.Tools = []*genai.Tool{
			{GoogleSearch: &genai.GoogleSearch{}},
			{URLContext: &genai.URLContext{}},
		}
	}

	cli, err := c.sdkClient(ctx)
	if err != nil {
		return JSONResponse{}, err
	}
	backend := c.activeBackend()
	op := fmt.Sprintf("generate content (model=%q)", model)

	delays := c.retrySchedule()
	maxRetries := len(delays)
	var resp *genai.GenerateContentResponse
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		attemptCtx, cancel := withDefaultTimeout(ctx, req.Timeout, defaultGenerateTimeout)
		r, callErr := cli.Models.GenerateContent(attemptCtx, model, genai.Text(req.Prompt), cfg)
		cancel()

		if callErr == nil {
			resp = r
			lastErr = nil
			break
		}
		lastErr = callErr
		if ctx.Err() != nil || !isRetryableError(callErr) || attempt == maxRetries {
			return JSONResponse{}, gemini.ClassifyError(op, backend, callErr)
		}
		wait := computeRetryWait(delays[attempt], callErr)
		if req.OnRetry != nil {
			req.OnRetry(attempt+1, maxRetries, wait, gemini.ClassifyError(op, backend, callErr))
		}
		if sleepErr := sleepWithContext(ctx, wait); sleepErr != nil {
			return JSONResponse{}, gemini.ClassifyError(op, backend, sleepErr)
		}
	}
	if lastErr != nil {
		return JSONResponse{}, gemini.ClassifyError(op, backend, lastErr)
	}
	if resp == nil {
		return JSONResponse{}, fmt.Errorf("generate content (model=%q): empty response", model)
	}

	rawText := strings.TrimSpace(resp.Text())
	if rawText == "" {
		return JSONResponse{}, fmt.Errorf("generate content (model=%q): model returned empty text", model)
	}
	rawText = stripMarkdownCodeFence(rawText)

	var parsed map[string]any
	if err := json.Unmarshal([]byte(rawText), &parsed); err != nil {
		return JSONResponse{}, fmt.Errorf("model %q returned invalid JSON object: %w", model, err)
	}
	if parsed == nil {
		return JSONResponse{}, fmt.Errorf("model %q returned null JSON payload; expected object", model)
	}

	return JSONResponse{
		Raw:       []byte(rawText),
		Data:      parsed,
		Citations: extractGenerateContentCitations(resp),
		Usage:     extractGenerateContentUsage(resp.UsageMetadata),
	}, nil
}

// DeepResearch starts a background Deep Research agent interaction, polls until
// completion, and fails fast on terminal failures or timeout.
func (c *GenAIClient) DeepResearch(ctx context.Context, req DeepResearchRequest) (DeepResearchResponse, error) {
	agent := strings.TrimSpace(req.Agent)
	if agent == "" {
		agent = DefaultDeepResearchAgent()
	}

	if req.DryRun {
		return DeepResearchResponse{
			DryRun: true,
		}, nil
	}

	pollInterval := req.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultDeepResearchPoll
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultDeepResearchTimeout
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cli, err := c.sdkClient(runCtx)
	if err != nil {
		return DeepResearchResponse{}, err
	}
	backend := c.activeBackend()
	startOp := fmt.Sprintf("start deep research (agent=%q)", agent)

	apiVersion := c.opts.apiVersion
	if apiVersion == "" {
		apiVersion = defaultInteractionsAPIVersion
	}

	input := interactions.NewInteractionsInput(req.Prompt)
	createReq := operations.CreateInteractionRequest{
		APIVersion: genai.Ptr(apiVersion),
		Body: operations.NewCreateInteractionRequestBody(interactions.CreateAgentInteraction{
			Agent:      interactions.AgentOption(agent),
			Input:      &input,
			Background: genai.Ptr(true),
		}),
	}

	delays := c.retrySchedule()
	maxRetries := len(delays)

	noSDKRetries := operations.WithRetries(retry.Config{Strategy: "none"})

	var startResp *operations.CreateInteractionResponse
	for attempt := 0; attempt <= maxRetries; attempt++ {
		r, callErr := cli.Interactions.Create(runCtx, createReq, noSDKRetries)
		if callErr == nil {
			startResp = r
			break
		}
		if runCtx.Err() != nil || !isRetryableError(callErr) || attempt == maxRetries {
			return DeepResearchResponse{}, gemini.ClassifyError(startOp, backend, callErr)
		}
		wait := computeRetryWait(delays[attempt], callErr)
		if req.OnRetry != nil {
			req.OnRetry(attempt+1, maxRetries, wait, gemini.ClassifyError(startOp, backend, callErr))
		}
		if sleepErr := sleepWithContext(runCtx, wait); sleepErr != nil {
			return DeepResearchResponse{}, gemini.ClassifyError(startOp, backend, sleepErr)
		}
	}
	if startResp == nil || startResp.Interaction == nil {
		return DeepResearchResponse{}, fmt.Errorf("start deep research (agent=%q): empty interaction response", agent)
	}

	runID := strings.TrimSpace(derefString(startResp.Interaction.ID))
	if !isValidRunID(runID) {
		return DeepResearchResponse{}, fmt.Errorf("start deep research (agent=%q): invalid interaction id", agent)
	}

	// Handle immediate completion or terminal failure if returned synchronously.
	if resp, done, err := evaluateInteraction(runID, startResp.Interaction); done || err != nil {
		return resp, err
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	pollOp := fmt.Sprintf("poll deep research run %q", runID)
	lastStatus := string(startResp.Interaction.Status)
	for {
		select {
		case <-runCtx.Done():
			if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
				return DeepResearchResponse{}, fmt.Errorf("deep research run %q timed out after %s (last status=%q): %w", runID, timeout, lastStatus, context.DeadlineExceeded)
			}
			return DeepResearchResponse{}, gemini.ClassifyError(pollOp, backend, runCtx.Err())
		case <-ticker.C:
		}

		var getResp *operations.GetInteractionByIDResponse
		for attempt := 0; attempt <= maxRetries; attempt++ {
			r, callErr := cli.Interactions.Get(runCtx, operations.GetInteractionByIDRequest{
				APIVersion: genai.Ptr(apiVersion),
				ID:         runID,
			}, noSDKRetries)
			if callErr == nil {
				getResp = r
				break
			}
			if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
				return DeepResearchResponse{}, fmt.Errorf("deep research run %q timed out after %s (last status=%q): %w", runID, timeout, lastStatus, context.DeadlineExceeded)
			}
			if runCtx.Err() != nil || !isRetryableError(callErr) || attempt == maxRetries {
				return DeepResearchResponse{}, gemini.ClassifyError(pollOp, backend, callErr)
			}
			wait := computeRetryWait(delays[attempt], callErr)
			if req.OnRetry != nil {
				req.OnRetry(attempt+1, maxRetries, wait, gemini.ClassifyError(pollOp, backend, callErr))
			}
			if sleepErr := sleepWithContext(runCtx, wait); sleepErr != nil {
				if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
					return DeepResearchResponse{}, fmt.Errorf("deep research run %q timed out after %s (last status=%q): %w", runID, timeout, lastStatus, context.DeadlineExceeded)
				}
				return DeepResearchResponse{}, gemini.ClassifyError(pollOp, backend, sleepErr)
			}
		}
		if getResp == nil || getResp.Interaction == nil {
			return DeepResearchResponse{}, fmt.Errorf("poll deep research run %q: empty interaction response", runID)
		}

		lastStatus = string(getResp.Interaction.Status)
		if resp, done, err := evaluateInteraction(runID, getResp.Interaction); done || err != nil {
			return resp, err
		}
	}
}

func evaluateInteraction(runID string, inter *interactions.Interaction) (DeepResearchResponse, bool, error) {
	switch inter.Status {
	case interactions.InteractionStatusCompleted:
		report := extractInteractionOutputText(inter)
		if report == "" {
			return DeepResearchResponse{}, true, fmt.Errorf("deep research run %q completed with empty report text", runID)
		}
		return DeepResearchResponse{
			ID:        runID,
			Report:    report,
			Citations: extractInteractionCitations(inter),
			Usage:     extractInteractionUsage(inter.Usage),
		}, true, nil
	case interactions.InteractionStatusFailed,
		interactions.InteractionStatusCancelled,
		interactions.InteractionStatusIncomplete,
		interactions.InteractionStatusBudgetExceeded:
		return DeepResearchResponse{}, true, fmt.Errorf("deep research run %q ended with status=%q", runID, inter.Status)
	default:
		return DeepResearchResponse{}, false, nil
	}
}

func extractInteractionOutputText(inter *interactions.Interaction) string {
	if inter == nil {
		return ""
	}
	if inter.OutputText != nil {
		if s := strings.TrimSpace(*inter.OutputText); s != "" {
			return s
		}
	}
	var parts []string
	for _, step := range inter.Steps {
		if step.ModelOutputStep == nil {
			continue
		}
		for _, item := range step.ModelOutputStep.Content {
			if item.TextContent != nil && item.TextContent.Text != "" {
				parts = append(parts, item.TextContent.Text)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, ""))
}

func extractInteractionCitations(inter *interactions.Interaction) []Citation {
	if inter == nil {
		return nil
	}
	var citations []Citation
	seen := make(map[string]struct{})
	for _, step := range inter.Steps {
		if step.ModelOutputStep == nil {
			continue
		}
		for _, item := range step.ModelOutputStep.Content {
			if item.TextContent == nil {
				continue
			}
			for _, ann := range item.TextContent.Annotations {
				if ann.URLCitation == nil {
					continue
				}
				u := strings.TrimSpace(derefString(ann.URLCitation.URL))
				if u == "" {
					continue
				}
				if _, dup := seen[u]; dup {
					continue
				}
				seen[u] = struct{}{}
				title := strings.TrimSpace(derefString(ann.URLCitation.Title))
				if title == "" {
					title = u
				}
				citations = append(citations, Citation{Title: title, URL: u})
			}
		}
	}
	return citations
}

func extractInteractionUsage(u *interactions.Usage) Usage {
	if u == nil {
		return Usage{}
	}
	return Usage{
		PromptTokens:     derefInt(u.TotalInputTokens),
		CandidatesTokens: derefInt(u.TotalOutputTokens),
		ThoughtsTokens:   derefInt(u.TotalThoughtTokens),
		ToolUseTokens:    derefInt(u.TotalToolUseTokens),
		CachedTokens:     derefInt(u.TotalCachedTokens),
		TotalTokens:      derefInt(u.TotalTokens),
	}
}

func extractGenerateContentCitations(resp *genai.GenerateContentResponse) []Citation {
	if resp == nil {
		return nil
	}
	var citations []Citation
	seen := make(map[string]struct{})
	add := func(title, rawURL string) {
		u := strings.TrimSpace(rawURL)
		if u == "" {
			return
		}
		if _, dup := seen[u]; dup {
			return
		}
		seen[u] = struct{}{}
		t := strings.TrimSpace(title)
		if t == "" {
			t = u
		}
		citations = append(citations, Citation{Title: t, URL: u})
	}

	for _, cand := range resp.Candidates {
		if cand == nil {
			continue
		}
		if cand.GroundingMetadata != nil {
			for _, chunk := range cand.GroundingMetadata.GroundingChunks {
				if chunk != nil && chunk.Web != nil {
					add(chunk.Web.Title, chunk.Web.URI)
				}
			}
		}
		if cand.URLContextMetadata != nil {
			for _, meta := range cand.URLContextMetadata.URLMetadata {
				if meta != nil {
					add(meta.RetrievedURL, meta.RetrievedURL)
				}
			}
		}
		if cand.CitationMetadata != nil {
			for _, cit := range cand.CitationMetadata.Citations {
				if cit != nil {
					add(cit.Title, cit.URI)
				}
			}
		}
	}
	return citations
}

func extractGenerateContentUsage(u *genai.GenerateContentResponseUsageMetadata) Usage {
	if u == nil {
		return Usage{}
	}
	return Usage{
		PromptTokens:     int(u.PromptTokenCount),
		CandidatesTokens: int(u.CandidatesTokenCount),
		ThoughtsTokens:   int(u.ThoughtsTokenCount),
		ToolUseTokens:    int(u.ToolUsePromptTokenCount),
		CachedTokens:     int(u.CachedContentTokenCount),
		TotalTokens:      int(u.TotalTokenCount),
	}
}

func parseThinkingLevel(raw string) (genai.ThinkingLevel, bool, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false, nil
	}
	switch strings.ToLower(s) {
	case "minimal":
		return genai.ThinkingLevelMinimal, true, nil
	case "low":
		return genai.ThinkingLevelLow, true, nil
	case "medium":
		return genai.ThinkingLevelMedium, true, nil
	case "high":
		return genai.ThinkingLevelHigh, true, nil
	case "xhigh":
		return genai.ThinkingLevelXhigh, true, nil
	default:
		return "", false, fmt.Errorf("invalid thinking level %q (expected minimal, low, medium, high, or xhigh)", raw)
	}
}

func stripMarkdownCodeFence(s string) string {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) >= 3 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
		return strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
	}
	return trimmed
}

func withDefaultTimeout(ctx context.Context, requested, fallback time.Duration) (context.Context, context.CancelFunc) {
	if requested > 0 {
		return context.WithTimeout(ctx, requested)
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, fallback)
}

func isRetryableError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, gemini.ErrRateLimited) {
		return true
	}
	var apiErr genai.APIError
	if errors.As(err, &apiErr) {
		return isRetryableAPIError(apiErr)
	}
	var apiErrPtr *genai.APIError
	if errors.As(err, &apiErrPtr) && apiErrPtr != nil {
		return isRetryableAPIError(*apiErrPtr)
	}
	upper := strings.ToUpper(err.Error())
	if strings.Contains(upper, "STATUS 400") ||
		strings.Contains(upper, "STATUS 401") ||
		strings.Contains(upper, "STATUS 403") ||
		strings.Contains(upper, "STATUS 404") ||
		strings.Contains(upper, "INVALID_ARGUMENT") ||
		strings.Contains(upper, "PERMISSION_DENIED") ||
		strings.Contains(upper, "UNAUTHENTICATED") {
		return false
	}
	if strings.Contains(upper, "RESOURCE_EXHAUSTED") ||
		strings.Contains(upper, "UNAVAILABLE") ||
		strings.Contains(upper, "ERROR 429") ||
		strings.Contains(upper, "ERROR 503") ||
		strings.Contains(upper, "ERROR 500") ||
		strings.Contains(upper, "STATUS 429") ||
		strings.Contains(upper, "STATUS 503") ||
		strings.Contains(upper, "STATUS 500") ||
		strings.Contains(upper, "TOO MANY REQUESTS") ||
		strings.Contains(upper, "SERVICE UNAVAILABLE") {
		return true
	}
	return false
}

func isRetryableAPIError(e genai.APIError) bool {
	switch e.Code {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusInternalServerError:
		return true
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(e.Status)) {
	case "RESOURCE_EXHAUSTED", "UNAVAILABLE", "INTERNAL":
		return true
	}
	return false
}

var retryAfterSecRe = regexp.MustCompile(`(?i)retry[-_ ]?after[:=\s]+(\d+)(?:\s*s)?`)

func retryAfterFromError(err error) (time.Duration, bool) {
	if err == nil {
		return 0, false
	}
	var apiErr genai.APIError
	if !errors.As(err, &apiErr) {
		var ptr *genai.APIError
		if errors.As(err, &ptr) && ptr != nil {
			apiErr = *ptr
		}
	}
	for _, detail := range apiErr.Details {
		for _, key := range []string{"retryDelay", "retry_delay", "retryAfter", "retry_after"} {
			if raw, ok := detail[key].(string); ok {
				if d, parseErr := time.ParseDuration(strings.TrimSpace(raw)); parseErr == nil && d > 0 {
					return d, true
				}
				if secs, parseErr := strconv.Atoi(strings.TrimSpace(raw)); parseErr == nil && secs > 0 {
					return time.Duration(secs) * time.Second, true
				}
			}
		}
	}
	if m := retryAfterSecRe.FindStringSubmatch(err.Error()); len(m) == 2 {
		if secs, parseErr := strconv.Atoi(m[1]); parseErr == nil && secs > 0 {
			return time.Duration(secs) * time.Second, true
		}
	}
	return 0, false
}

func computeRetryWait(base time.Duration, err error) time.Duration {
	wait := base
	if ra, ok := retryAfterFromError(err); ok && ra > wait {
		wait = ra
	}
	if wait > 120*time.Second {
		wait = 120 * time.Second
	}
	if wait <= 0 {
		return 0
	}
	jitter := time.Duration(rand.Float64() * 0.20 * float64(wait))
	return wait + jitter
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

var runIDRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

func isValidRunID(id string) bool {
	return id != "" && !strings.HasPrefix(id, "-") && runIDRe.MatchString(id)
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}
