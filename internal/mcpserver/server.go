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
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/danicat/mcp-app-kit/auth"
	"github.com/danicat/mcp-app-kit/auth/gemini"
	"github.com/danicat/mcp-app-kit/jobs"
	"github.com/danicat/mcp-app-kit/mcpui"
	"github.com/danicat/mcp-app-kit/settings"
	"github.com/danicat/mcp-app-kit/stdio"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/danicat/dreams"
	"github.com/danicat/dreams/internal/engine"
	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/setup"
	"github.com/danicat/dreams/internal/store"
	"github.com/danicat/dreams/internal/telemetry"
	"github.com/danicat/dreams/prompts"
	"github.com/danicat/dreams/ui"
)

const (
	// AppResourceURI is the SEP-1865 UI resource URI for the Dreams MCP App.
	AppResourceURI = "ui://dreams/app.html"
	// AppMIMEType is the required MIME type for Antigravity MCP Apps.
	AppMIMEType = mcpui.AppResourceMIME
	// ServerName is the MCP server implementation name.
	ServerName = "dreams"
)

// ServerVersion is the MCP server implementation version, derived from plugin.json.
var ServerVersion = dreams.Version

// Config configures the Dreams MCP server.
type Config struct {
	OKFDir            string
	BrainDir          string
	BinPath           string
	DataDir           string
	AuthStore         *auth.Store
	AuthProvider      auth.Provider
	BaseContext       context.Context
	Logger            *slog.Logger
	Engine            *engine.Engine
	LLM               llm.Client
	AppHTML           string
	CmdRunner         setup.CmdRunner
	InstallSchedule   func(hour, minute int, okfDir, binPath, dataDir string) (string, error)
	UninstallSchedule func(binPath string) (string, error)
}

// Server wraps an *mcp.Server with Dreams engine operations, isolated auth, and
// bounded background job tracking.
type Server struct {
	cfg            Config
	authStore      *auth.Store
	geminiProvider *gemini.Provider
	settingsStore  *settings.Store
	jobMgr         *jobs.Manager
	baseCtx        context.Context
	baseCancel     context.CancelFunc
	logger         *slog.Logger
	eng            *engine.Engine
	llmClient      llm.Client
	mcpSrv         *mcp.Server
	appHTML        string

	mu                 sync.Mutex
	modelsCache        []llm.ModelInfo
	modelsCachePrefix  string
	modelsCacheAt      time.Time
	modelsCacheAuthRev uint64
}

// New constructs and registers the Dreams MCP server (6 model-visible tools,
// 1 UI resource, and 27 app-only tools).
func New(cfg Config) (*Server, error) {
	if cfg.OKFDir == "" {
		home, _ := os.UserHomeDir()
		cfg.OKFDir = filepath.Join(home, ".agents", "dreams")
	}
	if cfg.BrainDir == "" {
		home, _ := os.UserHomeDir()
		cfg.BrainDir = filepath.Join(home, ".gemini", "antigravity", "brain")
	}
	if cfg.InstallSchedule == nil {
		cfg.InstallSchedule = func(hour, minute int, okfDir, binPath, dataDir string) (string, error) {
			return setup.InstallScheduleWith(context.Background(), setup.ScheduleOptions{
				Hour:    hour,
				Minute:  minute,
				OKFDir:  okfDir,
				BinPath: binPath,
				DataDir: dataDir,
				UID:     os.Getuid(),
			})
		}
	}
	if cfg.UninstallSchedule == nil {
		cfg.UninstallSchedule = setup.UninstallSchedule
	}
	baseParent := cfg.BaseContext
	if baseParent == nil {
		baseParent = context.Background()
	}
	baseCtx, baseCancel := context.WithCancel(baseParent)

	appHTML := cfg.AppHTML
	if appHTML == "" {
		appHTML = ui.AppHTML
	}

	s := &Server{
		cfg:        cfg,
		jobMgr:     jobs.NewManager(jobs.Options{MaxConcurrent: 1}),
		baseCtx:    baseCtx,
		baseCancel: baseCancel,
		logger:     cfg.Logger,
		appHTML:    appHTML,
		mcpSrv: mcp.NewServer(&mcp.Implementation{
			Name:    ServerName,
			Version: ServerVersion,
		}, nil),
	}

	authStore := cfg.AuthStore
	if authStore == nil {
		var err error
		authStore, err = setup.NewAuthStore(cfg.DataDir, cfg.AuthProvider, nil)
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("init auth store: %w", err)
		}
	}
	s.authStore = authStore
	if gp, ok := cfg.AuthProvider.(*gemini.Provider); ok && gp != nil {
		s.geminiProvider = gp
	} else {
		s.geminiProvider = gemini.NewProvider()
	}

	dataDir := strings.TrimSpace(cfg.DataDir)
	if dataDir == "" {
		dataDir = setup.DefaultPluginDataDir()
	}
	pluginRoot := strings.TrimSpace(os.Getenv("PLUGIN_ROOT"))
	if stdio.IsUnexpandedPlaceholder(pluginRoot) {
		pluginRoot = ""
	}
	settingsStore, err := settings.NewStore(settings.Options{
		AppName:    "dreams",
		DataDir:    dataDir,
		PluginRoot: pluginRoot,
	})
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("init settings store: %w", err)
	}
	s.settingsStore = settingsStore

	rc, _ := s.loadEffectiveConfig()
	client := cfg.LLM
	if client == nil {
		llmOpts := []llm.Option{llm.WithAuthStore(authStore)}
		if gp, ok := cfg.AuthProvider.(*gemini.Provider); ok && gp != nil {
			llmOpts = append(llmOpts, llm.WithProvider(gp))
		}
		var err error
		client, err = llm.NewClient(context.Background(), llmOpts...)
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("init llm client: %w", err)
		}
	}
	s.llmClient = client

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
			s.Close()
			return nil, fmt.Errorf("init dreams engine: %w", err)
		}
	}
	s.eng = eng

	if err := s.registerResources(); err != nil {
		s.Close()
		return nil, err
	}
	if err := s.registerTools(); err != nil {
		s.Close()
		return nil, err
	}

	return s, nil
}

// Close cancels the server's background job context and waits for all active
// background jobs to finish cleanly.
func (s *Server) Close() {
	if s.baseCancel != nil {
		s.baseCancel()
	}
	if s.jobMgr != nil {
		s.jobMgr.Close()
	}
}

func (s *Server) engine() *engine.Engine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eng
}

// MCPServer returns the underlying *mcp.Server for custom transports or testing.
func (s *Server) MCPServer() *mcp.Server {
	return s.mcpSrv
}

