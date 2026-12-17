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

// Package mcpserver exposes the Dreams MCP server and SEP-1865 MCP App tools
// and UI resource over the official Model Context Protocol Go SDK.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/danicat/dreams/internal/engine"
	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/setup"
	"github.com/danicat/dreams/internal/telemetry"
	"github.com/danicat/dreams/prompts"
	"github.com/danicat/dreams/ui"
)

const (
	// AppResourceURI is the SEP-1865 UI resource URI for the Dreams MCP App.
	AppResourceURI = "ui://dreams/app.html"
	// AppMIMEType is the required MIME type for Antigravity MCP Apps.
	AppMIMEType = "text/html;profile=mcp-app"
	// ServerName is the MCP server implementation name.
	ServerName = "dreams"
	// ServerVersion is the MCP server implementation version.
	ServerVersion = "1.0.0"
)

// Config configures the Dreams MCP server.
type Config struct {
	OKFDir            string
	BrainDir          string
	BinPath           string
	Engine            *engine.Engine
	LLM               llm.Client
	AppHTML           string
	InstallSchedule   func(hour, minute int, okfDir, binPath string) (string, error)
	UninstallSchedule func(binPath string) (string, error)
	AuthProbe         func(ctx context.Context, client llm.Client) error
}

// Server wraps an *mcp.Server with Dreams engine operations and detached run tracking.
type Server struct {
	cfg       Config
	eng       *engine.Engine
	llmClient llm.Client
	mcpSrv    *mcp.Server
	appHTML   string

	mu                sync.Mutex
	activeCancel      context.CancelFunc
	activeState       *engine.RunState
	modelsCache       []llm.ModelInfo
	modelsCachePrefix string
	modelsCacheAt     time.Time
}

// New constructs and registers the Dreams MCP server (1 model-visible tool,
// 1 UI resource, and 23 app-only tools).
func New(cfg Config) (*Server, error) {
	if cfg.OKFDir == "" {
		home, _ := os.UserHomeDir()
		cfg.OKFDir = filepath.Join(home, ".agents", "dreams")
	}
	if cfg.BrainDir == "" {
		home, _ := os.UserHomeDir()
		cfg.BrainDir = filepath.Join(home, ".gemini", "antigravity", "brain")
	}
	rc, _ := setup.LoadRuntimeConfig(cfg.OKFDir)
	client := cfg.LLM
	if client == nil {
		var err error
		client, err = setup.BuildLLMClient(context.Background(), rc)
		if err != nil {
			return nil, fmt.Errorf("init llm client: %w", err)
		}
	}
	eng := cfg.Engine
	if eng == nil {
		var err error
		eng, err = engine.New(engine.Config{
			OKFDir:      cfg.OKFDir,
			BrainDir:    cfg.BrainDir,
			ProjectsDir: rc.ProjectsDir,
			LLM:         client,
		})
		if err != nil {
			return nil, fmt.Errorf("init dreams engine: %w", err)
		}
	}
	if cfg.InstallSchedule == nil {
		cfg.InstallSchedule = setup.InstallSchedule
	}
	if cfg.UninstallSchedule == nil {
		cfg.UninstallSchedule = setup.UninstallSchedule
	}
	appHTML := cfg.AppHTML
	if appHTML == "" {
		appHTML = ui.AppHTML
	}
	s := &Server{
		cfg:       cfg,
		eng:       eng,
		llmClient: client,
		appHTML:   appHTML,
		mcpSrv: mcp.NewServer(&mcp.Implementation{
			Name:    ServerName,
			Version: ServerVersion,
		}, nil),
	}

	s.registerResources()
	s.registerTools()
	return s, nil
}

func (s *Server) engine() *engine.Engine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eng
}

func (s *Server) llm() llm.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.llmClient
}

// MCPServer returns the underlying *mcp.Server for custom transports or testing.
func (s *Server) MCPServer() *mcp.Server {
	return s.mcpSrv
}

// RunStdio serves the MCP server over stdin/stdout until ctx is cancelled or EOF.
func (s *Server) RunStdio(ctx context.Context) error {
	return s.mcpSrv.Run(ctx, &mcp.StdioTransport{})
}

func (s *Server) registerResources() {
	s.mcpSrv.AddResource(&mcp.Resource{
		URI:         AppResourceURI,
		Name:        "Dreams App",
		Title:       "Dreams",
		Description: "Two-tab Dreams Routine and Memory & Triage MCP App.",
		MIMEType:    AppMIMEType,
		Meta: mcp.Meta{
			"ui": map[string]any{
				"prefersBorder": false,
			},
		},
	}, s.handleAppResource)
}

func (s *Server) handleAppResource(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	html, err := s.resolveAppHTML()
	if err != nil {
		return nil, err
	}
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{
			{
				URI:      req.Params.URI,
				MIMEType: AppMIMEType,
				Text:     html,
			},
		},
	}, nil
}

func (s *Server) resolveAppHTML() (string, error) {
	if override := strings.TrimSpace(os.Getenv("DREAMS_APP_HTML")); override != "" {
		data, err := os.ReadFile(override)
		if err != nil {
			return "", fmt.Errorf("read DREAMS_APP_HTML %q: %w", override, err)
		}
		if len(data) == 0 {
			return "", fmt.Errorf("DREAMS_APP_HTML %q is empty", override)
		}
		return string(data), nil
	}
	if strings.TrimSpace(s.appHTML) == "" {
		return "", errors.New("dreams UI HTML bundle is empty; build ui/ or set DREAMS_APP_HTML")
	}
	return s.appHTML, nil
}

// ---- Tool input & output types ----

// OpenDreamsInput contains optional launch arguments for open_dreams.
type OpenDreamsInput struct {
	Tab       string `json:"tab,omitempty" jsonschema:"Optional initial tab: routine or memory"`
	Territory string `json:"territory,omitempty" jsonschema:"Optional territory slug to filter Memory tab"`
	Card      string `json:"card,omitempty" jsonschema:"Optional bundle-relative card path to open"`
}

// OpenDreamsOutput is the minimal structured payload returned by open_dreams.
type OpenDreamsOutput struct {
	Tab       string `json:"tab"`
	Territory string `json:"territory,omitempty"`
	Card      string `json:"card,omitempty"`
	OKFDir    string `json:"okf_dir"`
}

// EmptyInput represents a zero-argument tool call.
type EmptyInput struct{}

// GetRoutineOutput returns the saved routine configuration, active run state,
// and embedded default prompts for every LLM stage.
type GetRoutineOutput struct {
	Pipeline       engine.PipelineConfig `json:"pipeline"`
	Routine        engine.PipelineConfig `json:"routine"`
	RunState       engine.RunState       `json:"run_state"`
	DefaultPrompts map[string]string     `json:"default_prompts"`
}

// SaveRoutineInput accepts {pipeline: ...}, {routine: ...}, or flat {version, steps}.
type SaveRoutineInput struct {
	Pipeline *engine.PipelineConfig `json:"pipeline,omitempty"`
	Routine  *engine.PipelineConfig `json:"routine,omitempty"`
	Version  int                    `json:"version,omitempty"`
	Steps    []engine.StepConfig    `json:"steps,omitempty"`
}

// SaveRoutineOutput confirms the normalized routine was persisted.
type SaveRoutineOutput struct {
	Pipeline engine.PipelineConfig `json:"pipeline"`
	Routine  engine.PipelineConfig `json:"routine"`
	Saved    bool                  `json:"saved"`
}

// RunStepInput launches a single step, fast "nap", or the full pipeline ("all").
type RunStepInput struct {
	Step   string `json:"step,omitempty" jsonschema:"Step ID (map, spatial, associative, research_gate, research_search, research_deep, consolidate), nap, or all"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"Preview changes without writing cards"`
}

// RunStepOutput acknowledges an asynchronously started run.
type RunStepOutput struct {
	RunID  string `json:"run_id"`
	Step   string `json:"step"`
	Status string `json:"status"`
}

// CancelRunOutput reports whether an active run was cancelled.
type CancelRunOutput struct {
	Cancelled bool   `json:"cancelled"`
	RunID     string `json:"run_id,omitempty"`
	Status    string `json:"status"`
}

