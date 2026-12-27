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

package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/danicat/mcp-app-kit/jobs"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/danicat/dreams/internal/engine"
	"github.com/danicat/dreams/internal/hook"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/store"
)

// ---- Model-visible action-multiplexed tool types ----

// DreamsMemoryInput configures the model-visible dreams_memory tool.
type DreamsMemoryInput struct {
	Action    string `json:"action" jsonschema:"Action: list, read, search, refresh, graph, stats, revive, delete, or delete_all"`
	Kind      string `json:"kind,omitempty" jsonschema:"Layer filter for list or delete_all: atlas, insights, episodes, graveyard, or all"`
	RelPath   string `json:"rel_path,omitempty" jsonschema:"Bundle-relative card path for read or delete (e.g. insights/my-card.md)"`
	Path      string `json:"path,omitempty" jsonschema:"Alias for rel_path"`
	Slug      string `json:"slug,omitempty" jsonschema:"Graveyard card slug for revive"`
	Query     string `json:"query,omitempty" jsonschema:"Keyword search query for search"`
	Territory string `json:"territory,omitempty" jsonschema:"Optional project territory slug filter for list, search, or refresh"`
	Since     string `json:"since,omitempty" jsonschema:"Optional RFC3339 manifest watermark timestamp for refresh (e.g. 2026-12-26T03:00:00Z)"`
	Workspace string `json:"workspace,omitempty" jsonschema:"Optional workspace directory path to scope refresh cards"`
	ShowAll   bool   `json:"show_all,omitempty" jsonschema:"Return the full root memory index for search"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Optional maximum number of cards to return for list"`
	Days      int    `json:"days,omitempty" jsonschema:"Trailing window in days for stats (0 = all history)"`
	Harvest   *bool  `json:"harvest,omitempty" jsonschema:"Whether stats should harvest new transcript telemetry first (default true)"`
	Confirm   bool   `json:"confirm,omitempty" jsonschema:"Required true for permanent delete of graveyard/* cards and for delete_all"`
}

// DreamsMemoryOutput holds the structured result for dreams_memory actions.
type DreamsMemoryOutput struct {
	Action    string              `json:"action"`
	List      *ListMemoryOutput   `json:"list,omitempty"`
	Card      *ReadCardOutput     `json:"card,omitempty"`
	Search    *store.RecallResult `json:"search,omitempty"`
	Refresh   *hook.RefreshResult `json:"refresh,omitempty"`
	Graph     *MemoryGraphData    `json:"graph,omitempty"`
	Stats     *GetStatsOutput     `json:"stats,omitempty"`
	Revive    *ReviveCardOutput   `json:"revive,omitempty"`
	Delete    *DeleteCardOutput   `json:"delete,omitempty"`
	DeleteAll *DeleteAllOutput    `json:"delete_all,omitempty"`
}

// DreamsResearchInput configures the model-visible dreams_research tool.
type DreamsResearchInput struct {
	Action        string   `json:"action" jsonschema:"Action: dig_deeper or combine"`
	RelPath       string   `json:"rel_path,omitempty" jsonschema:"Bundle-relative card path to investigate for dig_deeper"`
	Path          string   `json:"path,omitempty" jsonschema:"Alias for rel_path"`
	Focus         string   `json:"focus,omitempty" jsonschema:"Optional focus question for dig_deeper"`
	RelPaths      []string `json:"rel_paths,omitempty" jsonschema:"Two or more insight paths to synthesize for combine"`
	Guidance      string   `json:"guidance,omitempty" jsonschema:"Optional framing instructions for combine"`
	Model         string   `json:"model,omitempty" jsonschema:"Optional Gemini model override"`
	ThinkingLevel string   `json:"thinking_level,omitempty" jsonschema:"Optional thinking level override (low, medium, high)"`
}

// DreamsResearchOutput holds the structured result for dreams_research actions.
type DreamsResearchOutput struct {
	Action    string                        `json:"action"`
	DigDeeper *RunStepOutput                `json:"dig_deeper,omitempty"`
	Combine   *engine.CombineInsightsResult `json:"combine,omitempty"`
}