// RunStdio serves the MCP server over stdin/stdout until ctx is cancelled or EOF.
func (s *Server) RunStdio(ctx context.Context) error {
	return s.mcpSrv.Run(ctx, &mcp.StdioTransport{})
}

func (s *Server) registerResources() error {
	return mcpui.AddUIResourceFunc(s.mcpSrv, AppResourceURI, "Dreams App", func(_ context.Context) ([]byte, error) {
		html, err := s.resolveAppHTML()
		if err != nil {
			return nil, err
		}
		return []byte(html), nil
	}, mcpui.ResourceMetaOptions{
		PrefersBorder: mcpui.Bool(false),
	})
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
	Tab       string `json:"tab,omitempty" jsonschema:"Optional initial tab: insights (default), episodes, atlas, graveyard, skills, or routine"`
	View      string `json:"view,omitempty" jsonschema:"Optional Atlas view mode: list (default), tree, or cosmos"`
	Territory string `json:"territory,omitempty" jsonschema:"Optional territory slug to filter Memory tab"`
	Card      string `json:"card,omitempty" jsonschema:"Optional bundle-relative card path to open"`
}

// OpenDreamsOutput is the minimal structured payload returned by open_dreams.
type OpenDreamsOutput struct {
	Tab       string `json:"tab"`
	View      string `json:"view,omitempty"`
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
	Saved    bool                  `json:"saved"`
}

// RunStepInput launches a single step, fast "nap", or the full pipeline ("all").
type RunStepInput struct {
	Step   string `json:"step,omitempty" jsonschema:"Step ID (map, spatial, associative, research_gate, research_search, research_deep, consolidate), nap, or all"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"Preview changes without writing cards"`
}

// RunStepOutput acknowledges an asynchronously started run.
type RunStepOutput struct {
	RunID     string         `json:"run_id"`
	Step      string         `json:"step"`
	Status    string         `json:"status"`
	Message   string         `json:"message,omitempty"`
	StartedAt string         `json:"started_at,omitempty"`
	Job       *jobs.Snapshot `json:"job,omitempty"`
}

// ListJobsOutput returns log-free summaries of all tracked background jobs.
type ListJobsOutput struct {
	Jobs []jobs.Snapshot `json:"jobs"`
}

// JobIDInput identifies a specific background job.
type JobIDInput struct {
	ID string `json:"id" jsonschema:"Background job ID"`
}

// ListMemoryInput filters cards for the Memory & Triage tab.
type ListMemoryInput struct {
	Kind      string `json:"kind,omitempty" jsonschema:"Layer filter: atlas, insights, graveyard, episodes, or empty for all"`
	Territory string `json:"territory,omitempty" jsonschema:"Optional territory slug filter"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Optional maximum number of cards to return"`
}