// ListMemoryInput filters cards for the Memory & Triage tab.
type ListMemoryInput struct {
	Kind      string `json:"kind,omitempty" jsonschema:"Layer filter: atlas, insights, graveyard, episodes, or empty for all"`
	Territory string `json:"territory,omitempty" jsonschema:"Optional territory slug filter"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Optional maximum number of cards to return"`
}

// MemoryCardItem mirrors store.CardSummary while exposing both path and rel_path for UI clients.
type MemoryCardItem struct {
	Kind              string             `json:"kind"`
	Origin            string             `json:"origin,omitempty"`
	Slug              string             `json:"slug"`
	Path              string             `json:"path"`
	RelPath           string             `json:"rel_path"`
	Title             string             `json:"title"`
	Description       string             `json:"description"`
	WhenToRead        string             `json:"when_to_read,omitempty"`
	Status            string             `json:"status"`
	Score             int                `json:"score,omitempty"`
	Territories       []string           `json:"territories,omitempty"`
	Tags              []string           `json:"tags,omitempty"`
	Sources           []string           `json:"sources,omitempty"`
	ProofTier         string             `json:"proof_tier,omitempty"`
	PromotionEligible bool               `json:"promotion_eligible,omitempty"`
	PromotionNote     *okf.PromotionNote `json:"promotion_note,omitempty"`
}

// ListMemoryOutput returns matching card summaries.
type ListMemoryOutput struct {
	Cards []MemoryCardItem `json:"cards"`
	Total int              `json:"total"`
}

// ReadCardInput specifies a bundle-relative Markdown card path.
type ReadCardInput struct {
	Path    string `json:"path,omitempty" jsonschema:"Bundle-relative card path (e.g. insights/my-card.md)"`
	RelPath string `json:"rel_path,omitempty" jsonschema:"Alias for path"`
}

// ReadCardOutput returns the parsed card metadata, Markdown body, and resolved absolute path.
type ReadCardOutput struct {
	Path        string       `json:"path"`
	RelPath     string       `json:"rel_path"`
	AbsPath     string       `json:"abs_path"`
	Title       string       `json:"title,omitempty"`
	Description string       `json:"description,omitempty"`
	Meta        okf.CardMeta `json:"meta"`
	Body        string       `json:"body"`
}

// ReviveCardInput names a graveyard card slug to revive.
type ReviveCardInput struct {
	Slug string `json:"slug" jsonschema:"Graveyard card slug to revive"`
}

// ReviveCardOutput confirms the revived schema card path.
type ReviveCardOutput struct {
	Slug    string `json:"slug"`
	Path    string `json:"path"`
	Revived bool   `json:"revived"`
}

// DeleteCardInput identifies a card to move to graveyard/ or permanently delete.
type DeleteCardInput struct {
	RelPath string `json:"rel_path,omitempty" jsonschema:"Bundle-relative card path (e.g. insights/my-card.md or graveyard/my-card.md)"`
	Path    string `json:"path,omitempty" jsonschema:"Alias for rel_path"`
}

// DeleteCardOutput reports whether the card was moved to graveyard or permanently deleted.
type DeleteCardOutput struct {
	RelPath   string `json:"rel_path"`
	Permanent bool   `json:"permanent"`
	Deleted   bool   `json:"deleted"`
}

// DeleteAllInput specifies which layer to trash or permanently empty.
type DeleteAllInput struct {
	Kind string `json:"kind" jsonschema:"Layer to delete: atlas, insights, episodes, all, or graveyard"`
}

// DeleteAllOutput reports how many cards were moved or permanently deleted.
type DeleteAllOutput struct {
	Kind      string `json:"kind"`
	Count     int    `json:"count"`
	Permanent bool   `json:"permanent"`
}

// GetStatsInput configures the telemetry window and harvest flag.
type GetStatsInput struct {
	Days    int   `json:"days,omitempty" jsonschema:"Trailing window in days (0 = all history)"`
	Harvest *bool `json:"harvest,omitempty" jsonschema:"Whether to harvest new transcript telemetry first (default true)"`
}

// StatsReadsView extends ReadsSummary with a top-level pull_rate for UI display.
type StatsReadsView struct {
	Total          int                      `json:"total"`
	Root           int                      `json:"root"`
	Subagent       int                      `json:"subagent"`
	UniqueSessions int                      `json:"unique_sessions"`
	PullRate       *float64                 `json:"pull_rate,omitempty"`
	ByLayer        []telemetry.LayerReadRow `json:"by_layer"`
}

// GetStatsOutput returns both UI-friendly top-level fields and the full telemetry Summary + Report.
type GetStatsOutput struct {
	WindowDays    int                          `json:"window_days"`
	Impressions   telemetry.ImpressionsSummary `json:"impressions"`
	Reads         StatsReadsView               `json:"reads"`
	TopCards      []telemetry.CardUsageRow     `json:"top_cards,omitempty"`
	UnpulledCards []string                     `json:"unpulled_cards,omitempty"`
	Recall        telemetry.RecallSummary      `json:"recall"`
	Summary       telemetry.Summary            `json:"summary"`
	Report        string                       `json:"report"`
}

// SetScheduleInput toggles the nightly OS schedule from the UI.
type SetScheduleInput struct {
	Enabled bool `json:"enabled" jsonschema:"Enable or disable the nightly Dreams schedule"`
	Hour    *int `json:"hour,omitempty" jsonschema:"Hour of day in 24h local time (0-23, default 3)"`
	Minute  *int `json:"minute,omitempty" jsonschema:"Minute of hour (0-59, default 0)"`
}

// SetScheduleOutput reports the resulting schedule state after installation or removal.
type SetScheduleOutput struct {
	Configured         bool   `json:"configured"`
	ScheduleConfigured bool   `json:"schedule_configured"`
	ScheduleHour       int    `json:"schedule_hour"`
	ScheduleMinute     int    `json:"schedule_minute"`
	Detail             string `json:"detail"`
	Message            string `json:"message"`
	ScheduleStatus     string `json:"schedule_status"`
	ScheduleBackend    string `json:"schedule_backend"`
	SchedulePath       string `json:"schedule_path,omitempty"`
}

// SaveSettingsInput updates non-secret app preferences in <okfDir>/config.json
// and hot-reloads the running engine. Layer 1 AI auth lives strictly in Antigravity
// plugin variables / host environment and cannot be overridden from the iframe.
type SaveSettingsInput struct {
	DefaultModel         *string   `json:"default_model,omitempty"`
	NapModel             *string   `json:"nap_model,omitempty"`
	DefaultThinkingLevel *string   `json:"default_thinking_level,omitempty"`
	NapThinkingLevel     *string   `json:"nap_thinking_level,omitempty"`
	DeepResearchAgent    *string `json:"deep_research_agent,omitempty"`
	ProjectsDir          *string `json:"projects_dir,omitempty"`
	SkillPreviewPrompt   *string `json:"skill_preview_prompt,omitempty"`
}

// ListModelsInput filters live Gemini models by family prefix.
type ListModelsInput struct {
	FamilyPrefix string `json:"family_prefix,omitempty" jsonschema:"Model family prefix filter (default gemini-4)"`
	Refresh      bool   `json:"refresh,omitempty" jsonschema:"Bypass the 10-minute in-memory cache"`
}

// ListModelsOutput returns live models discovered from the Gemini Models API.
type ListModelsOutput struct {
	Models       []llm.ModelInfo `json:"models"`
	FamilyFilter string          `json:"family_filter"`
	Cached       bool            `json:"cached"`
	Error        string          `json:"error,omitempty"`
}

// DigDeeperInput launches a web-grounded deep dive anchored on any memory card.
type DigDeeperInput struct {
	RelPath       string `json:"rel_path,omitempty" jsonschema:"Bundle-relative card path to investigate"`
	Path          string `json:"path,omitempty" jsonschema:"Alias for rel_path"`
	Model         string `json:"model,omitempty" jsonschema:"Optional model override (default gemini-4-argon)"`
	ThinkingLevel string `json:"thinking_level,omitempty" jsonschema:"Optional thinking level override (default high)"`
	Focus         string `json:"focus,omitempty" jsonschema:"Optional user focus question"`
}

// RestartServerOutput confirms an in-process hot-reload of config, auth, and engine.
type RestartServerOutput struct {
	Reloaded bool           `json:"reloaded"`
	Message  string         `json:"message"`
	Auth     llm.AuthStatus `json:"auth"`
}