// DreamsRoutineInput configures the model-visible dreams_routine tool.
type DreamsRoutineInput struct {
	Action   string                 `json:"action" jsonschema:"Action: get, save, run, jobs, job_status, or cancel"`
	Pipeline *engine.PipelineConfig `json:"pipeline,omitempty" jsonschema:"Full pipeline configuration for save"`
	Routine  *engine.PipelineConfig `json:"routine,omitempty" jsonschema:"Alias for pipeline"`
	Version  int                    `json:"version,omitempty" jsonschema:"Optional flat pipeline version for save"`
	Steps    []engine.StepConfig    `json:"steps,omitempty" jsonschema:"Optional flat pipeline steps for save"`
	Step     string                 `json:"step,omitempty" jsonschema:"Step to run: all (default), nap, map, spatial, associative, research_gate, research_search, research_deep, or consolidate"`
	DryRun   bool                   `json:"dry_run,omitempty" jsonschema:"Preview changes without writing cards for run"`
	JobID    string                 `json:"job_id,omitempty" jsonschema:"Background job ID for job_status or cancel"`
	ID       string                 `json:"id,omitempty" jsonschema:"Alias for job_id"`
}

// DreamsRoutineOutput holds the structured result for dreams_routine actions.
type DreamsRoutineOutput struct {
	Action  string             `json:"action"`
	Routine *GetRoutineOutput  `json:"routine,omitempty"`
	Saved   *SaveRoutineOutput `json:"saved,omitempty"`
	Run     *RunStepOutput     `json:"run,omitempty"`
	Jobs    *ListJobsOutput    `json:"jobs,omitempty"`
	Job     *jobs.Snapshot     `json:"job,omitempty"`
}

// DreamsConfigInput configures the model-visible dreams_config tool.
// Strictly non-secret: never reads, returns, or writes .env credentials.
type DreamsConfigInput struct {
	Action               string  `json:"action" jsonschema:"Action: get, save, set_schedule, list_models, or test_model"`
	DefaultModel         *string `json:"default_model,omitempty" jsonschema:"Default consolidation model ID for save"`
	NapModel             *string `json:"nap_model,omitempty" jsonschema:"Fast nap model ID for save"`
	DefaultThinkingLevel *string `json:"default_thinking_level,omitempty" jsonschema:"Default thinking level (low, medium, high) for save"`
	NapThinkingLevel     *string `json:"nap_thinking_level,omitempty" jsonschema:"Nap thinking level (low, medium, high) for save"`
	DeepResearchAgent    *string `json:"deep_research_agent,omitempty" jsonschema:"Deep Research agent ID for save"`
	ProjectsDir          *string `json:"projects_dir,omitempty" jsonschema:"Root projects directory for Atlas Memory Tree"`
	ThemePreference      *string `json:"theme_preference,omitempty" jsonschema:"UI theme preference: system, light, or dark"`
	ScheduleEnabled      *bool   `json:"schedule_enabled,omitempty" jsonschema:"Enable or disable the nightly schedule for set_schedule"`
	Enabled              *bool   `json:"enabled,omitempty" jsonschema:"Alias for schedule_enabled"`
	ScheduleTime         string  `json:"schedule_time,omitempty" jsonschema:"Optional 24h HH:MM schedule time for set_schedule (e.g. 03:30)"`
	Hour                 *int    `json:"hour,omitempty" jsonschema:"Optional schedule hour (0-23) for set_schedule"`
	Minute               *int    `json:"minute,omitempty" jsonschema:"Optional schedule minute (0-59) for set_schedule"`
	FamilyPrefix         string  `json:"family_prefix,omitempty" jsonschema:"Optional model ID prefix filter for list_models (empty returns all live models unfiltered)"`
	Refresh              bool    `json:"refresh,omitempty" jsonschema:"Bypass the 10-minute model list cache for list_models"`
	Model                string  `json:"model,omitempty" jsonschema:"Exact Gemini model ID to probe with zero fallback for test_model"`
}

// DreamsConfigOutput holds the structured result for dreams_config actions.
type DreamsConfigOutput struct {
	Action    string             `json:"action"`
	Config    *AppConfigOutput   `json:"config,omitempty"`
	Schedule  *SetScheduleOutput `json:"schedule,omitempty"`
	Models    *ListModelsOutput  `json:"models,omitempty"`
	TestModel *TestModelOutput   `json:"test_model,omitempty"`
}