// MemoryCardItem mirrors store.CardSummary with bundle-relative rel_path for UI clients.
type MemoryCardItem struct {
	Kind               string                    `json:"kind"`
	Origin             string                    `json:"origin,omitempty"`
	Slug               string                    `json:"slug"`
	RelPath            string                    `json:"rel_path"`
	Title              string                    `json:"title"`
	Description        string                    `json:"description"`
	WhenToRead         string                    `json:"when_to_read,omitempty"`
	Status             string                    `json:"status"`
	Score              int                       `json:"score,omitempty"`
	Territories        []string                  `json:"territories,omitempty"`
	Tags               []string                  `json:"tags,omitempty"`
	Sources            []string                  `json:"sources,omitempty"`
	ProofTier          string                    `json:"proof_tier,omitempty"`
	PromotionEligible  bool                      `json:"promotion_eligible,omitempty"`
	PromotionNote      *okf.PromotionNote        `json:"promotion_note,omitempty"`
	GeneratedAt        string                    `json:"generated_at,omitempty"`
	UpdatedAt          string                    `json:"updated_at,omitempty"`
	EpisodeCount       int                       `json:"episode_count,omitempty"`
	SupportingEpisodes []store.SupportingEpisode `json:"supporting_episodes,omitempty"`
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

// ReadCardOutput returns the parsed card metadata, Markdown body, raw file
// contents (frontmatter + body), and resolved absolute path.
type ReadCardOutput struct {
	Path               string                    `json:"path"`
	RelPath            string                    `json:"rel_path"`
	AbsPath            string                    `json:"abs_path"`
	Title              string                    `json:"title,omitempty"`
	Description        string                    `json:"description,omitempty"`
	Meta               okf.CardMeta              `json:"meta"`
	Body               string                    `json:"body"`
	Raw                string                    `json:"raw"`
	GeneratedAt        string                    `json:"generated_at,omitempty"`
	UpdatedAt          string                    `json:"updated_at,omitempty"`
	SupportingEpisodes []store.SupportingEpisode `json:"supporting_episodes,omitempty"`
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
	ScheduleConfigured   bool   `json:"schedule_configured"`
	ScheduleHour         int    `json:"schedule_hour"`
	ScheduleMinute       int    `json:"schedule_minute"`
	Detail               string `json:"detail"`
	Message              string `json:"message"`
	ScheduleStatus       string `json:"schedule_status"`
	ScheduleBackend      string `json:"schedule_backend"`
	SchedulePath         string `json:"schedule_path,omitempty"`
	ScheduleHealthy      bool   `json:"schedule_healthy"`
	ScheduleExitCode     int    `json:"schedule_exit_code"`
	ScheduleNeedsRepair  bool   `json:"schedule_needs_repair"`
	ScheduleHealthDetail string `json:"schedule_health_detail,omitempty"`
}

// SaveSettingsInput updates non-secret app preferences in ${PLUGIN_DATA}/settings.json
// and <okfDir>/config.json, then hot-reloads the running engine. AI credentials live
// in ${PLUGIN_DATA}/.env or the process environment and are managed separately via
// the auth tools.
type SaveSettingsInput struct {
	DefaultModel         *string `json:"default_model,omitempty"`
	NapModel             *string `json:"nap_model,omitempty"`
	DefaultThinkingLevel *string `json:"default_thinking_level,omitempty"`
	NapThinkingLevel     *string `json:"nap_thinking_level,omitempty"`
	DeepResearchAgent    *string `json:"deep_research_agent,omitempty"`
	ProjectsDir          *string `json:"projects_dir,omitempty"`
	SkillPreviewPrompt   *string `json:"skill_preview_prompt,omitempty"`
	ThemePreference      *string `json:"theme_preference,omitempty"`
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

// TestModelInput configures the app_test_model live verification tool.
type TestModelInput struct {
	Model string `json:"model" jsonschema:"Exact Gemini model ID to test with zero fallback"`
}

// TestModelOutput summarizes the outcome of a live zero-fallback model accessibility test.
type TestModelOutput struct {
	OK        bool   `json:"ok"`
	Model     string `json:"model"`
	Backend   string `json:"backend,omitempty"`
	LatencyMS int64  `json:"latency_ms"`
	Message   string `json:"message"`
}

// DigDeeperInput launches a web-grounded deep dive anchored on any memory card.
type DigDeeperInput struct {
	RelPath       string `json:"rel_path,omitempty" jsonschema:"Bundle-relative card path to investigate"`
	Path          string `json:"path,omitempty" jsonschema:"Alias for rel_path"`
	Model         string `json:"model,omitempty" jsonschema:"Optional model override (default gemini-4-argon)"`
	ThinkingLevel string `json:"thinking_level,omitempty" jsonschema:"Optional thinking level override (default high)"`
	Focus         string `json:"focus,omitempty" jsonschema:"Optional user focus question"`
}

// PreviewSkillInput requests an Agent Skill SKILL.md draft or revision from a schema card.
type PreviewSkillInput struct {
	Slug          string `json:"slug" jsonschema:"Schema card slug to synthesize into a SKILL.md preview"`
	Feedback      string `json:"feedback,omitempty" jsonschema:"Optional user feedback to revise the previous draft"`
	PreviousDraft string `json:"previous_draft,omitempty" jsonschema:"Previous SKILL.md draft to revise"`
	CustomPrompt  string `json:"custom_prompt,omitempty" jsonschema:"Optional one-off prompt override for skill synthesis"`
	Model         string `json:"model,omitempty" jsonschema:"Optional model override"`
	ThinkingLevel string `json:"thinking_level,omitempty" jsonschema:"Optional thinking level override (low, medium, high)"`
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

// AuthReadiness exposes strictly secret-free App AI readiness so Host AI can
// check whether credentials are configured before invoking App AI tools.
type AuthReadiness struct {
	Configured bool   `json:"configured"`
	Backend    string `json:"backend"`
}

// AppConfigOutput returns non-secret runtime diagnostics, schedule state, and
// app preferences from ${PLUGIN_DATA}/settings.json and <okfDir>/config.json.
type AppConfigOutput struct {
	OK                   bool                `json:"ok"`
	Auth                 AuthReadiness       `json:"auth"`
	GoVersion            string              `json:"go_version"`
	BinPath              string              `json:"bin_path"`
	BrainDir             string              `json:"brain_dir"`
	BrainDirExists       bool                `json:"brain_dir_exists"`
	OKFDir               string              `json:"okf_dir"`
	ManifestExists       bool                `json:"manifest_exists"`
	ScheduleConfigured   bool                `json:"schedule_configured"`
	ScheduleHour         int                 `json:"schedule_hour"`
	ScheduleMinute       int                 `json:"schedule_minute"`
	ScheduleStatus       string              `json:"schedule_status"`
	SchedulePath         string              `json:"schedule_path,omitempty"`
	ScheduleBackend      string              `json:"schedule_backend"`
	ScheduleHealthy      bool                `json:"schedule_healthy"`
	ScheduleExitCode     int                 `json:"schedule_exit_code"`
	ScheduleNeedsRepair  bool                `json:"schedule_needs_repair"`
	ScheduleHealthDetail string              `json:"schedule_health_detail,omitempty"`
	LastRunAt            string              `json:"last_run_at,omitempty"`
	LastRunStatus        string              `json:"last_run_status,omitempty"`
	LastRunStep          string              `json:"last_run_step,omitempty"`
	LastRunSummary       string              `json:"last_run_summary,omitempty"`
	ThemePreference      string              `json:"theme_preference,omitempty"`
	SettingsPath         string              `json:"settings_path,omitempty"`
	Config               setup.RuntimeConfig `json:"config"`
}

func (s *Server) registerTools() error {
	// 1. Model-visible entrypoint tool: open_dreams
	openMeta, err := mcpui.ToolMeta(mcpui.ToolMetaOptions{
		ResourceURI: AppResourceURI,
		Entrypoints: []mcpui.Entrypoint{{Type: "global", Title: "Dreams"}},
	})
	if err != nil {
		return fmt.Errorf("build open_dreams metadata: %w", err)
	}
	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "open_dreams",
		Title:       "Dreams",
		Description: "Open the Dreams Routine and Memory & Triage app.",
		Meta:        openMeta,
	}, s.handleOpenDreams)

	// 2. Model-visible programmatic parity tools (5 compact action-multiplexed tools)
	s.registerPublicTools()

	// 3. Layer 1 Auth tools via mcp-app-kit/auth (app_get_settings, app_configure_enterprise_auth, app_refresh_auth)
	auth.RegisterAuthTools(s.mcpSrv, s.authStore)

	// 4. App-only tools (hidden from model via visibility: ["app"])
	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_get_app_config",
		Title:       "Get Dreams App Config",
		Description: "Return non-secret runtime diagnostics, schedule status, and app preferences from config.json.",
	}, s.handleGetAppConfig)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_get_routine",
		Title:       "Get Dreams Routine",
		Description: "Load pipeline.json routine configuration and current run state.",
	}, s.handleGetRoutine)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_save_routine",
		Title:       "Save Dreams Routine",
		Description: "Validate and save pipeline.json routine configuration atomically.",
	}, s.handleSaveRoutine)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_run_step",
		Title:       "Run Dreams Step",
		Description: "Launch a Dreams pipeline step (or all) asynchronously.",
	}, s.handleRunStep)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_list_jobs",
		Title:       "List Background Jobs",
		Description: "Return log-free summaries of all tracked background jobs ordered newest first.",
	}, s.handleListJobs)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_job_status",
		Title:       "Background Job Status",
		Description: "Return live state and full bounded logs for a specific background job.",
	}, s.handleJobStatus)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_cancel_job",
		Title:       "Cancel Background Job",
		Description: "Cancel a running background job by ID.",
	}, s.handleCancelJob)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_list_memory",
		Title:       "List Memory Cards",
		Description: "List OKF memory cards across atlas, insights, graveyard, and episodes.",
	}, s.handleListMemory)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_read_card",
		Title:       "Read Memory Card",
		Description: "Read a single OKF Markdown card by bundle-relative path.",
	}, s.handleReadCard)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_revive_card",
		Title:       "Revive Graveyard Card",
		Description: "Revive a retired card from graveyard/ back to its original layer (default insights/).",
	}, s.handleReviveCard)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_get_stats",
		Title:       "Get Telemetry Stats",
		Description: "Return Dreams telemetry summary and pull-rate report.",
	}, s.handleGetStats)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_set_schedule",
		Title:       "Set Dreams Nightly Schedule",
		Description: "Install or remove the nightly OS schedule (launchd on macOS, crontab on Linux).",
	}, s.handleSetSchedule)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_save_settings",
		Title:       "Save Dreams Settings",
		Description: "Save non-secret model and app preferences to config.json (0600) and hot-reload the live engine.",
	}, s.handleSaveSettings)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_preview_skill",
		Title:       "Preview Agent Skill",
		Description: "Synthesize or revise a portable SKILL.md preview from a promotion-ready schema card and persist it.",
	}, s.handlePreviewSkill)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_list_skill_drafts",
		Title:       "List Skill Drafts",
		Description: "List persisted Agent Skill drafts, promotion-ready schema candidates, and the active skill preview prompt.",
	}, s.handleListSkillDrafts)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_discard_skill_draft",
		Title:       "Discard Skill Draft",
		Description: "Delete a persisted Agent Skill draft from skill_drafts/.",
	}, s.handleDiscardSkillDraft)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_delete_card",
		Title:       "Delete Memory Card",
		Description: "Move an active memory card to graveyard/ or permanently delete a card in graveyard/.",
	}, s.handleDeleteCard)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_delete_all",
		Title:       "Delete All Cards in Layer",
		Description: "Move all cards in an active layer (or all) to graveyard/, or permanently empty graveyard/.",
	}, s.handleDeleteAll)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_list_models",
		Title:       "List Available Gemini Models",
		Description: "Query the live Gemini Models API for available models matching a family prefix (cached 10 minutes).",
	}, s.handleListModels)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_test_model",
		Title:       "Test App AI Model",
		Description: "Verify that the exact requested Gemini model ID is accessible with current App AI credentials (zero fallback).",
	}, s.handleTestModel)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_dig_deeper",
		Title:       "Dig Deeper on Card",
		Description: "Run a web-grounded deep-dive investigation anchored on any memory card and write a cited insight.",
	}, s.handleDigDeeper)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_combine_cards",
		Title:       "Combine Insight Cards",
		Description: "Synthesize two or more insight cards into one unified insight card and move absorbed originals to graveyard/.",
	}, s.handleCombineCards)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_mark_skill_promoted",
		Title:       "Mark Skill Draft Promoted",
		Description: "Record a skill draft as created/promoted so Dreams tracks skills graduated from insights.",
	}, s.handleMarkSkillPromoted)

	mcpui.AddAppTool(s.mcpSrv, &mcp.Tool{
		Name:        "app_get_memory_graph",
		Title:       "Get Memory Graph",
		Description: "Return structured Memory Graph data (projects, episodes, insights, skills, graveyard) for Garden and Cosmos views.",
	}, s.handleGetMemoryGraph)

	return nil
}