// PreviewSkillInput requests an Agent Skill SKILL.md draft or revision from a schema card.
type PreviewSkillInput struct {
	Slug          string `json:"slug" jsonschema:"Schema card slug to synthesize into a SKILL.md preview"`
	Feedback      string `json:"feedback,omitempty" jsonschema:"Optional user feedback to revise the previous draft"`
	PreviousDraft string `json:"previous_draft,omitempty" jsonschema:"Previous SKILL.md draft to revise"`
	CustomPrompt  string `json:"custom_prompt,omitempty" jsonschema:"Optional one-off prompt override for skill synthesis"`
}

// PreviewSkillOutput returns the synthesized SKILL.md preview and persistence metadata.
type PreviewSkillOutput struct {
	Slug          string `json:"slug"`
	SchemaSlug    string `json:"schema_slug"`
	SkillName     string `json:"skill_name"`
	SkillMarkdown string `json:"skill_markdown"`
	Summary       string `json:"summary"`
	UpdatedAt     string `json:"updated_at"`
}

// ListSkillDraftsOutput returns saved skill drafts, remaining promotion-ready
// candidates without drafts, and the active/default skill preview prompt.
type ListSkillDraftsOutput struct {
	Drafts        []SkillDraft     `json:"drafts"`
	Candidates    []SkillCandidate `json:"candidates"`
	Prompt        string           `json:"prompt"`
	DefaultPrompt string           `json:"default_prompt"`
}

// DiscardSkillDraftInput identifies a saved skill draft to delete.
type DiscardSkillDraftInput struct {
	Slug string `json:"slug" jsonschema:"Skill draft slug to discard"`
}

// DiscardSkillDraftOutput confirms whether a skill draft was removed.
type DiscardSkillDraftOutput struct {
	Slug      string `json:"slug"`
	Discarded bool   `json:"discarded"`
}

// SettingsOutput mirrors setup.CheckResult with UI-expected aliases and public config.
type SettingsOutput struct {
	OK                 bool                      `json:"ok"`
	GoVersion          string                    `json:"go_version"`
	BinPath            string                    `json:"bin_path"`
	BinaryPath         string                    `json:"binary_path"`
	Auth               llm.AuthStatus            `json:"auth"`
	BrainDir           string                    `json:"brain_dir"`
	BrainDirExists     bool                      `json:"brain_dir_exists"`
	RootSessionCount   int                       `json:"root_session_count"`
	RootSessions       int                       `json:"root_sessions"`
	OKFDir             string                    `json:"okf_dir"`
	ManifestExists     bool                      `json:"manifest_exists"`
	ManifestPresent    bool                      `json:"manifest_present"`
	HasManifest        bool                      `json:"has_manifest"`
	ScheduleConfigured bool                      `json:"schedule_configured"`
	ScheduleHour       int                       `json:"schedule_hour"`
	ScheduleMinute     int                       `json:"schedule_minute"`
	ScheduleStatus     string                    `json:"schedule_status"`
	SchedulePath       string                    `json:"schedule_path,omitempty"`
	ScheduleBackend    string                    `json:"schedule_backend"`
	EnvPath            string                    `json:"env_path,omitempty"`
	EnvExists          bool                      `json:"env_exists"`
	Config             setup.PublicRuntimeConfig `json:"config"`
}

// ConfigureEnterpriseAuthInput writes Gemini Enterprise / Vertex AI ADC settings
// into ${PLUGIN_DATA}/.env and reloads live auth in-process.
type ConfigureEnterpriseAuthInput struct {
	Project  string `json:"project" jsonschema:"Google Cloud Project ID"`
	Location string `json:"location,omitempty" jsonschema:"Google Cloud Location (default global)"`
}

// RefreshAuthInput reloads ${PLUGIN_DATA}/.env and verifies live credentials.
type RefreshAuthInput struct {
	ExpectedBackend string `json:"expected_backend,omitempty" jsonschema:"Optional expected auth backend (gemini_api or gemini_enterprise)"`
}

func appOnlyMeta() mcp.Meta {
	return mcp.Meta{
		"ui": map[string]any{
			"visibility": []string{"app"},
		},
	}
}

func (s *Server) registerTools() {
	// 1. Model-visible tool: open_dreams
	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "open_dreams",
		Title:       "Dreams",
		Description: "Open the Dreams Routine and Memory & Triage app.",
		Meta: mcp.Meta{
			"ui": map[string]any{
				"resourceUri": AppResourceURI,
			},
			"com.google.antigravity/ui": map[string]any{
				"entrypoints": []map[string]any{
					{"type": "global", "title": "Dreams"},
				},
			},
		},
	}, s.handleOpenDreams)

	// 2. App-only tools (hidden from model via visibility: ["app"])
	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_get_routine",
		Title:       "Get Dreams Routine",
		Description: "Load pipeline.json routine configuration and current run state.",
		Meta:        appOnlyMeta(),
	}, s.handleGetRoutine)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_save_routine",
		Title:       "Save Dreams Routine",
		Description: "Validate and save pipeline.json routine configuration atomically.",
		Meta:        appOnlyMeta(),
	}, s.handleSaveRoutine)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_run_step",
		Title:       "Run Dreams Step",
		Description: "Launch a Dreams pipeline step (or all) asynchronously.",
		Meta:        appOnlyMeta(),
	}, s.handleRunStep)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_get_run_status",
		Title:       "Get Run Status",
		Description: "Read live in-memory and persisted .run_state.json status.",
		Meta:        appOnlyMeta(),
	}, s.handleGetRunStatus)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_cancel_run",
		Title:       "Cancel Active Run",
		Description: "Cancel the currently executing Dreams pipeline run.",
		Meta:        appOnlyMeta(),
	}, s.handleCancelRun)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_list_memory",
		Title:       "List Memory Cards",
		Description: "List OKF memory cards across atlas, insights, graveyard, and episodes.",
		Meta:        appOnlyMeta(),
	}, s.handleListMemory)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_read_card",
		Title:       "Read Memory Card",
		Description: "Read a single OKF Markdown card by bundle-relative path.",
		Meta:        appOnlyMeta(),
	}, s.handleReadCard)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_revive_card",
		Title:       "Revive Graveyard Card",
		Description: "Revive a retired card from graveyard/ back to its original layer (default insights/).",
		Meta:        appOnlyMeta(),
	}, s.handleReviveCard)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_get_stats",
		Title:       "Get Telemetry Stats",
		Description: "Return Dreams telemetry summary and pull-rate report.",
		Meta:        appOnlyMeta(),
	}, s.handleGetStats)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_get_settings",
		Title:       "Get Dreams Settings",
		Description: "Return read-only runtime, auth, path, and schedule diagnostics.",
		Meta:        appOnlyMeta(),
	}, s.handleGetSettings)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_set_schedule",
		Title:       "Set Dreams Nightly Schedule",
		Description: "Install or remove the nightly OS schedule (launchd on macOS, crontab on Linux).",
		Meta:        appOnlyMeta(),
	}, s.handleSetSchedule)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_save_settings",
		Title:       "Save Dreams Settings",
		Description: "Save runtime auth/model/housekeeping settings to config.json (0600) and hot-reload the live engine.",
		Meta:        appOnlyMeta(),
	}, s.handleSaveSettings)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_configure_enterprise_auth",
		Title:       "Configure Gemini Enterprise Auth",
		Description: "Write Gemini Enterprise / Vertex AI ADC configuration (project and location) to PLUGIN_DATA/.env and reload live auth.",
		Meta:        appOnlyMeta(),
	}, s.handleConfigureEnterpriseAuth)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_refresh_auth",
		Title:       "Refresh AI Auth from .env",
		Description: "Re-read PLUGIN_DATA/.env from disk and hot-reload the live LLM client and auth status.",
		Meta:        appOnlyMeta(),
	}, s.handleRefreshAuth)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_preview_skill",
		Title:       "Preview Agent Skill",
		Description: "Synthesize or revise a portable SKILL.md preview from a promotion-ready schema card and persist it.",
		Meta:        appOnlyMeta(),
	}, s.handlePreviewSkill)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_list_skill_drafts",
		Title:       "List Skill Drafts",
		Description: "List persisted Agent Skill drafts, promotion-ready schema candidates, and the active skill preview prompt.",
		Meta:        appOnlyMeta(),
	}, s.handleListSkillDrafts)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_discard_skill_draft",
		Title:       "Discard Skill Draft",
		Description: "Delete a persisted Agent Skill draft from skill_drafts/.",
		Meta:        appOnlyMeta(),
	}, s.handleDiscardSkillDraft)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_delete_card",
		Title:       "Delete Memory Card",
		Description: "Move an active memory card to graveyard/ or permanently delete a card in graveyard/.",
		Meta:        appOnlyMeta(),
	}, s.handleDeleteCard)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_delete_all",
		Title:       "Delete All Cards in Layer",
		Description: "Move all cards in an active layer (or all) to graveyard/, or permanently empty graveyard/.",
		Meta:        appOnlyMeta(),
	}, s.handleDeleteAll)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_list_models",
		Title:       "List Available Gemini Models",
		Description: "Query the live Gemini Models API for available models matching a family prefix (cached 10 minutes).",
		Meta:        appOnlyMeta(),
	}, s.handleListModels)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_dig_deeper",
		Title:       "Dig Deeper on Card",
		Description: "Run a web-grounded deep-dive investigation anchored on any memory card and write a cited insight.",
		Meta:        appOnlyMeta(),
	}, s.handleDigDeeper)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_combine_cards",
		Title:       "Combine Insight Cards",
		Description: "Synthesize two or more insight cards into one unified insight card and move absorbed originals to graveyard/.",
		Meta:        appOnlyMeta(),
	}, s.handleCombineCards)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_mark_skill_promoted",
		Title:       "Mark Skill Draft Promoted",
		Description: "Record a skill draft as created/promoted so Dreams tracks skills graduated from insights.",
		Meta:        appOnlyMeta(),
	}, s.handleMarkSkillPromoted)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_get_memory_graph",
		Title:       "Get Memory Graph",
		Description: "Return structured Memory Graph data (projects, episodes, insights, skills, graveyard) for Garden and Cosmos views.",
		Meta:        appOnlyMeta(),
	}, s.handleGetMemoryGraph)
}