func (s *Server) registerPublicTools() {
	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "dreams_memory",
		Title:       "Dreams Memory",
		Description: "Browse, read, search, refresh deltas since a watermark, graph, view telemetry stats, revive, or delete Dreams memory cards across atlas, insights, episodes, and graveyard. Requires confirm: true for permanent graveyard deletes and delete_all.",
	}, s.handleDreamsMemory)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "dreams_research",
		Title:       "Dreams Research & Curation",
		Description: "Run grounded web research (dig_deeper) on any memory card or combine two or more insights into one unified insight (archiving originals to graveyard).",
	}, s.handleDreamsResearch)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "dreams_routine",
		Title:       "Dreams Routine & Jobs",
		Description: "Inspect or save the Dreams consolidation pipeline, start full/nap/single-step runs synced with the open Dreams UI, and inspect or cancel background jobs.",
	}, s.handleDreamsRoutine)

	mcp.AddTool(s.mcpSrv, &mcp.Tool{
		Name:        "dreams_config",
		Title:       "Dreams Config & Schedule",
		Description: "Read or update non-secret Dreams preferences and secret-free App AI readiness, manage the nightly OS schedule, list Gemini models, or run a zero-fallback model probe. Never exposes or modifies .env secrets.",
	}, s.handleDreamsConfig)
}

func (s *Server) requireAppAIForPublicTool() error {
	if s.cfg.LLM != nil || s.authStore == nil {
		return nil
	}
	if _, err := s.authStore.Reload(); err != nil {
		return fmt.Errorf("reload App AI credentials: %w", err)
	}
	if !s.authStore.Settings().Auth.Configured {
		return errors.New("App AI is not configured. Call open_dreams and open Settings -> Configure App AI to connect Gemini Developer API or Gemini Enterprise.")
	}
	return nil
}

func (s *Server) handleDreamsMemory(ctx context.Context, req *mcp.CallToolRequest, in DreamsMemoryInput) (*mcp.CallToolResult, DreamsMemoryOutput, error) {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "list":
		_, out, err := s.handleListMemory(ctx, req, ListMemoryInput{
			Kind:      in.Kind,
			Territory: in.Territory,
			Limit:     in.Limit,
		})
		if err != nil {
			return nil, DreamsMemoryOutput{}, err
		}
		return nil, DreamsMemoryOutput{Action: action, List: &out}, nil

	case "read":
		_, out, err := s.handleReadCard(ctx, req, ReadCardInput{
			Path:    in.Path,
			RelPath: in.RelPath,
		})
		if err != nil {
			return nil, DreamsMemoryOutput{}, err
		}
		return nil, DreamsMemoryOutput{Action: action, Card: &out}, nil

	case "search":
		q := strings.TrimSpace(in.Query)
		terr := okf.CanonicalizeTerritory(in.Territory)
		if q == "" && terr == "" && !in.ShowAll {
			return nil, DreamsMemoryOutput{}, errors.New("search requires query, territory, or show_all: true")
		}
		res, err := store.Recall(s.cfg.OKFDir, q, terr, in.ShowAll)
		if err != nil {
			return nil, DreamsMemoryOutput{}, err
		}
		return nil, DreamsMemoryOutput{Action: action, Search: &res}, nil

	case "refresh":
		var workspaceRoots []string
		if ws := strings.TrimSpace(in.Workspace); ws != "" {
			workspaceRoots = []string{ws}
		}
		res, err := hook.ComputeRefreshDelta(s.cfg.OKFDir, in.Since, in.Territory, workspaceRoots)
		if err != nil {
			return nil, DreamsMemoryOutput{}, err
		}
		return nil, DreamsMemoryOutput{Action: action, Refresh: &res}, nil

	case "graph":
		_, out, err := s.handleGetMemoryGraph(ctx, req, EmptyInput{})
		if err != nil {
			return nil, DreamsMemoryOutput{}, err
		}
		return nil, DreamsMemoryOutput{Action: action, Graph: &out}, nil

	case "stats":
		_, out, err := s.handleGetStats(ctx, req, GetStatsInput{
			Days:    in.Days,
			Harvest: in.Harvest,
		})
		if err != nil {
			return nil, DreamsMemoryOutput{}, err
		}
		return nil, DreamsMemoryOutput{Action: action, Stats: &out}, nil

	case "revive":
		_, out, err := s.handleReviveCard(ctx, req, ReviveCardInput{Slug: in.Slug})
		if err != nil {
			return nil, DreamsMemoryOutput{}, err
		}
		return nil, DreamsMemoryOutput{Action: action, Revive: &out}, nil

	case "delete":
		rel := strings.TrimSpace(in.RelPath)
		if rel == "" {
			rel = strings.TrimSpace(in.Path)
		}
		if rel == "" {
			return nil, DreamsMemoryOutput{}, errors.New("rel_path is required (e.g. insights/<slug>.md or graveyard/<slug>.md)")
		}
		cleanRel := strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "./")
		if strings.HasPrefix(cleanRel, "graveyard/") && !in.Confirm {
			return nil, DreamsMemoryOutput{}, fmt.Errorf("permanently deleting graveyard card %q cannot be undone; re-run with confirm: true", rel)
		}
		_, out, err := s.handleDeleteCard(ctx, req, DeleteCardInput{RelPath: rel})
		if err != nil {
			return nil, DreamsMemoryOutput{}, err
		}
		return nil, DreamsMemoryOutput{Action: action, Delete: &out}, nil

	case "delete_all":
		kind := strings.TrimSpace(in.Kind)
		if kind == "" {
			return nil, DreamsMemoryOutput{}, errors.New("kind is required for delete_all (atlas, insights, episodes, all, or graveyard)")
		}
		if !in.Confirm {
			return nil, DreamsMemoryOutput{}, fmt.Errorf("bulk delete_all for %q requires confirm: true", kind)
		}
		_, out, err := s.handleDeleteAll(ctx, req, DeleteAllInput{Kind: kind})
		if err != nil {
			return nil, DreamsMemoryOutput{}, err
		}
		return nil, DreamsMemoryOutput{Action: action, DeleteAll: &out}, nil

	default:
		return nil, DreamsMemoryOutput{}, fmt.Errorf("unsupported dreams_memory action %q; expected one of: list, read, search, refresh, graph, stats, revive, delete, delete_all", in.Action)
	}
}