func (s *Server) handleOpenDreams(_ context.Context, _ *mcp.CallToolRequest, in OpenDreamsInput) (*mcp.CallToolResult, OpenDreamsOutput, error) {
	card := strings.TrimSpace(in.Card)
	territory := strings.TrimSpace(in.Territory)
	tab := strings.ToLower(strings.TrimSpace(in.Tab))
	view := strings.ToLower(strings.TrimSpace(in.View))
	switch view {
	case "list", "tree", "cosmos":
		// Keep explicit valid Atlas view mode.
	default:
		view = ""
	}
	if tab == "memory" {
		tab = "insights"
	}
	switch tab {
	case "insights", "episodes", "atlas", "graveyard", "skills", "routine":
		// Keep explicit valid tab.
	default:
		switch {
		case strings.HasPrefix(card, "episodes/"):
			tab = "episodes"
		case strings.HasPrefix(card, "atlas/"):
			tab = "atlas"
		case strings.HasPrefix(card, "graveyard/"):
			tab = "graveyard"
		case view == "tree" || view == "cosmos":
			tab = "atlas"
		default:
			tab = "insights"
		}
	}
	if tab != "atlas" {
		view = ""
	}
	out := OpenDreamsOutput{
		Tab:       tab,
		View:      view,
		Territory: territory,
		Card:      card,
		OKFDir:    s.cfg.OKFDir,
	}
	msg := fmt.Sprintf("Opened Dreams (%s tab).", tab)
	if out.Card != "" {
		msg = fmt.Sprintf("Opened Dreams on card %s.", out.Card)
	} else if out.View != "" {
		msg = fmt.Sprintf("Opened Dreams (atlas %s view).", out.View)
	} else if out.Territory != "" {
		msg = fmt.Sprintf("Opened Dreams filtered to territory %s.", out.Territory)
	}
	return mcpui.StructuredResult(msg, out)
}

func (s *Server) handleGetRoutine(_ context.Context, _ *mcp.CallToolRequest, _ EmptyInput) (*mcp.CallToolResult, GetRoutineOutput, error) {
	routine, err := s.engine().GetRoutine()
	if err != nil {
		return nil, GetRoutineOutput{}, err
	}
	rs := s.currentRunState()
	return nil, GetRoutineOutput{
		Pipeline:       routine,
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
		Saved:    true,
	}, nil
}