func (s *Server) handleOpenDreams(_ context.Context, _ *mcp.CallToolRequest, in OpenDreamsInput) (*mcp.CallToolResult, OpenDreamsOutput, error) {
	tab := strings.ToLower(strings.TrimSpace(in.Tab))
	if tab != "memory" && tab != "routine" {
		if in.Territory != "" || in.Card != "" {
			tab = "memory"
		} else {
			tab = "routine"
		}
	}
	out := OpenDreamsOutput{
		Tab:       tab,
		Territory: strings.TrimSpace(in.Territory),
		Card:      strings.TrimSpace(in.Card),
		OKFDir:    s.cfg.OKFDir,
	}
	msg := fmt.Sprintf("Opened Dreams (%s tab).", tab)
	if out.Card != "" {
		msg = fmt.Sprintf("Opened Dreams on card %s.", out.Card)
	} else if out.Territory != "" {
		msg = fmt.Sprintf("Opened Dreams filtered to territory %s.", out.Territory)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: msg}},
	}, out, nil
}

func (s *Server) handleGetRoutine(_ context.Context, _ *mcp.CallToolRequest, _ EmptyInput) (*mcp.CallToolResult, GetRoutineOutput, error) {
	routine, err := s.engine().GetRoutine()
	if err != nil {
		return nil, GetRoutineOutput{}, err
	}
	rs := s.currentRunState()
	return nil, GetRoutineOutput{
		Pipeline:       routine,
		Routine:        routine,
		RunState:       rs,
		DefaultPrompts: engine.DefaultStepPrompts(),
	}, nil
}

func (s *Server) handleSaveRoutine(_ context.Context, _ *mcp.CallToolRequest, in SaveRoutineInput) (*mcp.CallToolResult, SaveRoutineOutput, error) {
	var rawCfg engine.PipelineConfig
	switch {
	case in.Pipeline != nil:
		rawCfg = *in.Pipeline
	case in.Routine != nil:
		rawCfg = *in.Routine
	default:
		rawCfg = engine.PipelineConfig{
			Version: in.Version,
			Steps:   in.Steps,
		}
	}
	norm, err := engine.NormalizePipelineConfig(rawCfg)
	if err != nil {
		return nil, SaveRoutineOutput{}, err
	}
	if err := s.engine().SaveRoutine(norm); err != nil {
		return nil, SaveRoutineOutput{}, err
	}
	return nil, SaveRoutineOutput{
		Pipeline: norm,
		Routine:  norm,
		Saved:    true,
	}, nil
}