func (s *Server) handleDreamsResearch(ctx context.Context, req *mcp.CallToolRequest, in DreamsResearchInput) (*mcp.CallToolResult, DreamsResearchOutput, error) {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "dig_deeper":
		if err := s.requireAppAIForPublicTool(); err != nil {
			return nil, DreamsResearchOutput{}, err
		}
		_, out, err := s.handleDigDeeper(ctx, req, DigDeeperInput{
			RelPath:       in.RelPath,
			Path:          in.Path,
			Model:         in.Model,
			ThinkingLevel: in.ThinkingLevel,
			Focus:         in.Focus,
		})
		if err != nil {
			return nil, DreamsResearchOutput{}, err
		}
		return nil, DreamsResearchOutput{Action: action, DigDeeper: &out}, nil

	case "combine":
		if err := s.requireAppAIForPublicTool(); err != nil {
			return nil, DreamsResearchOutput{}, err
		}
		_, out, err := s.handleCombineCards(ctx, req, CombineCardsInput{
			RelPaths:      in.RelPaths,
			Guidance:      in.Guidance,
			Model:         in.Model,
			ThinkingLevel: in.ThinkingLevel,
		})
		if err != nil {
			return nil, DreamsResearchOutput{}, err
		}
		return nil, DreamsResearchOutput{Action: action, Combine: &out}, nil

	default:
		return nil, DreamsResearchOutput{}, fmt.Errorf("unsupported dreams_research action %q; expected dig_deeper or combine", in.Action)
	}
}

func (s *Server) handleDreamsRoutine(ctx context.Context, req *mcp.CallToolRequest, in DreamsRoutineInput) (*mcp.CallToolResult, DreamsRoutineOutput, error) {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "get":
		_, out, err := s.handleGetRoutine(ctx, req, EmptyInput{})
		if err != nil {
			return nil, DreamsRoutineOutput{}, err
		}
		return nil, DreamsRoutineOutput{Action: action, Routine: &out}, nil

	case "save":
		_, out, err := s.handleSaveRoutine(ctx, req, SaveRoutineInput{
			Pipeline: in.Pipeline,
			Routine:  in.Routine,
			Version:  in.Version,
			Steps:    in.Steps,
		})
		if err != nil {
			return nil, DreamsRoutineOutput{}, err
		}
		return nil, DreamsRoutineOutput{Action: action, Saved: &out}, nil

	case "run":
		if !in.DryRun {
			if err := s.requireAppAIForPublicTool(); err != nil {
				return nil, DreamsRoutineOutput{}, err
			}
		}
		_, out, err := s.handleRunStep(ctx, req, RunStepInput{
			Step:   in.Step,
			DryRun: in.DryRun,
		})
		if err != nil {
			return nil, DreamsRoutineOutput{}, err
		}
		return nil, DreamsRoutineOutput{Action: action, Run: &out}, nil

	case "jobs":
		_, out, err := s.handleListJobs(ctx, req, EmptyInput{})
		if err != nil {
			return nil, DreamsRoutineOutput{}, err
		}
		return nil, DreamsRoutineOutput{Action: action, Jobs: &out}, nil

	case "job_status":
		id := strings.TrimSpace(in.JobID)
		if id == "" {
			id = strings.TrimSpace(in.ID)
		}
		res, out, err := s.handleJobStatus(ctx, req, JobIDInput{ID: id})
		if err != nil {
			return nil, DreamsRoutineOutput{}, err
		}
		if res != nil && res.IsError {
			return res, DreamsRoutineOutput{Action: action, Job: &out}, nil
		}
		return nil, DreamsRoutineOutput{Action: action, Job: &out}, nil

	case "cancel":
		id := strings.TrimSpace(in.JobID)
		if id == "" {
			id = strings.TrimSpace(in.ID)
		}
		res, out, err := s.handleCancelJob(ctx, req, JobIDInput{ID: id})
		if err != nil {
			return nil, DreamsRoutineOutput{}, err
		}
		if res != nil && res.IsError {
			return res, DreamsRoutineOutput{Action: action, Job: &out}, nil
		}
		return nil, DreamsRoutineOutput{Action: action, Job: &out}, nil

	default:
		return nil, DreamsRoutineOutput{}, fmt.Errorf("unsupported dreams_routine action %q; expected one of: get, save, run, jobs, job_status, cancel", in.Action)
	}
}