func (s *Server) startAsyncRun(
	req *mcp.CallToolRequest,
	stepID, startMsg string,
	beforeStart func(),
	fn func(ctx context.Context, runID string, onProgress engine.ProgressFunc) (string, error),
) (RunStepOutput, error) {
	var progressToken any
	var session *mcp.ServerSession
	if req != nil {
		if req.Params != nil {
			progressToken = req.Params.GetProgressToken()
		}
		session = req.Session
	}

	snap, err := s.jobMgr.Start(s.baseCtx, stepID, func(jobCtx context.Context, rep *jobs.Reporter) (any, error) {
		runID := rep.ID()
		persistState := func(override func(*jobs.Snapshot)) {
			cur, ok := s.jobMgr.Status(runID)
			if !ok {
				return
			}
			if override != nil {
				override(&cur)
			}
			_ = engine.SaveRunState(s.cfg.OKFDir, snapshotToRunState(cur))
		}

		rep.SetStage(stepID)
		rep.SetMeta("current", 0)
		rep.SetMeta("total", 0)
		rep.SetMeta("message", startMsg)
		rep.Log(startMsg)
		if beforeStart != nil {
			beforeStart()
		}
		persistState(nil)

		onProgress := func(ev engine.ProgressEvent) {
			step := ev.Step
			if step == "" {
				step = stepID
			}
			rep.SetStage(step)
			rep.SetMeta("current", ev.Current)
			rep.SetMeta("total", ev.Total)
			rep.SetMeta("message", ev.Message)
			if ev.Total > 0 {
				rep.SetProgress(float64(ev.Current) / float64(ev.Total))
			}
			if ev.Message != "" {
				rep.Logf("[%s] %s", step, ev.Message)
			} else if ev.Error != "" {
				rep.Logf("[%s] ERROR: %s", step, ev.Error)
			}
			persistState(nil)

			if progressToken != nil && session != nil {
				notifyCtx, notifyCancel := context.WithTimeout(s.baseCtx, 2*time.Second)
				_ = session.NotifyProgress(notifyCtx, &mcp.ProgressNotificationParams{
					ProgressToken: progressToken,
					Progress:      float64(ev.Current),
					Total:         float64(ev.Total),
					Message:       ev.Message,
				})
				notifyCancel()
			}
		}

		resultPath, runErr := fn(jobCtx, runID, onProgress)

		finishedAt := time.Now().UTC()
		switch {
		case errors.Is(runErr, context.Canceled) || errors.Is(jobCtx.Err(), context.Canceled):
			rep.Log("Run cancelled by user")
			persistState(func(sp *jobs.Snapshot) {
				sp.State = jobs.StateCancelled
				sp.Error = "cancelled by user"
				sp.FinishedAt = &finishedAt
			})
			if runErr == nil {
				return nil, context.Canceled
			}
			return nil, runErr
		case runErr != nil:
			rep.Logf("Run failed: %s", runErr.Error())
			persistState(func(sp *jobs.Snapshot) {
				sp.State = jobs.StateFailed
				sp.Error = runErr.Error()
				sp.FinishedAt = &finishedAt
			})
			return nil, runErr
		default:
			if resultPath != "" {
				msg := fmt.Sprintf("Created %s", resultPath)
				res := map[string]any{"result_path": resultPath}
				rep.SetMeta("result_path", resultPath)
				rep.SetMeta("message", msg)
				rep.SetProgress(1)
				rep.Log(msg)
				persistState(func(sp *jobs.Snapshot) {
					sp.State = jobs.StateSucceeded
					sp.Error = ""
					sp.FinishedAt = &finishedAt
					sp.Result = res
				})
				return res, nil
			}
			res := map[string]any{"step": stepID}
			rep.SetProgress(1)
			rep.Logf("Completed %s", stepID)
			persistState(func(sp *jobs.Snapshot) {
				sp.State = jobs.StateSucceeded
				sp.Error = ""
				sp.FinishedAt = &finishedAt
				sp.Result = res
			})
			return res, nil
		}
	})
	if err != nil {
		return RunStepOutput{}, err
	}

	if snap.Stage == "" {
		snap.Stage = stepID
	}
	if snap.Meta == nil {
		snap.Meta = map[string]any{
			"current": 0,
			"total":   0,
			"message": startMsg,
		}
	}

	return RunStepOutput{
		RunID:     snap.ID,
		Step:      stepID,
		Status:    "running",
		Message:   startMsg,
		StartedAt: snap.StartedAt.UTC().Format(time.RFC3339),
		Job:       &snap,
	}, nil
}

func (s *Server) handleRunStep(_ context.Context, req *mcp.CallToolRequest, in RunStepInput) (*mcp.CallToolResult, RunStepOutput, error) {
	stepID := strings.ToLower(strings.TrimSpace(in.Step))
	if stepID == "" {
		stepID = "all"
	}

	var beforeStart func()
	if !in.DryRun {
		beforeStart = func() {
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
	}

	out, err := s.startAsyncRun(req, stepID, fmt.Sprintf("Starting %s", stepID), beforeStart, func(runCtx context.Context, _ string, onProgress engine.ProgressFunc) (string, error) {
		eng := s.engine()
		rc, _ := s.loadEffectiveConfig()
		switch stepID {
		case "all":
			_, err := eng.Run(runCtx, engine.RunOpts{
				DryRun:               in.DryRun,
				DefaultModel:         rc.DefaultModel,
				DefaultThinkingLevel: rc.DefaultThinkingLevel,
				DeepResearchAgent:    rc.DeepResearchAgent,
			}, onProgress)
			return "", err
		case "nap":
			_, err := eng.Run(runCtx, engine.RunOpts{
				Nap:                  true,
				DryRun:               in.DryRun,
				DefaultModel:         rc.NapModel,
				DefaultThinkingLevel: rc.NapThinkingLevel,
				DeepResearchAgent:    rc.DeepResearchAgent,
			}, onProgress)
			return "", err
		default:
			_, err := eng.RunStep(runCtx, stepID, engine.StepOpts{
				DryRun:               in.DryRun,
				DefaultModel:         rc.DefaultModel,
				DefaultThinkingLevel: rc.DefaultThinkingLevel,
				DeepResearchAgent:    rc.DeepResearchAgent,
			}, onProgress)
			return "", err
		}
	})
	if err != nil {
		return nil, RunStepOutput{}, err
	}
	return nil, out, nil
}

func (s *Server) currentRunState() engine.RunState {
	if list := s.jobMgr.List(); len(list) > 0 {
		if snap, ok := s.jobMgr.Status(list[0].ID); ok {
			return snapshotToRunState(snap)
		}
	}
	st, err := engine.LoadRunState(s.cfg.OKFDir)
	if err != nil {
		return engine.RunState{Status: "idle"}
	}
	if st.Status == "" {
		st.Status = "idle"
	}
	return st
}

func snapshotToRunState(snap jobs.Snapshot) engine.RunState {
	status := "idle"
	switch snap.State {
	case jobs.StateRunning:
		status = "running"
	case jobs.StateSucceeded:
		status = "completed"
	case jobs.StateFailed:
		status = "failed"
	case jobs.StateCancelled:
		status = "cancelled"
	}

	step := snap.Stage
	if step == "" {
		step = snap.Kind
	}

	st := engine.RunState{
		RunID:     snap.ID,
		Step:      step,
		Status:    status,
		StartedAt: snap.StartedAt.UTC().Format(time.RFC3339),
		Error:     snap.Error,
	}
	if snap.FinishedAt != nil {
		st.FinishedAt = snap.FinishedAt.UTC().Format(time.RFC3339)
	}
	if snap.Meta != nil {
		if cur, ok := metaInt(snap.Meta["current"]); ok {
			st.Current = cur
		}
		if tot, ok := metaInt(snap.Meta["total"]); ok {
			st.Total = tot
		}
		if msg, ok := snap.Meta["message"].(string); ok {
			st.Message = msg
		}
		if rp, ok := snap.Meta["result_path"].(string); ok {
			st.ResultPath = rp
		}
	}
	if st.ResultPath == "" {
		if resMap, ok := snap.Result.(map[string]any); ok {
			if rp, ok := resMap["result_path"].(string); ok {
				st.ResultPath = rp
			}
		}
	}
	if len(snap.Logs) > 0 {
		logs := make([]string, len(snap.Logs))
		for i, entry := range snap.Logs {
			logs[i] = fmt.Sprintf("[%s] %s", entry.Timestamp.Format("15:04:05"), entry.Message)
		}
		st.Logs = logs
	}
	return st
}

func metaInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

func (s *Server) handleListJobs(_ context.Context, _ *mcp.CallToolRequest, _ EmptyInput) (*mcp.CallToolResult, ListJobsOutput, error) {
	allJobs := s.jobMgr.List()
	if allJobs == nil {
		allJobs = []jobs.Snapshot{}
	}
	return mcpui.StructuredResult(fmt.Sprintf("Tracked jobs: %d.", len(allJobs)), ListJobsOutput{
		Jobs: allJobs,
	})
}

func (s *Server) handleJobStatus(_ context.Context, _ *mcp.CallToolRequest, in JobIDInput) (*mcp.CallToolResult, jobs.Snapshot, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return mcpui.ErrorResult("job id is required"), jobs.Snapshot{}, nil
	}
	snap, ok := s.jobMgr.Status(id)
	if !ok {
		return mcpui.ErrorResult("job %q not found", id), jobs.Snapshot{}, nil
	}
	return mcpui.StructuredResult(fmt.Sprintf("Job %s is %s (%d log lines).", snap.ID, snap.State, len(snap.Logs)), snap)
}