func (s *Server) handleRunStep(_ context.Context, req *mcp.CallToolRequest, in RunStepInput) (*mcp.CallToolResult, RunStepOutput, error) {
	stepID := strings.ToLower(strings.TrimSpace(in.Step))
	if stepID == "" {
		stepID = "all"
	}

	s.mu.Lock()
	if s.activeCancel != nil {
		runningID := ""
		if s.activeState != nil {
			runningID = s.activeState.RunID
		}
		s.mu.Unlock()
		return nil, RunStepOutput{}, fmt.Errorf("a run is already in progress (%s)", runningID)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	runID := fmt.Sprintf("run-%d", time.Now().UTC().UnixMilli())
	nowISO := time.Now().UTC().Format(time.RFC3339)
	initial := engine.RunState{
		RunID:     runID,
		Step:      stepID,
		Status:    "running",
		Message:   fmt.Sprintf("Starting %s", stepID),
		StartedAt: nowISO,
		Error:     "",
		Logs:      engine.AppendRunLog(nil, fmt.Sprintf("Starting %s", stepID)),
	}
	s.activeCancel = cancel
	s.activeState = &initial
	s.mu.Unlock()

	if !in.DryRun {
		switch stepID {
		case "all":
			_ = engine.ClearStepsLastRun(s.cfg.OKFDir)
		case "nap":
			_ = engine.ClearStepsLastRun(s.cfg.OKFDir, engine.StepMap, engine.StepSpatial, engine.StepAssociative)
		case engine.StepResearch:
			_ = engine.ClearStepsLastRun(s.cfg.OKFDir, engine.StepResearchGate, engine.StepResearchSearch, engine.StepResearchDeep, engine.StepConsolidate)
		default:
			_ = engine.ClearStepsLastRun(s.cfg.OKFDir, stepID)
		}
	}

	_ = engine.SaveRunState(s.cfg.OKFDir, initial)

	var progressToken any
	var session *mcp.ServerSession
	if req != nil {
		if req.Params != nil {
			progressToken = req.Params.GetProgressToken()
		}
		session = req.Session
	}

	onProgress := func(ev engine.ProgressEvent) {
		s.mu.Lock()
		if s.activeState != nil && s.activeState.RunID == runID {
			st := *s.activeState
			if ev.Step != "" {
				st.Step = ev.Step
			}
			if ev.Status != "" {
				st.Status = ev.Status
			}
			st.Current = ev.Current
			st.Total = ev.Total
			st.Message = ev.Message
			if ev.Message != "" {
				st.Logs = engine.AppendRunLog(st.Logs, fmt.Sprintf("[%s] %s", st.Step, ev.Message))
			} else if ev.Error != "" {
				st.Logs = engine.AppendRunLog(st.Logs, fmt.Sprintf("[%s] ERROR: %s", st.Step, ev.Error))
			}
			s.activeState = &st
			_ = engine.SaveRunState(s.cfg.OKFDir, st)
		}
		s.mu.Unlock()

		if progressToken != nil && session != nil {
			notifyCtx, notifyCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = session.NotifyProgress(notifyCtx, &mcp.ProgressNotificationParams{
				ProgressToken: progressToken,
				Progress:      float64(ev.Current),
				Total:         float64(ev.Total),
				Message:       ev.Message,
			})
			notifyCancel()
		}
	}

	go func() {
		defer cancel()
		eng := s.engine()
		rc, _ := setup.LoadRuntimeConfig(s.cfg.OKFDir)
		var runErr error
		switch stepID {
		case "all":
			_, runErr = eng.Run(runCtx, engine.RunOpts{
				DryRun:               in.DryRun,
				DefaultModel:         rc.DefaultModel,
				DefaultThinkingLevel: rc.DefaultThinkingLevel,
				DeepResearchAgent:    rc.DeepResearchAgent,
			}, onProgress)
		case "nap":
			_, runErr = eng.Run(runCtx, engine.RunOpts{
				Nap:                  true,
				DryRun:               in.DryRun,
				DefaultModel:         rc.NapModel,
				DefaultThinkingLevel: rc.NapThinkingLevel,
				DeepResearchAgent:    rc.DeepResearchAgent,
			}, onProgress)
		default:
			_, runErr = eng.RunStep(runCtx, stepID, engine.StepOpts{
				DryRun:               in.DryRun,
				DefaultModel:         rc.DefaultModel,
				DefaultThinkingLevel: rc.DefaultThinkingLevel,
				DeepResearchAgent:    rc.DeepResearchAgent,
			}, onProgress)
		}

		finishedAt := time.Now().UTC().Format(time.RFC3339)
		s.mu.Lock()
		st := initial
		if s.activeState != nil && s.activeState.RunID == runID {
			st = *s.activeState
		}
		st.FinishedAt = finishedAt
		switch {
		case errors.Is(runErr, context.Canceled):
			st.Status = "cancelled"
			st.Error = "cancelled by user"
			st.Logs = engine.AppendRunLog(st.Logs, "Run cancelled by user")
		case runErr != nil:
			st.Status = "failed"
			st.Error = runErr.Error()
			st.Logs = engine.AppendRunLog(st.Logs, "Run failed: "+runErr.Error())
		default:
			st.Status = "completed"
			st.Error = ""
			st.Logs = engine.AppendRunLog(st.Logs, fmt.Sprintf("Completed %s", stepID))
		}
		s.activeState = &st
		s.activeCancel = nil
		s.mu.Unlock()

		_ = engine.SaveRunState(s.cfg.OKFDir, st)
	}()

	return nil, RunStepOutput{
		RunID:  runID,
		Step:   stepID,
		Status: "running",
	}, nil
}

func (s *Server) handleGetRunStatus(_ context.Context, _ *mcp.CallToolRequest, _ EmptyInput) (*mcp.CallToolResult, engine.RunState, error) {
	return nil, s.currentRunState(), nil
}

func (s *Server) currentRunState() engine.RunState {
	s.mu.Lock()
	if s.activeState != nil {
		st := *s.activeState
		s.mu.Unlock()
		return st
	}
	s.mu.Unlock()

	st, err := engine.LoadRunState(s.cfg.OKFDir)
	if err != nil {
		return engine.RunState{Status: "idle"}
	}
	if st.Status == "" {
		st.Status = "idle"
	}
	return st
}

func (s *Server) handleCancelRun(_ context.Context, _ *mcp.CallToolRequest, _ EmptyInput) (*mcp.CallToolResult, CancelRunOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeCancel == nil {
		return nil, CancelRunOutput{
			Cancelled: false,
			Status:    "idle",
		}, nil
	}
	s.activeCancel()
	runID := ""
	if s.activeState != nil {
		runID = s.activeState.RunID
		st := *s.activeState
		st.Status = "cancelling"
		s.activeState = &st
	}
	return nil, CancelRunOutput{
		Cancelled: true,
		RunID:     runID,
		Status:    "cancelling",
	}, nil
}

func (s *Server) handleListMemory(_ context.Context, _ *mcp.CallToolRequest, in ListMemoryInput) (*mcp.CallToolResult, ListMemoryOutput, error) {
	cards, err := s.engine().ListCards(in.Kind, in.Territory, in.Limit)
	if err != nil {
		return nil, ListMemoryOutput{}, err
	}
	items := make([]MemoryCardItem, 0, len(cards))
	for _, c := range cards {
		items = append(items, MemoryCardItem{
			Kind:              c.Kind,
			Origin:            c.Origin,
			Slug:              c.Slug,
			Path:              c.Path,
			RelPath:           c.Path,
			Title:             c.Title,
			Description:       c.Description,
			WhenToRead:        c.WhenToRead,
			Status:            c.Status,
			Score:             c.Score,
			Territories:       c.Territories,
			Tags:              c.Tags,
			Sources:           c.Sources,
			ProofTier:         c.ProofTier,
			PromotionEligible: c.PromotionEligible,
			PromotionNote:     c.PromotionNote,
		})
	}
	return nil, ListMemoryOutput{
		Cards: items,
		Total: len(items),
	}, nil
}

func (s *Server) handleReadCard(_ context.Context, _ *mcp.CallToolRequest, in ReadCardInput) (*mcp.CallToolResult, ReadCardOutput, error) {
	rel := strings.TrimSpace(in.Path)
	if rel == "" {
		rel = strings.TrimSpace(in.RelPath)
	}
	if rel == "" {
		return nil, ReadCardOutput{}, errors.New("card path is required")
	}
	detail, err := s.engine().ReadCard(rel)
	if err != nil {
		return nil, ReadCardOutput{}, err
	}
	absPath := filepath.Join(s.cfg.OKFDir, filepath.FromSlash(detail.Path))
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = resolved
	}
	return nil, ReadCardOutput{
		Path:        detail.Path,
		RelPath:     detail.Path,
		AbsPath:     absPath,
		Title:       detail.Meta.Title,
		Description: detail.Meta.Description,
		Meta:        detail.Meta,
		Body:        detail.Body,
	}, nil
}

func (s *Server) handleReviveCard(_ context.Context, _ *mcp.CallToolRequest, in ReviveCardInput) (*mcp.CallToolResult, ReviveCardOutput, error) {
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		return nil, ReviveCardOutput{}, errors.New("slug is required")
	}
	dest, err := s.engine().ReviveCard(slug, time.Now().UTC().Format(time.RFC3339), nil)
	if err != nil {
		return nil, ReviveCardOutput{}, err
	}
	return nil, ReviveCardOutput{
		Slug:    slug,
		Path:    dest,
		Revived: true,
	}, nil
}

func (s *Server) handleGetStats(_ context.Context, _ *mcp.CallToolRequest, in GetStatsInput) (*mcp.CallToolResult, GetStatsOutput, error) {
	harvest := true
	if in.Harvest != nil {
		harvest = *in.Harvest
	}
	summary, report, err := s.engine().Stats(in.Days, harvest)
	if err != nil {
		return nil, GetStatsOutput{}, err
	}
	unpulled := make([]string, 0, len(summary.UnpulledCards))
	for _, u := range summary.UnpulledCards {
		unpulled = append(unpulled, u.Card)
	}
	return nil, GetStatsOutput{
		WindowDays:  summary.WindowDays,
		Impressions: summary.Impressions,
		Reads: StatsReadsView{
			Total:          summary.Reads.Total,
			Root:           summary.Reads.Root,
			Subagent:       summary.Reads.Subagent,
			UniqueSessions: summary.Reads.UniqueSessions,
			PullRate:       summary.Impressions.SessionPullRatePct,
			ByLayer:        summary.Reads.ByLayer,
		},
		TopCards:      summary.Cards,
		UnpulledCards: unpulled,
		Recall:        summary.Recall,
		Summary:       summary,
		Report:        report,
	}, nil
}

func (s *Server) buildSettingsOutput(ctx context.Context) SettingsOutput {
	res := setup.Check(ctx, setup.Config{
		OKFDir:   s.cfg.OKFDir,
		BrainDir: s.cfg.BrainDir,
		BinPath:  s.cfg.BinPath,
	})
	rc, _ := setup.LoadRuntimeConfig(s.cfg.OKFDir)
	return SettingsOutput{
		OK:                 res.OK,
		GoVersion:          res.GoVersion,
		BinPath:            res.BinPath,
		BinaryPath:         res.BinPath,
		Auth:               res.Auth,
		BrainDir:           res.BrainDir,
		BrainDirExists:     res.BrainDirExists,
		RootSessionCount:   res.RootSessionCount,
		RootSessions:       res.RootSessionCount,
		OKFDir:             res.OKFDir,
		ManifestExists:     res.ManifestExists,
		ManifestPresent:    res.ManifestExists,
		HasManifest:        res.ManifestExists,
		ScheduleConfigured: res.ScheduleConfigured,
		ScheduleHour:       res.ScheduleHour,
		ScheduleMinute:     res.ScheduleMinute,
		ScheduleStatus:     res.ScheduleStatus,
		SchedulePath:       res.SchedulePath,
		ScheduleBackend:    res.ScheduleBackend,
		EnvPath:            setup.DotEnvPath(),
		EnvExists:          setup.DotEnvExists(),
		Config:             rc.Public(),
	}
}