func parseScheduleTimeHHMM(raw string) (hour, minute int, err error) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid schedule_time %q; expected 24h HH:MM (e.g. 03:30)", raw)
	}
	h, errH := strconv.Atoi(strings.TrimSpace(parts[0]))
	m, errM := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errH != nil || errM != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("invalid schedule_time %q; expected 24h HH:MM between 00:00 and 23:59", raw)
	}
	return h, m, nil
}

func (s *Server) handleDreamsConfig(ctx context.Context, req *mcp.CallToolRequest, in DreamsConfigInput) (*mcp.CallToolResult, DreamsConfigOutput, error) {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	switch action {
	case "get":
		_, out, err := s.handleGetAppConfig(ctx, req, EmptyInput{})
		if err != nil {
			return nil, DreamsConfigOutput{}, err
		}
		return nil, DreamsConfigOutput{Action: action, Config: &out}, nil

	case "save":
		_, out, err := s.handleSaveSettings(ctx, req, SaveSettingsInput{
			DefaultModel:         in.DefaultModel,
			NapModel:             in.NapModel,
			DefaultThinkingLevel: in.DefaultThinkingLevel,
			NapThinkingLevel:     in.NapThinkingLevel,
			DeepResearchAgent:    in.DeepResearchAgent,
			ProjectsDir:          in.ProjectsDir,
			ThemePreference:      in.ThemePreference,
		})
		if err != nil {
			return nil, DreamsConfigOutput{}, err
		}
		return nil, DreamsConfigOutput{Action: action, Config: &out}, nil

	case "set_schedule":
		enabledPtr := in.ScheduleEnabled
		if enabledPtr == nil {
			enabledPtr = in.Enabled
		}
		if enabledPtr == nil {
			return nil, DreamsConfigOutput{}, errors.New("schedule_enabled (true or false) is required for set_schedule")
		}
		hour := in.Hour
		minute := in.Minute
		if strings.TrimSpace(in.ScheduleTime) != "" {
			h, m, err := parseScheduleTimeHHMM(in.ScheduleTime)
			if err != nil {
				return nil, DreamsConfigOutput{}, err
			}
			hour = &h
			minute = &m
		}
		_, out, err := s.handleSetSchedule(ctx, req, SetScheduleInput{
			Enabled: *enabledPtr,
			Hour:    hour,
			Minute:  minute,
		})
		if err != nil {
			return nil, DreamsConfigOutput{}, err
		}
		return nil, DreamsConfigOutput{Action: action, Schedule: &out}, nil

	case "list_models":
		_, out, err := s.handleListModels(ctx, req, ListModelsInput{
			FamilyPrefix: in.FamilyPrefix,
			Refresh:      in.Refresh,
		})
		if err != nil {
			return nil, DreamsConfigOutput{}, err
		}
		return nil, DreamsConfigOutput{Action: action, Models: &out}, nil

	case "test_model":
		res, out, err := s.handleTestModel(ctx, req, TestModelInput{Model: in.Model})
		if err != nil {
			return nil, DreamsConfigOutput{}, err
		}
		if res != nil && res.IsError {
			return res, DreamsConfigOutput{Action: action, TestModel: &out}, nil
		}
		return nil, DreamsConfigOutput{Action: action, TestModel: &out}, nil

	default:
		return nil, DreamsConfigOutput{}, fmt.Errorf("unsupported dreams_config action %q; expected one of: get, save, set_schedule, list_models, test_model", in.Action)
	}
}