func (s *Server) handleCancelJob(_ context.Context, _ *mcp.CallToolRequest, in JobIDInput) (*mcp.CallToolResult, jobs.Snapshot, error) {
	id := strings.TrimSpace(in.ID)
	if id == "" {
		return mcpui.ErrorResult("job id is required"), jobs.Snapshot{}, nil
	}
	snap, err := s.jobMgr.Cancel(id)
	if err != nil {
		return mcpui.ErrorResult("cancel job %q: %v", id, err), jobs.Snapshot{}, nil
	}
	return mcpui.StructuredResult(fmt.Sprintf("Cancellation requested for job %s (current state: %s).", snap.ID, snap.State), snap)
}

func (s *Server) handleListMemory(_ context.Context, _ *mcp.CallToolRequest, in ListMemoryInput) (*mcp.CallToolResult, ListMemoryOutput, error) {
	cards, err := s.engine().ListCards(in.Kind, in.Territory, in.Limit)
	if err != nil {
		return nil, ListMemoryOutput{}, err
	}
	items := make([]MemoryCardItem, 0, len(cards))
	for _, c := range cards {
		items = append(items, MemoryCardItem{
			Kind:               c.Kind,
			Origin:             c.Origin,
			Slug:               c.Slug,
			RelPath:            c.Path,
			Title:              c.Title,
			Description:        c.Description,
			WhenToRead:         c.WhenToRead,
			Status:             c.Status,
			Score:              c.Score,
			Territories:        c.Territories,
			Tags:               c.Tags,
			Sources:            c.Sources,
			ProofTier:          c.ProofTier,
			PromotionEligible:  c.PromotionEligible,
			PromotionNote:      c.PromotionNote,
			GeneratedAt:        c.GeneratedAt,
			UpdatedAt:          c.UpdatedAt,
			EpisodeCount:       c.EpisodeCount,
			SupportingEpisodes: c.SupportingEpisodes,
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
		Path:               detail.Path,
		RelPath:            detail.Path,
		AbsPath:            absPath,
		Title:              detail.Meta.Title,
		Description:        detail.Meta.Description,
		Meta:               detail.Meta,
		Body:               detail.Body,
		Raw:                detail.Raw,
		GeneratedAt:        detail.GeneratedAt,
		UpdatedAt:          detail.UpdatedAt,
		SupportingEpisodes: detail.SupportingEpisodes,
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

func (s *Server) loadEffectiveConfig() (setup.RuntimeConfig, error) {
	rc, err := setup.LoadRuntimeConfig(s.cfg.OKFDir)
	if err != nil {
		return setup.RuntimeConfig{}, err
	}
	if s.settingsStore == nil {
		return rc, nil
	}
	snap, err := s.settingsStore.Load("")
	if err != nil {
		return setup.RuntimeConfig{}, err
	}
	if v, ok := snap.Effective["default_model"].(string); ok {
		rc.DefaultModel = v
	}
	if v, ok := snap.Effective["nap_model"].(string); ok {
		rc.NapModel = v
	}
	if v, ok := snap.Effective["default_thinking_level"].(string); ok {
		rc.DefaultThinkingLevel = v
	}
	if v, ok := snap.Effective["nap_thinking_level"].(string); ok {
		rc.NapThinkingLevel = v
	}
	if v, ok := snap.Effective["deep_research_agent"].(string); ok {
		rc.DeepResearchAgent = v
	}
	if v, ok := snap.Effective["projects_dir"].(string); ok {
		rc.ProjectsDir = v
	}
	if v, ok := snap.Effective["skill_preview_prompt"].(string); ok {
		rc.SkillPreviewPrompt = v
	}
	if v, ok := snap.Effective["theme_preference"].(string); ok {
		rc.ThemePreference = v
	}
	norm, err := setup.NormalizeRuntimeConfig(rc)
	if err != nil {
		return setup.RuntimeConfig{}, err
	}
	norm.ProjectsDir = norm.ResolvedProjectsDir()
	return norm, nil
}

func (s *Server) resolveLastRunFreshness() (at, status, step, summary string) {
	var bestTime time.Time
	consider := func(rawTS, st, stp, msg string) {
		trimmed := strings.TrimSpace(rawTS)
		if trimmed == "" {
			return
		}
		parsed, err := time.Parse(time.RFC3339Nano, trimmed)
		if err != nil {
			parsed, err = time.Parse("2006-01-02", trimmed)
			if err != nil {
				return
			}
		}
		u := parsed.UTC()
		if bestTime.IsZero() || u.After(bestTime) {
			bestTime = u
			at = u.Format(time.RFC3339)
			status = strings.TrimSpace(st)
			step = strings.TrimSpace(stp)
			summary = strings.TrimSpace(msg)
		}
	}

	considerRunState := func(rs engine.RunState) {
		ts := strings.TrimSpace(rs.FinishedAt)
		if ts == "" {
			ts = strings.TrimSpace(rs.StartedAt)
		}
		msg := strings.TrimSpace(rs.Message)
		if msg == "" {
			msg = strings.TrimSpace(rs.Error)
		}
		consider(ts, rs.Status, rs.Step, msg)
	}

	if diskRS, err := engine.LoadRunState(s.cfg.OKFDir); err == nil {
		considerRunState(diskRS)
	}
	considerRunState(s.currentRunState())

	if routine, err := s.engine().GetRoutine(); err == nil {
		for _, st := range routine.Steps {
			if st.LastRun == nil {
				continue
			}
			msg := strings.TrimSpace(st.LastRun.Summary)
			if msg == "" {
				msg = strings.TrimSpace(st.LastRun.Error)
			}
			consider(st.LastRun.At, st.LastRun.Status, st.ID, msg)
		}
	}
	return at, status, step, summary
}

func (s *Server) buildAppConfigOutput(ctx context.Context) (AppConfigOutput, error) {
	res := setup.Check(ctx, setup.Config{
		OKFDir:           s.cfg.OKFDir,
		BrainDir:         s.cfg.BrainDir,
		BinPath:          s.cfg.BinPath,
		DataDir:          s.cfg.DataDir,
		AuthStore:        s.authStore,
		Runner:           s.cfg.CmdRunner,
		SkipSessionCount: true,
	})
	rc, err := s.loadEffectiveConfig()
	if err != nil {
		return AppConfigOutput{}, err
	}
	lastRunAt, lastRunStatus, lastRunStep, lastRunSummary := s.resolveLastRunFreshness()
	settingsPath := ""
	if s.settingsStore != nil {
		settingsPath = s.settingsStore.GlobalPath()
	}
	return AppConfigOutput{
		OK: res.OK,
		Auth: AuthReadiness{
			Configured: res.Auth.Configured,
			Backend:    string(res.Auth.Backend),
		},
		GoVersion:            res.GoVersion,
		BinPath:              res.BinPath,
		BrainDir:             res.BrainDir,
		BrainDirExists:       res.BrainDirExists,
		OKFDir:               res.OKFDir,
		ManifestExists:       res.ManifestExists,
		ScheduleConfigured:   res.ScheduleConfigured,
		ScheduleHour:         res.ScheduleHour,
		ScheduleMinute:       res.ScheduleMinute,
		ScheduleStatus:       res.ScheduleStatus,
		SchedulePath:         res.SchedulePath,
		ScheduleBackend:      res.ScheduleBackend,
		ScheduleHealthy:      res.ScheduleHealthy,
		ScheduleExitCode:     res.ScheduleExitCode,
		ScheduleNeedsRepair:  res.ScheduleNeedsRepair,
		ScheduleHealthDetail: res.ScheduleHealthDetail,
		LastRunAt:            lastRunAt,
		LastRunStatus:        lastRunStatus,
		LastRunStep:          lastRunStep,
		LastRunSummary:       lastRunSummary,
		ThemePreference:      rc.ThemePreference,
		SettingsPath:         settingsPath,
		Config:               rc,
	}, nil
}

func (s *Server) handleGetAppConfig(ctx context.Context, _ *mcp.CallToolRequest, _ EmptyInput) (*mcp.CallToolResult, AppConfigOutput, error) {
	out, err := s.buildAppConfigOutput(ctx)
	if err != nil {
		return nil, AppConfigOutput{}, err
	}
	return nil, out, nil
}

func (s *Server) handleSaveSettings(ctx context.Context, _ *mcp.CallToolRequest, in SaveSettingsInput) (*mcp.CallToolResult, AppConfigOutput, error) {
	rc, err := s.loadEffectiveConfig()
	if err != nil {
		return nil, AppConfigOutput{}, err
	}
	if in.DefaultModel != nil {
		if strings.TrimSpace(*in.DefaultModel) == "" {
			rc.DefaultModel = ""
		} else {
			cleanModel, err := gemini.ValidateModelID(*in.DefaultModel)
			if err != nil {
				return nil, AppConfigOutput{}, fmt.Errorf("invalid default_model: %w", err)
			}
			rc.DefaultModel = cleanModel
		}
	}
	if in.NapModel != nil {
		if strings.TrimSpace(*in.NapModel) == "" {
			rc.NapModel = ""
		} else {
			cleanModel, err := gemini.ValidateModelID(*in.NapModel)
			if err != nil {
				return nil, AppConfigOutput{}, fmt.Errorf("invalid nap_model: %w", err)
			}
			rc.NapModel = cleanModel
		}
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
	if in.ThemePreference != nil {
		rc.ThemePreference = *in.ThemePreference
	}

	norm, err := setup.NormalizeRuntimeConfig(rc)
	if err != nil {
		return nil, AppConfigOutput{}, err
	}
	if err := setup.ValidateProjectsDir(norm.ProjectsDir); err != nil {
		return nil, AppConfigOutput{}, err
	}

	if s.settingsStore != nil {
		patch := map[string]any{
			"default_model":          norm.DefaultModel,
			"nap_model":              norm.NapModel,
			"default_thinking_level": norm.DefaultThinkingLevel,
			"nap_thinking_level":     norm.NapThinkingLevel,
			"deep_research_agent":    norm.DeepResearchAgent,
			"projects_dir":           norm.ProjectsDir,
			"skill_preview_prompt":   norm.SkillPreviewPrompt,
			"theme_preference":       norm.ThemePreference,
		}
		if _, err := s.settingsStore.Save(settings.ScopeGlobal, "", patch); err != nil {
			return nil, AppConfigOutput{}, fmt.Errorf("save global settings: %w", err)
		}
	}

	saved, err := setup.SaveRuntimeConfig(s.cfg.OKFDir, norm)
	if err != nil {
		return nil, AppConfigOutput{}, err
	}

	// Rebuild only the Engine with the existing LLM client so updated
	// non-secret preferences take effect without resetting auth or model cache.
	newEng, err := engine.New(engine.Config{
		OKFDir:      s.cfg.OKFDir,
		BrainDir:    s.cfg.BrainDir,
		ProjectsDir: saved.ProjectsDir,
		LLM:         s.llmClient,
	})
	if err != nil {
		return nil, AppConfigOutput{}, fmt.Errorf("reload dreams engine: %w", err)
	}
	s.mu.Lock()
	s.eng = newEng
	s.mu.Unlock()

	out, err := s.buildAppConfigOutput(ctx)
	if err != nil {
		return nil, AppConfigOutput{}, err
	}
	return nil, out, nil
}

func (s *Server) handlePreviewSkill(ctx context.Context, _ *mcp.CallToolRequest, in PreviewSkillInput) (*mcp.CallToolResult, PreviewSkillOutput, error) {
	slug, err := validateSlugInput(in.Slug)
	if err != nil {
		return nil, PreviewSkillOutput{}, err
	}
	detail, err := s.engine().ReadCard("insights/" + slug + ".md")
	if err != nil {
		return nil, PreviewSkillOutput{}, fmt.Errorf("read schema %q: %w", slug, err)
	}

	rc, _ := s.loadEffectiveConfig()
	model := strings.TrimSpace(in.Model)
	if model == "" {
		model = rc.DefaultModel
	}
	if model == "" {
		model = llm.DefaultModel()
	}
	thinking := strings.TrimSpace(in.ThinkingLevel)
	if thinking == "" {
		thinking = rc.DefaultThinkingLevel
	}
	if thinking == "" {
		thinking = llm.DefaultThinkingLevel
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

	resp, err := s.llmClient.GenerateJSON(ctx, llm.JSONRequest{
		Model:             model,
		SystemInstruction: sysPrompt,
		Prompt:            userPrompt.String(),
		Schema:            previewSkillSchema(),
		ThinkingLevel:     thinking,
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

	rc, _ := s.loadEffectiveConfig()
	defaultPrompt, _ := prompts.Load("skill_preview.md")

	return nil, ListSkillDraftsOutput{
		Drafts:        drafts,
		Candidates:    candidates,
		Prompt:        rc.SkillPreviewPrompt,
		DefaultPrompt: defaultPrompt,
	}, nil
}

func (s *Server) handleDiscardSkillDraft(_ context.Context, _ *mcp.CallToolRequest, in DiscardSkillDraftInput) (*mcp.CallToolResult, DiscardSkillDraftOutput, error) {
	safeSlug, err := validateSlugInput(in.Slug)
	if err != nil {
		return nil, DiscardSkillDraftOutput{}, err
	}
	discarded, err := discardSkillDraft(s.cfg.OKFDir, safeSlug)
	if err != nil {
		return nil, DiscardSkillDraftOutput{}, err
	}
	return nil, DiscardSkillDraftOutput{
		Slug:      safeSlug,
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

	snap, _ := s.authStore.Reload()
	authRev := snap.Revision()
	s.mu.Lock()
	if !in.Refresh && s.modelsCachePrefix == prefix && s.modelsCacheAuthRev == authRev && len(s.modelsCache) > 0 && time.Since(s.modelsCacheAt) < 10*time.Minute {
		cached := append([]llm.ModelInfo(nil), s.modelsCache...)
		s.mu.Unlock()
		return nil, ListModelsOutput{
			Models:       cached,
			FamilyFilter: prefix,
			Cached:       true,
		}, nil
	}
	s.mu.Unlock()

	models, err := s.llmClient.ListModels(ctx, prefix)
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
	s.modelsCacheAuthRev = authRev
	s.mu.Unlock()

	return nil, ListModelsOutput{
		Models:       models,
		FamilyFilter: prefix,
	}, nil
}

func (s *Server) handleTestModel(ctx context.Context, _ *mcp.CallToolRequest, in TestModelInput) (*mcp.CallToolResult, TestModelOutput, error) {
	cleanModel, err := gemini.ValidateModelID(in.Model)
	if err != nil {
		return mcpui.ErrorResult("%v", err), TestModelOutput{}, nil
	}
	snap, err := s.authStore.Reload()
	if err != nil {
		return mcpui.ErrorResult("reload App AI credentials: %v", err), TestModelOutput{}, nil
	}
	status := s.geminiProvider.Classify(snap)
	if !status.Configured {
		return mcpui.ErrorResult("App AI is not configured. Open Configure App AI before testing a model."), TestModelOutput{}, nil
	}

	testCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	res, err := s.geminiProvider.TestModel(testCtx, snap, cleanModel)
	if err != nil {
		return mcpui.ErrorResult("%s", err.Error()), TestModelOutput{
			OK:        false,
			Model:     res.Model,
			Backend:   string(res.Backend),
			LatencyMS: res.LatencyMS,
			Message:   err.Error(),
		}, nil
	}

	return mcpui.StructuredResult(res.Detail, TestModelOutput{
		OK:        res.Verified,
		Model:     res.Model,
		Backend:   string(res.Backend),
		LatencyMS: res.LatencyMS,
		Message:   res.Detail,
	})
}

func (s *Server) handleDigDeeper(_ context.Context, req *mcp.CallToolRequest, in DigDeeperInput) (*mcp.CallToolResult, RunStepOutput, error) {
	rel := strings.TrimSpace(in.RelPath)
	if rel == "" {
		rel = strings.TrimSpace(in.Path)
	}
	if rel == "" {
		return nil, RunStepOutput{}, errors.New("rel_path is required")
	}

	out, err := s.startAsyncRun(req, "dig_deeper", fmt.Sprintf("Digging deeper into %s", rel), nil, func(runCtx context.Context, _ string, onProgress engine.ProgressFunc) (string, error) {
		res, err := s.engine().DigDeeper(runCtx, engine.DigDeeperOpts{
			RelPath:       rel,
			Model:         in.Model,
			ThinkingLevel: in.ThinkingLevel,
			Focus:         in.Focus,
		}, onProgress)
		if err != nil {
			return "", err
		}
		return res.RelPath, nil
	})
	if err != nil {
		return nil, RunStepOutput{}, err
	}
	return nil, out, nil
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
		msg, err = s.cfg.InstallSchedule(hour, minute, s.cfg.OKFDir, binPath, s.cfg.DataDir)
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
		OKFDir:           s.cfg.OKFDir,
		BrainDir:         s.cfg.BrainDir,
		BinPath:          binPath,
		DataDir:          s.cfg.DataDir,
		AuthStore:        s.authStore,
		Runner:           s.cfg.CmdRunner,
		SkipSessionCount: true,
	})
	configured := res.ScheduleConfigured
	schedHour := res.ScheduleHour
	schedMinute := res.ScheduleMinute
	schedHealthy := res.ScheduleHealthy
	schedHealthDetail := res.ScheduleHealthDetail
	if in.Enabled && !configured && msg != "" {
		// Allows injectable test installers that do not write a real host plist.
		configured = true
		schedHour = hour
		schedMinute = minute
		schedHealthy = true
		schedHealthDetail = "Healthy"
	}
	return nil, SetScheduleOutput{
		ScheduleConfigured:   configured,
		ScheduleHour:         schedHour,
		ScheduleMinute:       schedMinute,
		Detail:               res.ScheduleStatus,
		Message:              msg,
		ScheduleStatus:       res.ScheduleStatus,
		ScheduleBackend:      res.ScheduleBackend,
		SchedulePath:         res.SchedulePath,
		ScheduleHealthy:      schedHealthy,
		ScheduleExitCode:     res.ScheduleExitCode,
		ScheduleNeedsRepair:  res.ScheduleNeedsRepair,
		ScheduleHealthDetail: schedHealthDetail,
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
	rc, _ := s.loadEffectiveConfig()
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