func (s *Server) reloadEngineFromEnv(ctx context.Context) error {
	if _, _, err := setup.ReloadDotEnv(); err != nil {
		return fmt.Errorf("reload .env: %w", err)
	}
	rc, err := setup.LoadRuntimeConfig(s.cfg.OKFDir)
	if err != nil {
		return fmt.Errorf("load runtime config: %w", err)
	}
	client, err := setup.BuildLLMClient(ctx, rc)
	if err != nil {
		return fmt.Errorf("reload llm client: %w", err)
	}
	newEng, err := engine.New(engine.Config{
		OKFDir:      s.cfg.OKFDir,
		BrainDir:    s.cfg.BrainDir,
		ProjectsDir: rc.ProjectsDir,
		LLM:         client,
	})
	if err != nil {
		return fmt.Errorf("reload dreams engine: %w", err)
	}
	s.mu.Lock()
	s.eng = newEng
	s.llmClient = client
	s.modelsCache = nil
	s.modelsCacheAt = time.Time{}
	s.mu.Unlock()
	return nil
}

func (s *Server) probeAuth(ctx context.Context) error {
	client := s.llm()
	if s.cfg.AuthProbe != nil {
		return s.cfg.AuthProbe(ctx, client)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err := client.ListModels(probeCtx, "gemini-")
	if err != nil {
		return errors.New(llm.RedactSecrets(err.Error()))
	}
	return nil
}

func (s *Server) handleConfigureEnterpriseAuth(ctx context.Context, _ *mcp.CallToolRequest, in ConfigureEnterpriseAuthInput) (*mcp.CallToolResult, SettingsOutput, error) {
	project := strings.TrimSpace(in.Project)
	location := strings.TrimSpace(in.Location)
	if project == "" {
		return nil, SettingsOutput{}, errors.New("Google Cloud Project ID is required")
	}
	if location == "" {
		location = "global"
	}
	if _, err := setup.WriteEnterpriseDotEnv(project, location); err != nil {
		return nil, SettingsOutput{}, err
	}
	if err := s.reloadEngineFromEnv(ctx); err != nil {
		return nil, SettingsOutput{}, err
	}
	return nil, s.buildSettingsOutput(ctx), nil
}

func (s *Server) handleRefreshAuth(ctx context.Context, _ *mcp.CallToolRequest, in RefreshAuthInput) (*mcp.CallToolResult, SettingsOutput, error) {
	envPath := setup.DotEnvPath()
	if !setup.DotEnvExists() {
		return nil, SettingsOutput{}, fmt.Errorf("Config file not found at %s. Create it with your credentials and click Refresh.", envPath)
	}
	if err := s.reloadEngineFromEnv(ctx); err != nil {
		return nil, SettingsOutput{}, err
	}
	out := s.buildSettingsOutput(ctx)
	expected := strings.TrimSpace(in.ExpectedBackend)
	if expected != "" && out.Auth.Backend != expected {
		if expected == "gemini_api" {
			return nil, SettingsOutput{}, fmt.Errorf(
				"%s is not configured for API key auth (currently: %s). Set GOOGLE_GENAI_USE_ENTERPRISE=false and GEMINI_API_KEY=<your-key> in %s, then click Refresh.",
				envPath, out.Auth.Backend, envPath,
			)
		}
		return nil, SettingsOutput{}, fmt.Errorf(
			"%s is configured for %s instead of %s.",
			envPath, out.Auth.Backend, expected,
		)
	}
	if !out.Auth.Configured {
		return nil, SettingsOutput{}, errors.New(out.Auth.Detail)
	}
	if err := s.probeAuth(ctx); err != nil {
		if expected == "gemini_api" || out.Auth.Backend == "gemini_api" {
			return nil, SettingsOutput{}, fmt.Errorf("API key validation failed: %w", err)
		}
		return nil, SettingsOutput{}, fmt.Errorf("Credential validation failed: %w", err)
	}
	return nil, out, nil
}

func (s *Server) handleGetSettings(ctx context.Context, _ *mcp.CallToolRequest, _ EmptyInput) (*mcp.CallToolResult, SettingsOutput, error) {
	return nil, s.buildSettingsOutput(ctx), nil
}

func (s *Server) handleSaveSettings(ctx context.Context, _ *mcp.CallToolRequest, in SaveSettingsInput) (*mcp.CallToolResult, SettingsOutput, error) {
	rc, err := setup.LoadRuntimeConfig(s.cfg.OKFDir)
	if err != nil {
		return nil, SettingsOutput{}, err
	}
	if in.DefaultModel != nil {
		rc.DefaultModel = *in.DefaultModel
	}
	if in.NapModel != nil {
		rc.NapModel = *in.NapModel
	}
	if in.DefaultThinkingLevel != nil {
		rc.DefaultThinkingLevel = *in.DefaultThinkingLevel
	}
	if in.NapThinkingLevel != nil {
		rc.NapThinkingLevel = *in.NapThinkingLevel
	}
	if in.DeepResearchAgent != nil {
		rc.DeepResearchAgent = *in.DeepResearchAgent
	}
	if in.ProjectsDir != nil {
		rc.ProjectsDir = *in.ProjectsDir
	}
	if in.SkillPreviewPrompt != nil {
		rc.SkillPreviewPrompt = *in.SkillPreviewPrompt
	}

	saved, err := setup.SaveRuntimeConfig(s.cfg.OKFDir, rc)
	if err != nil {
		return nil, SettingsOutput{}, err
	}

	// Hot-reload live LLM client and Engine so updated preferences take effect immediately.
	client, err := setup.BuildLLMClient(ctx, saved)
	if err != nil {
		return nil, SettingsOutput{}, fmt.Errorf("reload llm client: %w", err)
	}
	newEng, err := engine.New(engine.Config{
		OKFDir:      s.cfg.OKFDir,
		BrainDir:    s.cfg.BrainDir,
		ProjectsDir: saved.ProjectsDir,
		LLM:         client,
	})
	if err != nil {
		return nil, SettingsOutput{}, fmt.Errorf("reload dreams engine: %w", err)
	}
	s.mu.Lock()
	s.eng = newEng
	s.llmClient = client
	s.modelsCache = nil
	s.modelsCacheAt = time.Time{}
	s.mu.Unlock()

	return nil, s.buildSettingsOutput(ctx), nil
}

func (s *Server) handlePreviewSkill(ctx context.Context, _ *mcp.CallToolRequest, in PreviewSkillInput) (*mcp.CallToolResult, PreviewSkillOutput, error) {
	slug := okf.Slugify(in.Slug, 64)
	if strings.TrimSpace(in.Slug) == "" {
		return nil, PreviewSkillOutput{}, errors.New("slug is required")
	}
	detail, err := s.engine().ReadCard("insights/" + slug + ".md")
	if err != nil {
		return nil, PreviewSkillOutput{}, fmt.Errorf("read schema %q: %w", slug, err)
	}

	rc, _ := setup.LoadRuntimeConfig(s.cfg.OKFDir)
	model := rc.DefaultModel
	if model == "" {
		model = llm.DefaultModel()
	}

	sysPrompt := strings.TrimSpace(in.CustomPrompt)
	if sysPrompt == "" {
		sysPrompt = strings.TrimSpace(rc.SkillPreviewPrompt)
	}
	if sysPrompt == "" {
		loaded, err := prompts.Load("skill_preview.md")
		if err != nil {
			return nil, PreviewSkillOutput{}, fmt.Errorf("load skill_preview.md: %w", err)
		}
		sysPrompt = loaded
	}

	var userPrompt strings.Builder
	fmt.Fprintf(&userPrompt, "Schema slug: %s\nTitle: %s\nDescription: %s\nWhen to read: %s\n\nSchema content:\n%s\n",
		slug, detail.Meta.Title, detail.Meta.Description, detail.Meta.WhenToRead, detail.Body)
	if detail.Meta.Promotion != nil {
		fmt.Fprintf(&userPrompt, "\nPromotion note: target_type=%s target_location=%s rationale=%s proposed_change=%s\n",
			detail.Meta.Promotion.TargetType,
			detail.Meta.Promotion.TargetLocation,
			detail.Meta.Promotion.Rationale,
			detail.Meta.Promotion.ProposedChange,
		)
	}
	if strings.TrimSpace(in.Feedback) != "" {
		fmt.Fprintf(&userPrompt, "\nPrevious SKILL.md draft:\n%s\n\nUser feedback to apply:\n%s\n",
			in.PreviousDraft, in.Feedback)
	}

	resp, err := s.llm().GenerateJSON(ctx, llm.JSONRequest{
		Model:             model,
		SystemInstruction: sysPrompt,
		Prompt:            userPrompt.String(),
		Schema:            previewSkillSchema(),
		ThinkingLevel:     llm.DefaultThinkingLevel,
	})
	if err != nil {
		return nil, PreviewSkillOutput{}, fmt.Errorf("generate skill preview: %w", err)
	}

	rawBytes, err := json.Marshal(resp.Data)
	if err != nil {
		return nil, PreviewSkillOutput{}, fmt.Errorf("marshal skill preview response: %w", err)
	}
	var out PreviewSkillOutput
	if err := json.Unmarshal(rawBytes, &out); err != nil {
		return nil, PreviewSkillOutput{}, fmt.Errorf("parse skill preview response: %w", err)
	}
	if strings.TrimSpace(out.SkillName) == "" {
		out.SkillName = slug
	} else {
		out.SkillName = okf.Slugify(out.SkillName, 64)
	}
	if strings.TrimSpace(out.SkillMarkdown) == "" {
		return nil, PreviewSkillOutput{}, errors.New("model returned empty skill_markdown")
	}

	nowISO := time.Now().UTC().Format(time.RFC3339)
	out.Slug = slug
	out.SchemaSlug = slug
	out.UpdatedAt = nowISO

	if err := saveSkillDraft(s.cfg.OKFDir, SkillDraft{
		Slug:          out.Slug,
		SchemaSlug:    out.SchemaSlug,
		SkillName:     out.SkillName,
		Summary:       out.Summary,
		SkillMarkdown: out.SkillMarkdown,
		UpdatedAt:     out.UpdatedAt,
	}); err != nil {
		return nil, PreviewSkillOutput{}, fmt.Errorf("save skill draft: %w", err)
	}
	return nil, out, nil
}

func (s *Server) handleListSkillDrafts(_ context.Context, _ *mcp.CallToolRequest, _ EmptyInput) (*mcp.CallToolResult, ListSkillDraftsOutput, error) {
	drafts, err := listSkillDrafts(s.cfg.OKFDir)
	if err != nil {
		return nil, ListSkillDraftsOutput{}, err
	}
	drafted := make(map[string]struct{}, len(drafts))
	for _, d := range drafts {
		drafted[d.Slug] = struct{}{}
		if d.SchemaSlug != "" {
			drafted[d.SchemaSlug] = struct{}{}
		}
	}

	insights, err := s.engine().ListCards("insights", "", 0)
	if err != nil {
		return nil, ListSkillDraftsOutput{}, err
	}
	candidates := make([]SkillCandidate, 0)
	for _, sc := range insights {
		if !sc.PromotionEligible {
			continue
		}
		if _, hasDraft := drafted[sc.Slug]; hasDraft {
			continue
		}
		candidates = append(candidates, SkillCandidate{
			Slug:          sc.Slug,
			Path:          sc.Path,
			RelPath:       sc.Path,
			Title:         sc.Title,
			Description:   sc.Description,
			Score:         sc.Score,
			Territories:   sc.Territories,
			PromotionNote: sc.PromotionNote,
		})
	}

	rc, _ := setup.LoadRuntimeConfig(s.cfg.OKFDir)
	defaultPrompt, _ := prompts.Load("skill_preview.md")

	return nil, ListSkillDraftsOutput{
		Drafts:        drafts,
		Candidates:    candidates,
		Prompt:        rc.SkillPreviewPrompt,
		DefaultPrompt: defaultPrompt,
	}, nil
}

func (s *Server) handleDiscardSkillDraft(_ context.Context, _ *mcp.CallToolRequest, in DiscardSkillDraftInput) (*mcp.CallToolResult, DiscardSkillDraftOutput, error) {
	discarded, err := discardSkillDraft(s.cfg.OKFDir, in.Slug)
	if err != nil {
		return nil, DiscardSkillDraftOutput{}, err
	}
	return nil, DiscardSkillDraftOutput{
		Slug:      okf.Slugify(in.Slug, 64),
		Discarded: discarded,
	}, nil
}

func (s *Server) handleDeleteCard(_ context.Context, _ *mcp.CallToolRequest, in DeleteCardInput) (*mcp.CallToolResult, DeleteCardOutput, error) {
	rel := strings.TrimSpace(in.RelPath)
	if rel == "" {
		rel = strings.TrimSpace(in.Path)
	}
	if rel == "" {
		return nil, DeleteCardOutput{}, errors.New("rel_path is required")
	}
	perm, err := s.engine().DeleteCard(rel)
	if err != nil {
		return nil, DeleteCardOutput{}, err
	}
	return nil, DeleteCardOutput{
		RelPath:   rel,
		Permanent: perm,
		Deleted:   true,
	}, nil
}

func (s *Server) handleDeleteAll(_ context.Context, _ *mcp.CallToolRequest, in DeleteAllInput) (*mcp.CallToolResult, DeleteAllOutput, error) {
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		return nil, DeleteAllOutput{}, errors.New("kind is required")
	}
	count, perm, err := s.engine().DeleteAllCards(kind)
	if err != nil {
		return nil, DeleteAllOutput{}, err
	}
	return nil, DeleteAllOutput{
		Kind:      kind,
		Count:     count,
		Permanent: perm,
	}, nil
}

func (s *Server) handleListModels(ctx context.Context, _ *mcp.CallToolRequest, in ListModelsInput) (*mcp.CallToolResult, ListModelsOutput, error) {
	prefix := strings.TrimSpace(in.FamilyPrefix)
	if prefix == "" {
		prefix = "gemini-4"
	}

	s.mu.Lock()
	if !in.Refresh && s.modelsCachePrefix == prefix && len(s.modelsCache) > 0 && time.Since(s.modelsCacheAt) < 10*time.Minute {
		cached := append([]llm.ModelInfo(nil), s.modelsCache...)
		s.mu.Unlock()
		return nil, ListModelsOutput{
			Models:       cached,
			FamilyFilter: prefix,
			Cached:       true,
		}, nil
	}
	s.mu.Unlock()

	models, err := s.llm().ListModels(ctx, prefix)
	if err != nil {
		return nil, ListModelsOutput{
			Models:       []llm.ModelInfo{},
			FamilyFilter: prefix,
			Error:        err.Error(),
		}, nil
	}
	if models == nil {
		models = []llm.ModelInfo{}
	}

	s.mu.Lock()
	s.modelsCache = append([]llm.ModelInfo(nil), models...)
	s.modelsCachePrefix = prefix
	s.modelsCacheAt = time.Now()
	s.mu.Unlock()

	return nil, ListModelsOutput{
		Models:       models,
		FamilyFilter: prefix,
	}, nil
}

func (s *Server) handleDigDeeper(_ context.Context, req *mcp.CallToolRequest, in DigDeeperInput) (*mcp.CallToolResult, RunStepOutput, error) {
	rel := strings.TrimSpace(in.RelPath)
	if rel == "" {
		rel = strings.TrimSpace(in.Path)
	}
	if rel == "" {
		return nil, RunStepOutput{}, errors.New("rel_path is required")
	}

	s.mu.Lock()
	if s.activeCancel != nil {
		runningID := ""
		if s.activeState != nil {
			runningID = s.activeState.RunID
		}
		s.mu.Unlock()
		return nil, RunStepOutput{}, fmt.Errorf("a run is already in progress (%s)", runningID)
	}

	runCtx, cancel := context.WithCancel(context.Background())
	runID := fmt.Sprintf("dig-%d", time.Now().UTC().UnixMilli())
	nowISO := time.Now().UTC().Format(time.RFC3339)
	initial := engine.RunState{
		RunID:     runID,
		Step:      "dig_deeper",
		Status:    "running",
		Message:   fmt.Sprintf("Digging deeper into %s", rel),
		StartedAt: nowISO,
		Logs:      engine.AppendRunLog(nil, fmt.Sprintf("Digging deeper into %s", rel)),
	}
	s.activeCancel = cancel
	s.activeState = &initial
	s.mu.Unlock()

	_ = engine.SaveRunState(s.cfg.OKFDir, initial)

	var progressToken any
	var session *mcp.ServerSession
	if req != nil {
		if req.Params != nil {
			progressToken = req.Params.GetProgressToken()
		}
		session = req.Session
	}

	onProgress := func(ev engine.ProgressEvent) {
		s.mu.Lock()
		if s.activeState != nil && s.activeState.RunID == runID {
			st := *s.activeState
			if ev.Step != "" {
				st.Step = ev.Step
			}
			if ev.Status != "" {
				st.Status = ev.Status
			}
			st.Current = ev.Current
			st.Total = ev.Total
			st.Message = ev.Message
			if ev.Message != "" {
				st.Logs = engine.AppendRunLog(st.Logs, ev.Message)
			}
			s.activeState = &st
			_ = engine.SaveRunState(s.cfg.OKFDir, st)
		}
		s.mu.Unlock()

		if progressToken != nil && session != nil {
			notifyCtx, notifyCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = session.NotifyProgress(notifyCtx, &mcp.ProgressNotificationParams{
				ProgressToken: progressToken,
				Progress:      float64(ev.Current),
				Total:         float64(ev.Total),
				Message:       ev.Message,
			})
			notifyCancel()
		}
	}

	go func() {
		defer cancel()
		res, runErr := s.engine().DigDeeper(runCtx, engine.DigDeeperOpts{
			RelPath:       rel,
			Model:         in.Model,
			ThinkingLevel: in.ThinkingLevel,
			Focus:         in.Focus,
		}, onProgress)

		finishedAt := time.Now().UTC().Format(time.RFC3339)
		s.mu.Lock()
		st := initial
		if s.activeState != nil && s.activeState.RunID == runID {
			st = *s.activeState
		}
		st.FinishedAt = finishedAt
		switch {
		case errors.Is(runErr, context.Canceled):
			st.Status = "cancelled"
			st.Error = "cancelled by user"
			st.Logs = engine.AppendRunLog(st.Logs, "Deep dive cancelled by user")
		case runErr != nil:
			st.Status = "failed"
			st.Error = runErr.Error()
			st.Logs = engine.AppendRunLog(st.Logs, "Deep dive failed: "+runErr.Error())
		default:
			st.Status = "completed"
			st.Error = ""
			st.ResultPath = res.RelPath
			st.Message = fmt.Sprintf("Created %s", res.RelPath)
			st.Logs = engine.AppendRunLog(st.Logs, fmt.Sprintf("Saved discovery %s", res.RelPath))
		}
		s.activeState = &st
		s.activeCancel = nil
		s.mu.Unlock()

		_ = engine.SaveRunState(s.cfg.OKFDir, st)
	}()

	return nil, RunStepOutput{
		RunID:  runID,
		Step:   "dig_deeper",
		Status: "running",
	}, nil
}

func (s *Server) handleGetMemoryGraph(_ context.Context, _ *mcp.CallToolRequest, _ EmptyInput) (*mcp.CallToolResult, MemoryGraphData, error) {
	graph, err := buildMemoryGraph(s.cfg.OKFDir)
	if err != nil {
		return nil, MemoryGraphData{}, err
	}
	return nil, graph, nil
}

func previewSkillSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"skill_name": map[string]any{
				"type":        "string",
				"description": "Lowercase hyphenated Agent Skill name (e.g. atomic-file-writes)",
			},
			"skill_markdown": map[string]any{
				"type":        "string",
				"description": "Complete SKILL.md contents starting with YAML frontmatter (name, description, license: Apache-2.0)",
			},
			"summary": map[string]any{
				"type":        "string",
				"description": "One-sentence plain-English summary of what this skill teaches",
			},
		},
		"required": []string{"skill_name", "skill_markdown", "summary"},
	}
}

func (s *Server) handleSetSchedule(ctx context.Context, _ *mcp.CallToolRequest, in SetScheduleInput) (*mcp.CallToolResult, SetScheduleOutput, error) {
	binPath := strings.TrimSpace(s.cfg.BinPath)
	if binPath == "" {
		if exe, err := os.Executable(); err == nil && strings.TrimSpace(exe) != "" {
			binPath = exe
		} else if len(os.Args) > 0 {
			binPath = os.Args[0]
		}
	}

	var msg string
	var err error
	hour := 3
	minute := 0
	if in.Hour != nil {
		hour = *in.Hour
	}
	if in.Minute != nil {
		minute = *in.Minute
	}
	if in.Enabled {
		if hour < 0 || hour > 23 || minute < 0 || minute > 59 {
			return nil, SetScheduleOutput{}, fmt.Errorf("invalid schedule time %02d:%02d", hour, minute)
		}
		msg, err = s.cfg.InstallSchedule(hour, minute, s.cfg.OKFDir, binPath)
		if err != nil {
			return nil, SetScheduleOutput{}, err
		}
	} else {
		msg, err = s.cfg.UninstallSchedule(binPath)
		if err != nil {
			return nil, SetScheduleOutput{}, err
		}
	}

	res := setup.Check(ctx, setup.Config{
		OKFDir:   s.cfg.OKFDir,
		BrainDir: s.cfg.BrainDir,
		BinPath:  binPath,
	})
	configured := res.ScheduleConfigured
	schedHour := res.ScheduleHour
	schedMinute := res.ScheduleMinute
	if in.Enabled && !configured && msg != "" {
		// Allows injectable test installers that do not write a real host plist.
		configured = true
		schedHour = hour
		schedMinute = minute
	}
	return nil, SetScheduleOutput{
		Configured:         configured,
		ScheduleConfigured: configured,
		ScheduleHour:       schedHour,
		ScheduleMinute:     schedMinute,
		Detail:             res.ScheduleStatus,
		Message:            msg,
		ScheduleStatus:     res.ScheduleStatus,
		ScheduleBackend:    res.ScheduleBackend,
		SchedulePath:       res.SchedulePath,
	}, nil
}

// CombineCardsInput configures the app_combine_cards tool.
type CombineCardsInput struct {
	RelPaths      []string `json:"rel_paths" jsonschema:"Two or more bundle-relative insight paths (e.g. [\"insights/a.md\", \"insights/b.md\"])"`
	Guidance      string   `json:"guidance,omitempty" jsonschema:"Optional user instructions for how to frame or focus the combined insight"`
	Model         string   `json:"model,omitempty" jsonschema:"Optional model override"`
	ThinkingLevel string   `json:"thinking_level,omitempty" jsonschema:"Optional thinking level override (low, medium, high)"`
}

func (s *Server) handleCombineCards(ctx context.Context, _ *mcp.CallToolRequest, in CombineCardsInput) (*mcp.CallToolResult, engine.CombineInsightsResult, error) {
	rc, _ := setup.LoadRuntimeConfig(s.cfg.OKFDir)
	model := strings.TrimSpace(in.Model)
	if model == "" {
		model = rc.DefaultModel
	}
	thinking := strings.TrimSpace(in.ThinkingLevel)
	if thinking == "" {
		thinking = rc.DefaultThinkingLevel
	}
	res, err := s.engine().CombineInsights(ctx, engine.CombineInsightsOpts{
		RelPaths:      in.RelPaths,
		Guidance:      in.Guidance,
		Model:         model,
		ThinkingLevel: thinking,
	}, nil)
	if err != nil {
		return nil, engine.CombineInsightsResult{}, err
	}
	return nil, res, nil
}

// MarkSkillPromotedInput configures app_mark_skill_promoted.
type MarkSkillPromotedInput struct {
	Slug          string `json:"slug" jsonschema:"Skill draft slug to mark as promoted"`
	InstalledPath string `json:"installed_path,omitempty" jsonschema:"Optional installed SKILL.md path"`
}

// MarkSkillPromotedOutput returns the updated promoted skill record.
type MarkSkillPromotedOutput struct {
	Draft    SkillDraft `json:"draft"`
	Promoted bool       `json:"promoted"`
}

func (s *Server) handleMarkSkillPromoted(_ context.Context, _ *mcp.CallToolRequest, in MarkSkillPromotedInput) (*mcp.CallToolResult, MarkSkillPromotedOutput, error) {
	draft, err := markSkillPromoted(s.cfg.OKFDir, in.Slug, in.InstalledPath)
	if err != nil {
		return nil, MarkSkillPromotedOutput{}, err
	}
	return nil, MarkSkillPromotedOutput{
		Draft:    draft,
		Promoted: true,
	}, nil
}
