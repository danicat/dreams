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

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/score"
	"github.com/danicat/dreams/internal/store"
	"github.com/danicat/dreams/internal/telemetry"
	"github.com/danicat/dreams/internal/transcript"
	"github.com/danicat/dreams/prompts"
)

const (
	rolloverWindowDays = 8
	maxSpatialADRs     = 6
)

var (
	safeEpisodeIDRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	validProofTiers = map[string]bool{"T1": true, "T2": true, "T3": true, "T4": true}
)

// Config configures an Engine instance.
type Config struct {
	OKFDir      string
	BrainDir    string
	ProjectsDir string
	SkillsDir   string
	BuiltinDir  string
	PluginsDir  string
	LLM         llm.Client
}

// Engine coordinates Dream consolidation runs, routine scheduling, and card queries.
type Engine struct {
	cfg Config
}

// New constructs an Engine with sensible host defaults for omitted paths.
func New(cfg Config) (*Engine, error) {
	home, _ := os.UserHomeDir()
	if cfg.OKFDir == "" {
		cfg.OKFDir = filepath.Join(home, ".agents", "dreams")
	}
	if cfg.BrainDir == "" {
		cfg.BrainDir = filepath.Join(home, ".gemini", "antigravity", "brain")
	}
	if cfg.ProjectsDir == "" {
		if env := strings.TrimSpace(os.Getenv("DREAM_PROJECTS_DIR")); env != "" {
			cfg.ProjectsDir = env
		} else {
			cfg.ProjectsDir = filepath.Join(home, "projects")
		}
	}
	if cfg.SkillsDir == "" {
		cfg.SkillsDir = filepath.Join(home, ".gemini", "config", "skills")
	}
	if cfg.BuiltinDir == "" {
		cfg.BuiltinDir = filepath.Join(home, ".gemini", "antigravity", "builtin", "skills")
	}
	if cfg.PluginsDir == "" {
		cfg.PluginsDir = filepath.Join(home, ".gemini", "config", "plugins")
	}
	return &Engine{cfg: cfg}, nil
}

// ProjectsDir returns the configured local repositories root directory.
func (e *Engine) ProjectsDir() string {
	return e.cfg.ProjectsDir
}

// State is persisted at DREAM_OKF_DIR/state.json under .dream.lock.
type State struct {
	Watermarks          map[string]int `json:"watermarks"`
	PendingEpisodes     []string       `json:"pending_episodes"`
	DismissedPromotions map[string]any `json:"dismissed_promotions"`
	LastRunAt           string         `json:"last_run_at"`
}

// LoadState reads state.json from root. Returns an empty State if absent; fails fast on corrupt JSON.
func LoadState(root string) (State, error) {
	path := filepath.Join(root, "state.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return State{
				Watermarks:          map[string]int{},
				PendingEpisodes:     []string{},
				DismissedPromotions: map[string]any{},
			}, nil
		}
		return State{}, fmt.Errorf("read dream state %s: %w", path, err)
	}
	var rawMap map[string]any
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return State{}, fmt.Errorf("corrupt dream state %s: %w", path, err)
	}
	if rawMap == nil {
		return State{}, fmt.Errorf("dream state %s must contain a JSON object", path)
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, fmt.Errorf("parse dream state %s: %w", path, err)
	}
	if st.Watermarks == nil {
		st.Watermarks = map[string]int{}
	}
	if st.PendingEpisodes == nil {
		st.PendingEpisodes = []string{}
		if legacy, ok := rawMap["pending_reduce_episodes"].([]any); ok {
			for _, item := range legacy {
				if s, ok := item.(string); ok && s != "" {
					st.PendingEpisodes = append(st.PendingEpisodes, s)
				}
			}
		}
	}
	if st.DismissedPromotions == nil {
		st.DismissedPromotions = map[string]any{}
	}
	if st.LastRunAt == "" {
		if legacy, ok := rawMap["last_reduce_at"].(string); ok {
			st.LastRunAt = legacy
		}
	}
	return st, nil
}

// SaveState atomically persists state.json with mode 0600.
func SaveState(root string, st State) error {
	if st.Watermarks == nil {
		st.Watermarks = map[string]int{}
	}
	if st.PendingEpisodes == nil {
		st.PendingEpisodes = []string{}
	}
	if st.DismissedPromotions == nil {
		st.DismissedPromotions = map[string]any{}
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal dream state: %w", err)
	}
	data = append(data, '\n')
	return fsutil.AtomicWriteInRoot(root, "state.json", data, 0o600)
}

// RunOpts configures a full Dream pipeline run.
type RunOpts struct {
	AsOf                 string
	Model                string
	DefaultModel         string
	Nap                  bool
	NoResearch           bool
	ReduceOnly           bool
	ResearchOnly         bool
	ReduceAll            bool
	Territories          []string
	Sessions             []string
	ExcludeSessions      map[string]bool
	Workers              int
	ThinkingLevel        string
	DefaultThinkingLevel string
	MaxDeepResearch      int
	DeepResearchAgent    string
	DryRun               bool
	SkipTelemetryHarvest bool
}

// StepOpts configures a targeted single-step execution via RunStep.
type StepOpts struct {
	AsOf                 string
	Model                string
	DefaultModel         string
	ThinkingLevel        string
	DefaultThinkingLevel string
	Workers              int
	MaxDeepResearch      int
	DeepResearchAgent    string
	ReduceAll            bool
	Territories          []string
	Sessions             []string
	ExcludeSessions      map[string]bool
	DryRun               bool
}

// RunReport summarizes what a Run or RunStep execution accomplished.
type RunReport struct {
	RunID               string              `json:"run_id"`
	AsOf                string              `json:"as_of"`
	Decayed             []string            `json:"decayed,omitempty"`
	MappedEpisodes      []string            `json:"mapped_episodes,omitempty"`
	SpatialUpdated      []string            `json:"spatial_updated,omitempty"`
	SchemasUpserted     []string            `json:"schemas_upserted,omitempty"`
	SchemasRetired      []string            `json:"schemas_retired,omitempty"`
	ResearchLeads       int                 `json:"research_leads,omitempty"`
	DeepResearchUsed    int                 `json:"deep_research_used,omitempty"`
	DiscoveriesUpserted []string            `json:"discoveries_upserted,omitempty"`
	ResearchSkipped     int      `json:"research_skipped,omitempty"`
	ResearchSkipReason  string   `json:"research_skip_reason,omitempty"`
	TelemetryHarvested  int      `json:"telemetry_harvested,omitempty"`
	DryRun              bool     `json:"dry_run,omitempty"`
}

// StatusSummary aggregates current bundle health, routine config, and run state.
type StatusSummary struct {
	OKFDir          string         `json:"okf_dir"`
	LastRunAt       string         `json:"last_run_at,omitempty"`
	PendingEpisodes int            `json:"pending_episodes"`
	AtlasCount      int            `json:"atlas_count"`
	InsightCount    int            `json:"insight_count"`
	GraveyardCount  int            `json:"graveyard_count"`
	Pipeline        PipelineConfig `json:"pipeline"`
	RunState        RunState       `json:"run_state"`
}

func (e *Engine) lockBundle() (func() error, error) {
	if err := store.EnsureBundle(e.cfg.OKFDir); err != nil {
		return nil, err
	}
	return fsutil.Lock(filepath.Join(e.cfg.OKFDir, ".dream.lock"))
}

func retryProgressFn(mu *sync.Mutex, onProgress ProgressFunc, step, subject string) func(attempt, maxRetries int, wait time.Duration, err error) {
	if onProgress == nil {
		return nil
	}
	return func(attempt, maxRetries int, wait time.Duration, _ error) {
		if mu != nil {
			mu.Lock()
			defer mu.Unlock()
		}
		onProgress(ProgressEvent{
			Step:    step,
			Status:  "running",
			Message: fmt.Sprintf("Rate limited on %s; waiting %s before retry %d/%d", subject, wait.Round(time.Second), attempt, maxRetries),
		})
	}
}

func (e *Engine) emitProgress(runID, startedAt string, dryRun bool, onProgress ProgressFunc, ev ProgressEvent) {
	ev.RunID = runID
	if !dryRun {
		st := RunState{
			RunID:     runID,
			Step:      ev.Step,
			Status:    ev.Status,
			Current:   ev.Current,
			Total:     ev.Total,
			Message:   ev.Message,
			StartedAt: startedAt,
			Error:     ev.Error,
		}
		if ev.Status == "completed" || ev.Status == "failed" {
			st.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		}
		_ = SaveRunState(e.cfg.OKFDir, st)
	}
	if onProgress != nil {
		onProgress(ev)
	}
}

// Run executes the Double-Diamond Dream pipeline (Diamond 1 -> checkpoint -> Diamond 2 -> Housekeeping).
func (e *Engine) Run(ctx context.Context, opts RunOpts, onProgress ProgressFunc) (RunReport, error) {
	asOfDate, asOfISO, err := parseAsOf(opts.AsOf)
	if err != nil {
		return RunReport{}, err
	}
	unlock, err := e.lockBundle()
	if err != nil {
		return RunReport{}, err
	}
	defer func() { _ = unlock() }()

	state, err := LoadState(e.cfg.OKFDir)
	if err != nil {
		return RunReport{}, err
	}
	pipeCfg, err := LoadPipelineConfig(e.cfg.OKFDir)
	if err != nil {
		return RunReport{}, err
	}
	if !opts.DryRun {
		var toClear []string
		for _, s := range pipeCfg.Steps {
			if opts.ResearchOnly {
				if s.ID == StepResearchGate || s.ID == StepResearchSearch || s.ID == StepResearchDeep || s.ID == StepConsolidate {
					toClear = append(toClear, s.ID)
				}
			} else if opts.Nap {
				if (s.ID == StepMap || s.ID == StepSpatial || s.ID == StepAssociative || s.ID == StepConsolidate) && StepScheduledFor(s, asOfDate) {
					toClear = append(toClear, s.ID)
				}
			} else if StepScheduledFor(s, asOfDate) {
				toClear = append(toClear, s.ID)
			}
		}
		if len(toClear) > 0 {
			_ = ClearStepsLastRun(e.cfg.OKFDir, toClear...)
		}
	}

	runID := fmt.Sprintf("run-%d", time.Now().UTC().UnixNano())
	startedAt := time.Now().UTC().Format(time.RFC3339)
	report := RunReport{
		RunID:  runID,
		AsOf:   asOfISO,
		DryRun: opts.DryRun,
	}

	fallbackModel := strings.TrimSpace(opts.DefaultModel)
	if fallbackModel == "" {
		if opts.Nap {
			fallbackModel = llm.DefaultNapModel()
		} else {
			fallbackModel = llm.DefaultModel()
		}
	}
	fallbackThinking := firstNonEmptyStr(opts.DefaultThinkingLevel, llm.DefaultThinkingLevel)
	resolveStepModel := func(sc StepConfig) string {
		return firstNonEmptyStr(opts.Model, sc.Model, fallbackModel)
	}
	resolveStepThinking := func(sc StepConfig) string {
		return firstNonEmptyStr(opts.ThinkingLevel, sc.ThinkingLevel, fallbackThinking)
	}
	resolveStepWorkers := func(sc StepConfig, fallback int) int {
		if opts.Workers > 0 {
			return opts.Workers
		}
		if sc.Workers > 0 {
			return sc.Workers
		}
		return fallback
	}

	// Track whether Diamond 1 had work so Diamond 2 skips idle days cleanly.
	hadPendingWork := len(state.PendingEpisodes) > 0

	// -----------------------------------------------------------------------
	// Diamond 1: Decay -> Map -> Spatial Reduce -> Associative Reduce
	// -----------------------------------------------------------------------
	if !opts.ResearchOnly {
		// 1. Daily Decay
		if !opts.DryRun {
			decayed, err := e.applyDailyDecay(asOfDate, asOfISO)
			if err != nil {
				return report, err
			}
			report.Decayed = decayed
		}

		// 2. Map
		mapStep, _ := pipeCfg.Step(StepMap)
		if !opts.ReduceOnly && StepScheduledFor(mapStep, asOfDate) {
			stepStart := time.Now()
			e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
				Step: StepMap, Status: "running", Message: "Scanning transcripts for new session deltas",
			})
			model := resolveStepModel(mapStep)
			stepThinking := resolveStepThinking(mapStep)
			stepWorkers := resolveStepWorkers(mapStep, 4)
			mapped, mapErr := e.runMapPhase(ctx, &state, asOfISO, model, stepThinking, opts.Sessions, opts.ExcludeSessions, stepWorkers, opts.DryRun, onProgress)
			report.MappedEpisodes = mapped
			if len(mapped) > 0 {
				hadPendingWork = true
			}
			if !opts.DryRun {
				// Preserve partial progress even if one session failed.
				_ = SaveState(e.cfg.OKFDir, state)
				lr := StepLastRun{
					At:         time.Now().UTC().Format(time.RFC3339),
					DurationMS: time.Since(stepStart).Milliseconds(),
					Status:     "ok",
					Summary:    fmt.Sprintf("mapped %d episodes", len(mapped)),
				}
				if mapErr != nil {
					lr.Status = "error"
					lr.Error = mapErr.Error()
				}
				_ = UpdateStepLastRun(e.cfg.OKFDir, StepMap, lr)
			}
			if mapErr != nil {
				e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
					Step: StepMap, Status: "failed", Error: mapErr.Error(),
				})
				return report, mapErr
			}
		}

		// 3. Spatial Reduce
		spatialStep, _ := pipeCfg.Step(StepSpatial)
		if StepScheduledFor(spatialStep, asOfDate) {
			stepStart := time.Now()
			e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
				Step: StepSpatial, Status: "running", Message: "Consolidating project guides (atlas/)",
			})
			model := resolveStepModel(spatialStep)
			stepThinking := resolveStepThinking(spatialStep)
			stepWorkers := resolveStepWorkers(spatialStep, 2)
			terrs, err := e.qualifyingSpatialTerritories(state.PendingEpisodes, opts.Territories, opts.ReduceAll)
			if err != nil {
				return report, err
			}
			updated, spErr := e.runSpatialPhase(ctx, terrs, state.PendingEpisodes, asOfISO, model, stepThinking, opts.ReduceAll, stepWorkers, opts.DryRun, onProgress)
			report.SpatialUpdated = updated
			if !opts.DryRun {
				lr := StepLastRun{
					At:         time.Now().UTC().Format(time.RFC3339),
					DurationMS: time.Since(stepStart).Milliseconds(),
					Status:     "ok",
					Summary:    fmt.Sprintf("updated %d atlas guides", len(updated)),
				}
				if spErr != nil {
					lr.Status = "error"
					lr.Error = spErr.Error()
				}
				_ = UpdateStepLastRun(e.cfg.OKFDir, StepSpatial, lr)
			}
			if spErr != nil {
				e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
					Step: StepSpatial, Status: "failed", Error: spErr.Error(),
				})
				return report, spErr
			}
		}

		// 4. Associative Reduce
		assocStep, _ := pipeCfg.Step(StepAssociative)
		if StepScheduledFor(assocStep, asOfDate) {
			stepStart := time.Now()
			e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
				Step: StepAssociative, Status: "running", Message: "Synthesizing closed-loop insights (insights/)",
			})
			model := resolveStepModel(assocStep)
			stepThinking := resolveStepThinking(assocStep)
			upserted, retired, asErr := e.runAssociativePhase(ctx, &state, asOfDate, asOfISO, model, stepThinking, opts.DryRun, onProgress)
			report.SchemasUpserted = upserted
			report.SchemasRetired = retired
			if !opts.DryRun {
				lr := StepLastRun{
					At:         time.Now().UTC().Format(time.RFC3339),
					DurationMS: time.Since(stepStart).Milliseconds(),
					Status:     "ok",
					Summary:    fmt.Sprintf("upserted %d insights, retired %d", len(upserted), len(retired)),
				}
				if asErr != nil {
					lr.Status = "error"
					lr.Error = asErr.Error()
				}
				_ = UpdateStepLastRun(e.cfg.OKFDir, StepAssociative, lr)
			}
			if asErr != nil {
				e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
					Step: StepAssociative, Status: "failed", Error: asErr.Error(),
				})
				return report, asErr
			}
		}

		// Checkpoint state.json + RenderBundleViews BEFORE Diamond 2!
		pendingForResearch := append([]string(nil), state.PendingEpisodes...)
		if !opts.DryRun {
			state.PendingEpisodes = []string{}
			state.LastRunAt = asOfISO
			if err := SaveState(e.cfg.OKFDir, state); err != nil {
				return report, err
			}
			if _, err := store.RenderBundleViews(e.cfg.OKFDir, true); err != nil {
				return report, err
			}
		}
		// Keep pending episodes for Diamond 2 context below.
		state.PendingEpisodes = pendingForResearch
	}

	// -----------------------------------------------------------------------
	// Diamond 2: Open-Box Research Gate -> Search / Deep Research -> Consolidate
	// -----------------------------------------------------------------------
	gateStep, _ := pipeCfg.Step(StepResearchGate)
	consStep, _ := pipeCfg.Step(StepConsolidate)
	runResearch := false
	if opts.ResearchOnly {
		runResearch = true
	} else if !opts.Nap && !opts.NoResearch && !opts.ReduceOnly && hadPendingWork && StepScheduledFor(gateStep, asOfDate) {
		runResearch = true
	}

	if runResearch {
		resOut, resErr := e.runStagedResearchDiamond(
			ctx, pipeCfg, state.PendingEpisodes, asOfDate, asOfISO,
			opts, resolveStepModel, resolveStepThinking, runID, startedAt, onProgress,
		)
		report.ResearchLeads = resOut.leads
		report.DeepResearchUsed = resOut.deepResearch
		report.DiscoveriesUpserted = resOut.upserted
		report.ResearchSkipped = resOut.skipped
		report.ResearchSkipReason = resOut.skipReason
		if resErr != nil {
			return report, resErr
		}
	} else if !opts.ReduceOnly && StepScheduledFor(consStep, asOfDate) {
		stepStart := time.Now()
		e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
			Step: StepConsolidate, Status: "running", Message: "Consolidating memory bundle and staged insights",
		})
		consModel := resolveStepModel(consStep)
		consThinking := resolveStepThinking(consStep)
		allowGrounded := !opts.Nap && !opts.NoResearch
		upserted, skipped, consErr := e.runConsolidateStep(ctx, consStep, asOfISO, consModel, consThinking, allowGrounded, opts.DryRun, onProgress)
		report.DiscoveriesUpserted = upserted
		report.ResearchSkipped = skipped
		if consErr == nil && !opts.DryRun {
			if _, err := store.RenderBundleViews(e.cfg.OKFDir, true); err != nil {
				consErr = err
			}
		}
		if !opts.DryRun {
			summary := fmt.Sprintf("consolidated bundle (%d new insights)", len(upserted))
			if skipped > 0 {
				summary = fmt.Sprintf("consolidated bundle (%d new insights, %d skipped)", len(upserted), skipped)
			}
			lr := StepLastRun{
				At:         time.Now().UTC().Format(time.RFC3339),
				DurationMS: time.Since(stepStart).Milliseconds(),
				Status:     "ok",
				Summary:    summary,
			}
			if consErr != nil {
				lr.Status = "error"
				lr.Error = consErr.Error()
			}
			_ = UpdateStepLastRun(e.cfg.OKFDir, StepConsolidate, lr)
		}
		if consErr != nil {
			e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
				Step: StepConsolidate, Status: "failed", Error: consErr.Error(),
			})
			return report, consErr
		}
	}

	// Telemetry harvest (separate .telemetry.lock; best-effort).
	if !opts.DryRun && !opts.SkipTelemetryHarvest {
		if n, err := telemetry.Harvest(e.cfg.OKFDir, e.cfg.BrainDir); err == nil {
			report.TelemetryHarvested = n
		}
	}

	e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
		Step: "done", Status: "completed", Message: "Dream run completed",
	})
	return report, nil
}

// RunStep executes a single named pipeline step on demand under .dream.lock.
func (e *Engine) RunStep(ctx context.Context, stepID string, opts StepOpts, onProgress ProgressFunc) (RunReport, error) {
	asOfDate, asOfISO, err := parseAsOf(opts.AsOf)
	if err != nil {
		return RunReport{}, err
	}
	unlock, err := e.lockBundle()
	if err != nil {
		return RunReport{}, err
	}
	defer func() { _ = unlock() }()

	state, err := LoadState(e.cfg.OKFDir)
	if err != nil {
		return RunReport{}, err
	}
	pipeCfg, err := LoadPipelineConfig(e.cfg.OKFDir)
	if err != nil {
		return RunReport{}, err
	}
	stepCfg, ok := pipeCfg.Step(stepID)
	if !ok && stepID != StepResearch {
		return RunReport{}, fmt.Errorf("unknown pipeline step %q", stepID)
	}
	if !opts.DryRun {
		if stepID == StepResearch {
			_ = ClearStepsLastRun(e.cfg.OKFDir, StepResearchGate, StepResearchSearch, StepResearchDeep, StepConsolidate)
		} else {
			_ = ClearStepsLastRun(e.cfg.OKFDir, stepID)
		}
	}

	runID := fmt.Sprintf("step-%s-%d", stepID, time.Now().UTC().UnixNano())
	startedAt := time.Now().UTC().Format(time.RFC3339)
	stepStart := time.Now()
	report := RunReport{RunID: runID, AsOf: asOfISO, DryRun: opts.DryRun}

	model := firstNonEmptyStr(opts.Model, stepCfg.Model, opts.DefaultModel, llm.DefaultModel())
	thinking := firstNonEmptyStr(opts.ThinkingLevel, stepCfg.ThinkingLevel, opts.DefaultThinkingLevel, llm.DefaultThinkingLevel)
	workers := opts.Workers
	if workers <= 0 {
		workers = stepCfg.Workers
	}
	if workers <= 0 {
		if stepID == StepSpatial {
			workers = 2
		} else {
			workers = 4
		}
	}

	e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
		Step: stepID, Status: "running", Message: fmt.Sprintf("Running step %s", stepID),
	})

	var stepErr error
	var summary string
	switch stepID {
	case StepMap:
		var mapped []string
		mapped, stepErr = e.runMapPhase(ctx, &state, asOfISO, model, thinking, opts.Sessions, opts.ExcludeSessions, workers, opts.DryRun, onProgress)
		report.MappedEpisodes = mapped
		summary = fmt.Sprintf("mapped %d episodes", len(mapped))
		if !opts.DryRun {
			_ = SaveState(e.cfg.OKFDir, state)
		}
	case StepSpatial:
		terrs, err := e.qualifyingSpatialTerritories(state.PendingEpisodes, opts.Territories, opts.ReduceAll)
		if err != nil {
			stepErr = err
		} else {
			var updated []string
			updated, stepErr = e.runSpatialPhase(ctx, terrs, state.PendingEpisodes, asOfISO, model, thinking, opts.ReduceAll, workers, opts.DryRun, onProgress)
			report.SpatialUpdated = updated
			summary = fmt.Sprintf("updated %d atlas guides", len(updated))
			if !opts.DryRun && stepErr == nil {
				_, _ = store.RenderBundleViews(e.cfg.OKFDir, true)
			}
		}
	case StepAssociative:
		var upserted, retired []string
		upserted, retired, stepErr = e.runAssociativePhase(ctx, &state, asOfDate, asOfISO, model, thinking, opts.DryRun, onProgress)
		report.SchemasUpserted = upserted
		report.SchemasRetired = retired
		summary = fmt.Sprintf("upserted %d insights, retired %d", len(upserted), len(retired))
		if !opts.DryRun && stepErr == nil {
			_, _ = store.RenderBundleViews(e.cfg.OKFDir, true)
		}
	case StepResearchGate:
		maxLeads := stepCfg.Cap
		if maxLeads <= 0 {
			maxLeads = MaxResearchLeads
		}
		st, err := e.runResearchGateStep(ctx, stepCfg, state.PendingEpisodes, asOfDate, asOfISO, model, thinking, maxLeads, opts.DryRun, onProgress)
		stepErr = err
		report.ResearchLeads = len(st.Leads)
		report.ResearchSkipReason = st.SkipReason
		summary = fmt.Sprintf("gated %d lead(s)", len(st.Leads))
	case StepResearchSearch:
		n, err := e.runResearchSearchStep(ctx, stepCfg, model, thinking, workers, opts.DryRun, onProgress)
		stepErr = err
		summary = fmt.Sprintf("swept %d search lead(s)", n)
	case StepResearchDeep:
		agent := firstNonEmptyStr(opts.DeepResearchAgent, stepCfg.Model, llm.DefaultDeepResearchAgent())
		capDR := stepCfg.Cap
		if capDR <= 0 {
			capDR = DefaultMaxDeepResearch
		}
		if opts.MaxDeepResearch > 0 {
			capDR = opts.MaxDeepResearch
		} else if opts.MaxDeepResearch < 0 {
			capDR = 0
		}
		n, err := e.runResearchDeepStep(ctx, stepCfg, agent, workers, capDR, opts.DryRun, onProgress)
		stepErr = err
		report.DeepResearchUsed = n
		summary = fmt.Sprintf("completed %d deep research run(s)", n)
	case StepConsolidate:
		upserted, skipped, err := e.runConsolidateStep(ctx, stepCfg, asOfISO, model, thinking, true, opts.DryRun, onProgress)
		stepErr = err
		report.DiscoveriesUpserted = upserted
		report.ResearchSkipped = skipped
		summary = fmt.Sprintf("synthesized %d discovery card(s), skipped %d", len(upserted), skipped)
		if !opts.DryRun && stepErr == nil {
			if _, err := store.RenderBundleViews(e.cfg.OKFDir, true); err != nil {
				stepErr = err
			}
		}
	case StepResearch:
		resolveStepModel := func(s StepConfig) string {
			return firstNonEmptyStr(opts.Model, s.Model, model, llm.DefaultModel())
		}
		resolveStepThinking := func(s StepConfig) string {
			return firstNonEmptyStr(opts.ThinkingLevel, s.ThinkingLevel, thinking, llm.DefaultThinkingLevel)
		}
		resOpts := RunOpts{
			AsOf:              opts.AsOf,
			Model:             opts.Model,
			ThinkingLevel:     opts.ThinkingLevel,
			Workers:           opts.Workers,
			MaxDeepResearch:   opts.MaxDeepResearch,
			DeepResearchAgent: opts.DeepResearchAgent,
			ResearchOnly:      true,
			DryRun:            opts.DryRun,
		}
		var resOut researchOutcome
		resOut, stepErr = e.runStagedResearchDiamond(
			ctx, pipeCfg, state.PendingEpisodes, asOfDate, asOfISO,
			resOpts, resolveStepModel, resolveStepThinking, runID, startedAt, onProgress,
		)
		report.ResearchLeads = resOut.leads
		report.DeepResearchUsed = resOut.deepResearch
		report.DiscoveriesUpserted = resOut.upserted
		report.ResearchSkipped = resOut.skipped
		report.ResearchSkipReason = resOut.skipReason
		summary = fmt.Sprintf("leads=%d deep=%d insights=%d", resOut.leads, resOut.deepResearch, len(resOut.upserted))
	}

	if !opts.DryRun && stepID != StepResearch {
		lr := StepLastRun{
			At:         time.Now().UTC().Format(time.RFC3339),
			DurationMS: time.Since(stepStart).Milliseconds(),
			Status:     "ok",
			Summary:    summary,
		}
		if stepErr != nil {
			lr.Status = "error"
			lr.Error = stepErr.Error()
		}
		_ = UpdateStepLastRun(e.cfg.OKFDir, stepID, lr)
	}
	if stepErr != nil {
		e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
			Step: stepID, Status: "failed", Error: stepErr.Error(),
		})
		return report, stepErr
	}
	e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
		Step: stepID, Status: "completed", Message: summary,
	})
	return report, nil
}

// ---------------------------------------------------------------------------
// Phase 0: Daily Decay
// ---------------------------------------------------------------------------

func (e *Engine) applyDailyDecay(asOf time.Time, asOfISO string) ([]string, error) {
	docs, err := store.ListDocs(filepath.Join(e.cfg.OKFDir, "insights"))
	if err != nil {
		return nil, err
	}
	var retired []string
	for _, doc := range docs {
		if doc.Meta.Type != "insight" {
			continue
		}
		if strings.ToLower(strings.TrimSpace(doc.Meta.Origin)) == "external" && len(doc.Meta.EvidenceEvents) == 0 {
			continue
		}
		events := score.EventsFromOKF(doc.Meta.EvidenceEvents, asOf)
		res := score.Compute(events, asOf)
		if res.Score <= 0 {
			moved, err := store.MoveToGraveyard(e.cfg.OKFDir, doc.Slug, "Score decayed to 0 pts", asOfISO)
			if err != nil {
				return retired, err
			}
			if moved {
				retired = append(retired, doc.Slug)
			}
			continue
		}
		newStatus := "draft"
		if res.Score >= score.ActiveThreshold {
			newStatus = "active"
		}
		if doc.Meta.Score != res.Score || doc.Meta.Status != newStatus {
			doc.Meta.Score = res.Score
			doc.Meta.Status = newStatus
			if err := okf.WriteDoc(e.cfg.OKFDir, "insights/"+doc.Name, doc.Meta, doc.Body); err != nil {
				return retired, err
			}
		}
	}
	sort.Strings(retired)
	return retired, nil
}

// ---------------------------------------------------------------------------
// Phase 1: Map (parallel worker pool, preserving partial progress)
// ---------------------------------------------------------------------------

func (e *Engine) runMapPhase(
	ctx context.Context,
	state *State,
	asOfISO, model, thinking string,
	sessions []string,
	exclude map[string]bool,
	workers int,
	dryRun bool,
	onProgress ProgressFunc,
) ([]string, error) {
	if e.cfg.LLM == nil {
		return nil, errors.New("llm client is not configured")
	}
	atlasDocs, _ := store.ListDocs(filepath.Join(e.cfg.OKFDir, "atlas"))
	knownTerrs := make([]string, 0, len(atlasDocs))
	for _, d := range atlasDocs {
		knownTerrs = append(knownTerrs, d.Slug)
	}
	sort.Strings(knownTerrs)

	transcripts, err := transcript.DiscoverRootTranscripts(e.cfg.BrainDir, exclude, sessions)
	if err != nil {
		return nil, err
	}

	var deltas []transcript.ExtractedDelta
	for _, tf := range transcripts {
		sid := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(tf))))
		afterStep, ok := state.Watermarks[sid]
		if !ok {
			afterStep = -1
		}
		delta, err := transcript.ExtractDelta(tf, afterStep, asOfISO, true)
		if err != nil {
			return nil, fmt.Errorf("extract delta %s: %w", sid, err)
		}
		if delta.MaxStepSeen > afterStep {
			if delta.IsQualifying() {
				deltas = append(deltas, delta)
			} else if !dryRun {
				state.Watermarks[sid] = delta.MaxStepSeen
			}
		}
	}
	if len(deltas) == 0 {
		return nil, nil
	}

	sysPrompt, err := e.loadPromptForStep(StepMap, "map.md")
	if err != nil {
		return nil, err
	}
	knownLine := "none yet"
	if len(knownTerrs) > 0 {
		knownLine = strings.Join(knownTerrs, ", ")
	}

	type mapResult struct {
		delta transcript.ExtractedDelta
		data  map[string]any
		err   error
	}
	jobs := make(chan transcript.ExtractedDelta, len(deltas))
	results := make(chan mapResult, len(deltas))
	for _, d := range deltas {
		jobs <- d
	}
	close(jobs)

	var progressMu sync.Mutex
	emitMapProgress := func(ev ProgressEvent) {
		if onProgress == nil {
			return
		}
		progressMu.Lock()
		defer progressMu.Unlock()
		onProgress(ev)
	}
	emitMapProgress(ProgressEvent{
		Step:    StepMap,
		Status:  "running",
		Current: 0,
		Total:   len(deltas),
		Message: fmt.Sprintf("Mapping %d session(s) (workers=%d, model=%s, thinking=%s)", len(deltas), minInt(workers, len(deltas)), model, thinking),
	})
	var doneCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < minInt(workers, len(deltas)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range jobs {
				userPrompt := fmt.Sprintf("Known territories: %s\n\n%s", knownLine, d.NarrativeText)
				resp, callErr := e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
					Model:             model,
					SystemInstruction: sysPrompt,
					Prompt:            userPrompt,
					Schema:            llm.MapSchema(),
					ThinkingLevel:     thinking,
					DryRun:            dryRun,
					OnRetry: func(attempt, maxRetries int, wait time.Duration, _ error) {
						emitMapProgress(ProgressEvent{
							Step:    StepMap,
							Status:  "running",
							Current: int(doneCount.Load()),
							Total:   len(deltas),
							Message: fmt.Sprintf("Rate limited on session %s; waiting %s before retry %d/%d", d.SessionID, wait.Round(time.Second), attempt, maxRetries),
						})
					},
				})
				n := int(doneCount.Add(1))
				msg := fmt.Sprintf("%d/%d mapped session %s", n, len(deltas), d.SessionID)
				if callErr != nil {
					msg = fmt.Sprintf("%d/%d session %s failed: %v", n, len(deltas), d.SessionID, callErr)
				}
				emitMapProgress(ProgressEvent{
					Step:    StepMap,
					Status:  "running",
					Current: n,
					Total:   len(deltas),
					Message: msg,
				})
				results <- mapResult{delta: d, data: resp.Data, err: callErr}
			}
		}()
	}
	wg.Wait()
	close(results)

	var newEpIDs []string
	var firstErr error
	pendingSet := make(map[string]bool, len(state.PendingEpisodes))
	for _, ep := range state.PendingEpisodes {
		pendingSet[ep] = true
	}

	for res := range results {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		if dryRun {
			continue
		}
		eps := sliceOfMaps(res.data["episodes"])
		for idx, ep := range eps {
			suffix := ""
			if len(eps) > 1 {
				suffix = fmt.Sprintf("_p%d", idx+1)
			}
			epID, err := e.writeEpisodeCard(res.delta, ep, asOfISO, model, suffix)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			newEpIDs = append(newEpIDs, epID)
			if !pendingSet[epID] {
				pendingSet[epID] = true
				state.PendingEpisodes = append(state.PendingEpisodes, epID)
			}
		}
		state.Watermarks[res.delta.SessionID] = res.delta.MaxStepSeen
	}

	sort.Strings(newEpIDs)
	return newEpIDs, firstErr
}

func (e *Engine) writeEpisodeCard(delta transcript.ExtractedDelta, ep map[string]any, asOfISO, model, suffix string) (string, error) {
	dateStr := asOfISO[:10]
	if len(delta.LastTS) >= 10 {
		dateStr = delta.LastTS[:10]
	} else if len(delta.FirstTS) >= 10 {
		dateStr = delta.FirstTS[:10]
	}
	compactDate := strings.ReplaceAll(dateStr, "-", "")
	shortSID := delta.SessionID
	if len(shortSID) > 8 {
		shortSID = shortSID[:8]
	}
	epID := fmt.Sprintf("%s_%s_s%d-%d%s", compactDate, shortSID, delta.StepFrom, delta.StepTo, suffix)

	title := okf.SanitizeProse(strField(ep, "title"))
	if title == "" {
		title = epID
	}
	desc := okf.CleanSummary(strField(ep, "description"), 200)
	evidence := okf.NormalizeEvidence(strField(ep, "evidence"), "direct")
	salience := strings.ToLower(strings.TrimSpace(strField(ep, "salience")))
	if salience != "landmark" {
		salience = "notable"
	}

	terrs := canonicalizeList(strSliceField(ep, "territories"))
	if len(terrs) == 0 {
		terrs = []string{"general"}
	}
	motifs := slugifyList(strSliceField(ep, "motifs"))
	markers := cleanMarkerList(strSliceField(ep, "workspace_markers"))

	var lines []string
	lines = append(lines, fmt.Sprintf("# %s", title), "")
	if goal := okf.SanitizeProse(strField(ep, "goal")); goal != "" {
		lines = append(lines, fmt.Sprintf("- **Goal**: %s", goal))
	}
	if obs := strSliceField(ep, "obstacles"); len(obs) > 0 {
		lines = append(lines, "", "## Obstacles")
		for _, item := range obs {
			lines = append(lines, "- "+okf.SanitizeProse(item))
		}
	}
	if res := strSliceField(ep, "resolution"); len(res) > 0 {
		lines = append(lines, "", "## Resolution")
		for _, item := range res {
			lines = append(lines, "- "+okf.SanitizeProse(item))
		}
	}
	if quotes := strSliceField(ep, "quotes"); len(quotes) > 0 {
		lines = append(lines, "", "## Human Corrections")
		for _, q := range quotes {
			lines = append(lines, "- "+okf.SanitizeProse(q))
		}
	}
	if bt := strSliceField(ep, "breakthroughs"); len(bt) > 0 {
		lines = append(lines, "", "## Breakthroughs")
		for _, b := range bt {
			lines = append(lines, "- "+okf.SanitizeProse(b))
		}
	}
	if decs := sliceOfMaps(ep["decisions"]); len(decs) > 0 {
		lines = append(lines, "", "## Decisions")
		for _, d := range decs {
			dt := okf.SanitizeProse(strField(d, "title"))
			lines = append(lines,
				fmt.Sprintf("### %s", dt),
				fmt.Sprintf("- **Context**: %s", okf.SanitizeProse(strField(d, "context"))),
				fmt.Sprintf("- **Decision**: %s", okf.SanitizeProse(strField(d, "decision"))),
				fmt.Sprintf("- **Rationale**: %s", okf.SanitizeProse(strField(d, "rationale"))),
			)
		}
	}
	lines = append(lines,
		"",
		"## Provenance",
		fmt.Sprintf("- Conversation: [%s](conversation://%s) (steps `%d..%d`)", delta.SessionID, delta.SessionID, delta.StepFrom, delta.StepTo),
		fmt.Sprintf("- Raw transcript: [transcript_full.jsonl](file://%s)", delta.TranscriptPath),
	)

	meta := okf.CardMeta{
		Type:             "episode",
		Title:            title,
		Description:      desc,
		Status:           "active",
		Evidence:         evidence,
		Salience:         salience,
		Territories:      terrs,
		Motifs:           motifs,
		WorkspaceMarkers: markers,
		Generated:        &okf.GeneratedInfo{At: asOfISO, By: "dream/map:" + model},
		EpisodeSources: []okf.EpisodeSource{{
			ID:         delta.SessionID,
			Steps:      fmt.Sprintf("%d..%d", delta.StepFrom, delta.StepTo),
			Transcript: delta.TranscriptPath,
		}},
	}
	if err := okf.WriteDoc(e.cfg.OKFDir, "episodes/"+epID+".md", meta, strings.Join(lines, "\n")); err != nil {
		return "", err
	}
	return epID, nil
}

// ---------------------------------------------------------------------------
// Phase 2: Spatial Reduce
// ---------------------------------------------------------------------------

func (e *Engine) qualifyingSpatialTerritories(pending []string, explicit []string, reduceAll bool) ([]string, error) {
	if len(explicit) > 0 {
		return canonicalizeList(explicit), nil
	}
	docs, err := store.ListDocs(filepath.Join(e.cfg.OKFDir, "episodes"))
	if err != nil {
		return nil, err
	}
	pendingSet := make(map[string]bool, len(pending))
	for _, p := range pending {
		pendingSet[p] = true
	}
	byTerr := make(map[string][]store.Doc)
	touched := make(map[string]bool)
	for _, d := range docs {
		if d.Meta.Type != "episode" {
			continue
		}
		for _, t := range d.Meta.Territories {
			slug := okf.CanonicalizeTerritory(t)
			if slug == "" {
				continue
			}
			byTerr[slug] = append(byTerr[slug], d)
			if pendingSet[d.Slug] {
				touched[slug] = true
			}
		}
	}
	candidates := touched
	if reduceAll {
		candidates = make(map[string]bool, len(byTerr))
		for k := range byTerr {
			candidates[k] = true
		}
	}
	var out []string
	for slug := range candidates {
		eps := byTerr[slug]
		hasDecision := false
		for _, ep := range eps {
			if strings.Contains(ep.Body, "## Decisions") {
				hasDecision = true
				break
			}
		}
		if len(eps) >= 2 || hasDecision {
			out = append(out, slug)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (e *Engine) runSpatialPhase(
	ctx context.Context,
	territories []string,
	pending []string,
	asOfISO, model, thinking string,
	reduceAll bool,
	workers int,
	dryRun bool,
	onProgress ProgressFunc,
) ([]string, error) {
	if len(territories) == 0 {
		return nil, nil
	}
	if e.cfg.LLM == nil {
		return nil, errors.New("llm client is not configured")
	}
	allEps, err := store.ListDocs(filepath.Join(e.cfg.OKFDir, "episodes"))
	if err != nil {
		return nil, err
	}
	sysPrompt, err := e.loadPromptForStep(StepSpatial, "spatial.md")
	if err != nil {
		return nil, err
	}
	skillsCat := ScanSkills(e.cfg.SkillsDir, e.cfg.BuiltinDir, e.cfg.PluginsDir, "")
	globalSkillNotes := CompactGlobalSkillContext(skillsCat)

	pendingSet := make(map[string]bool, len(pending))
	for _, p := range pending {
		pendingSet[p] = true
	}

	effWorkers := minInt(workers, len(territories))
	if effWorkers <= 0 {
		effWorkers = 1
	}
	var progressMu sync.Mutex
	emitSpatialProgress := func(ev ProgressEvent) {
		if onProgress == nil {
			return
		}
		progressMu.Lock()
		defer progressMu.Unlock()
		onProgress(ev)
	}
	emitSpatialProgress(ProgressEvent{
		Step:    StepSpatial,
		Status:  "running",
		Current: 0,
		Total:   len(territories),
		Message: fmt.Sprintf("Consolidating %d territories (workers=%d, model=%s, thinking=%s)", len(territories), effWorkers, model, thinking),
	})

	type spatialRes struct {
		slug     string
		parsed   map[string]any
		allEpIDs []string
		markers  []string
		err      error
	}
	jobs := make(chan string, len(territories))
	results := make(chan spatialRes, len(territories))
	for _, slug := range territories {
		jobs <- slug
	}
	close(jobs)

	var doneCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < effWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for slug := range jobs {
				atlasPath := filepath.Join(e.cfg.OKFDir, "atlas", slug+".md")
				priorBody := ""
				if _, body, err := okf.ReadDoc(atlasPath); err == nil {
					priorBody = body
				}
				var terrEps []store.Doc
				var epMarkers []string
				for _, d := range allEps {
					for _, t := range d.Meta.Territories {
						if okf.CanonicalizeTerritory(t) == slug {
							terrEps = append(terrEps, d)
							epMarkers = append(epMarkers, d.Meta.WorkspaceMarkers...)
							break
						}
					}
				}
				feedEps := terrEps
				if priorBody != "" && len(pendingSet) > 0 && !reduceAll {
					var filtered []store.Doc
					for _, d := range terrEps {
						if pendingSet[d.Slug] {
							filtered = append(filtered, d)
						}
					}
					if len(filtered) > 0 {
						feedEps = filtered
					} else if len(terrEps) > 4 {
						feedEps = terrEps[len(terrEps)-4:]
					}
				}

				parts := []string{"Project slug: " + slug}
				if hint := e.repoLayoutHint(slug); hint != "" {
					parts = append(parts, "Current files/directories on disk: "+hint)
				}
				if len(globalSkillNotes) > 0 {
					parts = append(parts, "", "## Installed Global Skills (do not duplicate in repo ADRs)")
					parts = append(parts, globalSkillNotes...)
				}
				if priorBody != "" {
					clipped := priorBody
					if len(clipped) > 12000 {
						clipped = clipped[:12000]
					}
					parts = append(parts, "", "## Existing N-1 Project Guide", clipped)
				}
				parts = append(parts, "", "## Episodes to Consolidate (chronological, newest last)")
				for _, d := range feedEps {
					parts = append(parts, episodeCompactDigest(d, 950))
				}

				resp, callErr := e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
					Model:             model,
					SystemInstruction: sysPrompt,
					Prompt:            strings.Join(parts, "\n\n"),
					Schema:            llm.SpatialSchema(),
					ThinkingLevel:     thinking,
					DryRun:            dryRun,
					OnRetry: func(attempt, maxRetries int, wait time.Duration, _ error) {
						emitSpatialProgress(ProgressEvent{
							Step:    StepSpatial,
							Status:  "running",
							Current: int(doneCount.Load()),
							Total:   len(territories),
							Message: fmt.Sprintf("Rate limited on %s; waiting %s before retry %d/%d", slug, wait.Round(time.Second), attempt, maxRetries),
						})
					},
				})
				n := int(doneCount.Add(1))
				msg := fmt.Sprintf("%d/%d updated atlas/%s.md", n, len(territories), slug)
				if callErr != nil {
					msg = fmt.Sprintf("%d/%d atlas/%s.md failed: %v", n, len(territories), slug, callErr)
				}
				emitSpatialProgress(ProgressEvent{
					Step:    StepSpatial,
					Status:  "running",
					Current: n,
					Total:   len(territories),
					Message: msg,
				})
				allIDs := make([]string, 0, len(terrEps))
				for _, d := range terrEps {
					allIDs = append(allIDs, d.Slug)
				}
				combined := append(strSliceField(resp.Data, "workspace_markers"), epMarkers...)
				results <- spatialRes{
					slug:     slug,
					parsed:   resp.Data,
					allEpIDs: allIDs,
					markers:  verifyRepoMarkers(e.resolveRepoDir(slug), slug, combined),
					err:      callErr,
				}
			}
		}()
	}
	wg.Wait()
	close(results)

	var updated []string
	var firstErr error
	for res := range results {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		if dryRun {
			continue
		}
		status := "active"
		if strings.ToLower(strField(res.parsed, "status")) == "archived" {
			status = "archived"
		}
		title := okf.SanitizeProse(strField(res.parsed, "title"))
		if title == "" {
			title = res.slug
		}
		desc := okf.CleanSummary(strField(res.parsed, "description"), 220)
		if desc == "" {
			desc = fmt.Sprintf("Architectural rules and traps for %s.", title)
		}
		whenToRead := okf.CleanTrigger(strField(res.parsed, "when_to_read"), 200)
		if whenToRead == "" {
			whenToRead = fmt.Sprintf("Modifying core packages, build/test pipelines, or interfaces in %s.", res.slug)
		}

		atlasRel := "atlas/" + res.slug + ".md"
		if status == "archived" {
			tail := res.allEpIDs
			if len(tail) > 5 {
				tail = tail[len(tail)-5:]
			}
			sources := make([]string, 0, len(tail))
			for _, id := range tail {
				sources = append(sources, "../episodes/"+id+".md")
			}
			meta := okf.CardMeta{
				Type:        "territory",
				Title:       title,
				Description: desc,
				Status:      "archived",
				Generated:   &okf.GeneratedInfo{At: asOfISO, By: "dream/spatial:" + model},
				Sources:     sources,
			}
			if err := okf.WriteDoc(e.cfg.OKFDir, atlasRel, meta, fmt.Sprintf("# %s (Archived)\n\n%s", title, desc)); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			updated = append(updated, res.slug)
			continue
		}

		decisions := sliceOfMaps(res.parsed["decisions"])
		if len(decisions) == 0 {
			continue
		}
		if len(decisions) > maxSpatialADRs {
			decisions = decisions[:maxSpatialADRs]
		}

		var citedEps []string
		citedSet := make(map[string]bool)
		var adrTitles []string
		bodyLines := []string{
			fmt.Sprintf("# %s", title),
			"",
			desc,
			"",
			fmt.Sprintf("- **Read when**: %s", whenToRead),
			"",
			"## Architectural Decisions and Traps",
		}
		for i, dec := range decisions {
			dTitle := okf.SanitizeProse(strField(dec, "title"))
			if dTitle == "" {
				dTitle = "Decision"
			}
			adrTitles = append(adrTitles, dTitle)
			var epLinks []string
			for _, rawID := range strSliceField(dec, "episode_ids") {
				if cleanID, ok := safeEpisodeExists(e.cfg.OKFDir, rawID); ok {
					epLinks = append(epLinks, fmt.Sprintf("[%s](../episodes/%s.md)", cleanID, cleanID))
					rel := "../episodes/" + cleanID + ".md"
					if !citedSet[rel] {
						citedSet[rel] = true
						citedEps = append(citedEps, rel)
					}
				}
			}
			scopeTxt := okf.SanitizeProse(strField(dec, "scope"))
			if scopeTxt == "" {
				scopeTxt = res.slug
			}
			metaLine := fmt.Sprintf("- **Scope**: `%s` | **Evidence**: `%s`", scopeTxt, okf.NormalizeEvidence(strField(dec, "evidence"), "direct"))
			if len(epLinks) > 0 {
				metaLine += " | **Provenance**: " + strings.Join(epLinks, ", ")
			}
			bodyLines = append(bodyLines,
				"",
				fmt.Sprintf("### %d. %s", i+1, dTitle),
				fmt.Sprintf("- **Rule**: %s", okf.SanitizeProse(strField(dec, "rule"))),
				fmt.Sprintf("- **Trap**: %s", okf.SanitizeProse(strField(dec, "trap"))),
				metaLine,
			)
		}

		markers := res.markers
		if len(markers) > 12 {
			markers = markers[:12]
		}
		meta := okf.CardMeta{
			Type:             "territory",
			Title:            title,
			Description:      desc,
			WhenToRead:       whenToRead,
			Status:           "active",
			WorkspaceMarkers: markers,
			ADRTitles:        adrTitles,
			Generated:        &okf.GeneratedInfo{At: asOfISO, By: "dream/spatial:" + model},
			Sources:          citedEps,
		}
		if err := okf.WriteDoc(e.cfg.OKFDir, atlasRel, meta, strings.Join(bodyLines, "\n")); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		updated = append(updated, res.slug)
	}

	sort.Strings(updated)
	return updated, firstErr
}

// ---------------------------------------------------------------------------
// Phase 3: Associative Reduce (4W1H schemas + lightweight PromotionNote)
// ---------------------------------------------------------------------------

func (e *Engine) selectRecentEpisodes(pending []string, asOf time.Time) ([]store.Doc, error) {
	allEps, err := store.ListDocs(filepath.Join(e.cfg.OKFDir, "episodes"))
	if err != nil {
		return nil, err
	}
	cutoff := asOf.AddDate(0, 0, -rolloverWindowDays)
	pendingSet := make(map[string]bool, len(pending))
	for _, p := range pending {
		pendingSet[p] = true
	}
	var out []store.Doc
	for _, d := range allEps {
		if d.Meta.Type != "episode" {
			continue
		}
		epDate := okf.EpisodeDateFromID(d.Slug, asOf)
		if pendingSet[d.Slug] || (!epDate.Before(cutoff) && !epDate.After(asOf)) {
			out = append(out, d)
		}
	}
	return out, nil
}

func (e *Engine) runAssociativePhase(
	ctx context.Context,
	state *State,
	asOf time.Time,
	asOfISO, model, thinking string,
	dryRun bool,
	onProgress ProgressFunc,
) ([]string, []string, error) {
	if e.cfg.LLM == nil {
		return nil, nil, errors.New("llm client is not configured")
	}
	recentEps, err := e.selectRecentEpisodes(state.PendingEpisodes, asOf)
	if err != nil {
		return nil, nil, err
	}
	if len(recentEps) == 0 {
		return nil, nil, nil
	}

	pendingSet := make(map[string]bool, len(state.PendingEpisodes))
	for _, p := range state.PendingEpisodes {
		pendingSet[p] = true
	}

	parts := []string{"As-of date: " + asOf.Format("2006-01-02")}
	atlasDocs, _ := store.ListDocs(filepath.Join(e.cfg.OKFDir, "atlas"))
	archivedAtlas := make(map[string]bool)
	var activeAtlas []store.Doc
	for _, d := range atlasDocs {
		if d.Meta.Status == "archived" {
			archivedAtlas[strings.ToLower(d.Slug)] = true
		} else if d.Meta.Status == "active" {
			activeAtlas = append(activeAtlas, d)
		}
	}
	if len(activeAtlas) > 0 {
		parts = append(parts, "", "## Active N-1 Spatial Guides")
		for _, d := range activeAtlas {
			adrs := d.Meta.ADRTitles
			if len(adrs) > 8 {
				adrs = adrs[:8]
			}
			info := strings.Join(adrs, "; ")
			if info == "" {
				info = d.Meta.Description
			}
			parts = append(parts, fmt.Sprintf("- `%s` (%s): %s", d.Slug, d.Meta.Title, info))
		}
	}

	allInsights, _ := store.ListDocs(filepath.Join(e.cfg.OKFDir, "insights"))
	var schemaDocs []store.Doc
	for _, d := range allInsights {
		if strings.ToLower(strings.TrimSpace(d.Meta.Origin)) != "external" {
			schemaDocs = append(schemaDocs, d)
		}
	}
	if len(schemaDocs) > 0 {
		parts = append(parts, "", "## Active N-1 Cross-Project Playbooks")
		for _, d := range schemaDocs {
			evIDs := make([]string, 0, len(d.Meta.EvidenceEvents))
			for _, ev := range d.Meta.EvidenceEvents {
				evIDs = append(evIDs, ev.Episode)
			}
			if len(evIDs) > 8 {
				evIDs = evIDs[len(evIDs)-8:]
			}
			parts = append(parts, fmt.Sprintf(
				"- `%s` (`%d pts`, territories: %s, episodes: %s): %s: %s",
				d.Slug, d.Meta.Score, strings.Join(d.Meta.Territories, ", "),
				strings.Join(evIDs, ", "), d.Meta.Title, d.Meta.Description,
			))
		}
	}

	graveDocs, _ := store.ListDocs(filepath.Join(e.cfg.OKFDir, "graveyard"))
	if len(graveDocs) > 0 {
		parts = append(parts, "", "## Retired Graveyard Playbooks (reuse exact slug if fresh evidence revives one)")
		for _, d := range graveDocs {
			parts = append(parts, fmt.Sprintf("- `%s`: %s", d.Slug, d.Meta.Title))
		}
	}

	parts = append(parts, "", "## Recent Episode Digests (8-day roll-over window)")
	epBlobs := make([]string, 0, len(recentEps))
	for _, d := range recentEps {
		tag := ""
		if pendingSet[d.Slug] {
			tag = "[NEW] "
		}
		parts = append(parts, tag+episodeCompactDigest(d, 750))
		epBlobs = append(epBlobs, d.Meta.Description+"\n"+d.Body)
	}

	skillsCat := ScanSkills(e.cfg.SkillsDir, e.cfg.BuiltinDir, e.cfg.PluginsDir, strings.Join(parts, "\n"))
	excludeSkills := make(map[string]struct{})
	for _, s := range skillsCat.BuiltinAliases {
		excludeSkills[s] = struct{}{}
	}
	for _, s := range skillsCat.Installed {
		excludeSkills[okf.Slugify(s, 64)] = struct{}{}
	}
	epRefSkills := ExtractEpisodeReferencedSkills(epBlobs, excludeSkills)

	var builtinLines, installedLines []string
	for _, k := range skillsCat.Builtin {
		if v := skillsCat.BuiltinSummaries[k]; v != "" {
			builtinLines = append(builtinLines, fmt.Sprintf("  - `%s`: %s", k, v))
		} else {
			builtinLines = append(builtinLines, fmt.Sprintf("  - `%s`", k))
		}
	}
	for _, k := range skillsCat.Installed {
		if v := skillsCat.InstalledSummaries[k]; v != "" {
			installedLines = append(installedLines, fmt.Sprintf("  - `%s`: %s", k, v))
		} else {
			installedLines = append(installedLines, fmt.Sprintf("  - `%s`", k))
		}
	}
	if len(builtinLines) == 0 {
		builtinLines = []string{"  - none"}
	}
	if len(installedLines) == 0 {
		installedLines = []string{"  - none"}
	}
	epRefLine := "none"
	if len(epRefSkills) > 0 {
		quoted := make([]string, 0, len(epRefSkills))
		for _, s := range epRefSkills {
			quoted = append(quoted, "`"+s+"`")
		}
		epRefLine = strings.Join(quoted, ", ")
	}
	dismissedKeys := make([]string, 0, len(state.DismissedPromotions))
	for k := range state.DismissedPromotions {
		dismissedKeys = append(dismissedKeys, k)
	}
	sort.Strings(dismissedKeys)
	dismissedLine := "none"
	if len(dismissedKeys) > 0 {
		dismissedLine = strings.Join(dismissedKeys, ", ")
	}

	parts = append(parts,
		"",
		"## Portable Skills Catalog and Dismissed Promotions",
		"1. Built-In Host Skills (uneditable; never target with skill_update or shadow new_skill):",
	)
	parts = append(parts, builtinLines...)
	parts = append(parts, "2. Installed Local & Plugin Skills (editable via skill_update -> skill:<name>):")
	parts = append(parts, installedLines...)
	parts = append(parts,
		"3. Episode-Referenced Skills: "+epRefLine,
		"Dismissed Promotion Slugs: "+dismissedLine,
	)

	sysPrompt, err := e.loadPromptForStep(StepAssociative, "associative.md")
	if err != nil {
		return nil, nil, err
	}
	resp, err := e.cfg.LLM.GenerateJSON(ctx, llm.JSONRequest{
		Model:             model,
		SystemInstruction: sysPrompt,
		Prompt:            strings.Join(parts, "\n"),
		Schema:            llm.AssociativeSchema(),
		ThinkingLevel:     thinking,
		DryRun:            dryRun,
		OnRetry:           retryProgressFn(nil, onProgress, StepAssociative, "associative insights"),
	})
	if err != nil {
		return nil, nil, err
	}
	if dryRun {
		return nil, nil, nil
	}

	allEpDocs, _ := store.ListDocs(filepath.Join(e.cfg.OKFDir, "episodes"))
	validEps := make(map[string]bool, len(allEpDocs))
	for _, d := range allEpDocs {
		validEps[d.Slug] = true
	}
	recentEpSet := make(map[string]bool, len(recentEps))
	for _, d := range recentEps {
		recentEpSet[d.Slug] = true
	}

	var upserted, retired []string

	// 1. Disconfirmations (-40 pts each)
	for _, dis := range sliceOfMaps(resp.Data["disconfirmations"]) {
		slug := okf.Slugify(strField(dis, "slug"), 64)
		epID := strings.TrimSuffix(strings.TrimSpace(strField(dis, "episode_id")), ".md")
		schemaPath := filepath.Join(e.cfg.OKFDir, "insights", slug+".md")
		if slug == "" || !validEps[epID] || !isRegularFile(schemaPath) {
			continue
		}
		meta, body, err := okf.ReadDoc(schemaPath)
		if err != nil {
			continue
		}
		events := score.EventsFromOKF(meta.EvidenceEvents, asOf)
		already := false
		for _, ev := range events {
			if ev.EpisodeID == epID && ev.Disconfirmed {
				already = true
				break
			}
		}
		if !already {
			reason := okf.SanitizeProse(strField(dis, "reason"))
			if reason == "" {
				reason = "Disconfirmed by newer architecture."
			}
			events = append(events, score.Event{
				EpisodeID:    epID,
				ObservedDate: okf.EpisodeDateFromID(epID, asOf),
				Evidence:     "direct",
				Territory:    okf.CanonicalizeTerritory(firstNonEmptyStr(strField(dis, "territory"), "general")),
				Disconfirmed: true,
				Takeaway:     reason,
			})
		}
		scored := score.Compute(events, asOf)
		if scored.Score <= 0 {
			if moved, _ := store.MoveToGraveyard(e.cfg.OKFDir, slug, "Disconfirmed to 0 pts by "+epID, asOfISO); moved {
				retired = append(retired, slug)
			}
		} else {
			meta.EvidenceEvents = score.ToOKFEvents(events)
			meta.Score = scored.Score
			if scored.Score < score.ActiveThreshold {
				meta.Status = "draft"
			} else {
				meta.Status = "active"
			}
			_ = okf.WriteDoc(e.cfg.OKFDir, "insights/"+slug+".md", meta, body)
		}
	}

	// 2. Inline pruning / supersession
	for _, ret := range sliceOfMaps(resp.Data["retire_slugs"]) {
		slug := okf.Slugify(strField(ret, "slug"), 64)
		if slug == "" {
			continue
		}
		reason := okf.SanitizeProse(strField(ret, "reason"))
		if reason == "" {
			reason = "Retired during associative reduce"
		}
		if sup := okf.Slugify(strField(ret, "superseded_by"), 64); sup != "" {
			reason = fmt.Sprintf("%s (superseded by %s)", reason, sup)
		}
		if moved, _ := store.MoveToGraveyard(e.cfg.OKFDir, slug, reason, asOfISO); moved {
			retired = append(retired, slug)
		}
	}

	// 3. Upsert 4W1H schemas
	for _, pat := range sliceOfMaps(resp.Data["patterns"]) {
		slug := okf.Slugify(firstNonEmptyStr(strField(pat, "slug"), strField(pat, "title")), 64)
		if slug == "" {
			continue
		}
		schemaPath := filepath.Join(e.cfg.OKFDir, "insights", slug+".md")
		gravePath := filepath.Join(e.cfg.OKFDir, "graveyard", slug+".md")
		var priorMeta okf.CardMeta
		if isRegularFile(schemaPath) {
			priorMeta, _, _ = okf.ReadDoc(schemaPath)
		} else if isRegularFile(gravePath) {
			priorMeta, _, _ = okf.ReadDoc(gravePath)
		}

		type evKey struct {
			epID string
			dis  bool
		}
		merged := make(map[evKey]score.Event)
		for _, ev := range score.EventsFromOKF(priorMeta.EvidenceEvents, asOf) {
			if recentEpSet[ev.EpisodeID] && !ev.Disconfirmed {
				continue
			}
			ev.Territory = okf.CanonicalizeTerritory(ev.Territory)
			merged[evKey{ev.EpisodeID, ev.Disconfirmed}] = ev
		}
		for _, rc := range sliceOfMaps(pat["receipts"]) {
			epID := strings.TrimSuffix(strings.TrimSpace(strField(rc, "episode_id")), ".md")
			if !validEps[epID] {
				continue
			}
			disconf := boolField(rc, "disconfirmed")
			merged[evKey{epID, disconf}] = score.Event{
				EpisodeID:    epID,
				ObservedDate: okf.EpisodeDateFromID(epID, asOf),
				Evidence:     okf.NormalizeEvidence(strField(rc, "evidence"), "direct"),
				Territory:    okf.CanonicalizeTerritory(firstNonEmptyStr(strField(rc, "territory"), "general")),
				Disconfirmed: disconf,
				Takeaway:     okf.SanitizeProse(strField(rc, "takeaway")),
			}
		}

		events := make([]score.Event, 0, len(merged))
		distinctEps := make(map[string]bool)
		distinctSessions := make(map[string]bool)
		directTerrsSet := make(map[string]bool)
		directFamilies := make(map[string]bool)
		for _, ev := range merged {
			events = append(events, ev)
			if !ev.Disconfirmed {
				distinctEps[ev.EpisodeID] = true
				sess := ev.EpisodeID
				if parts := strings.Split(ev.EpisodeID, "_"); len(parts) >= 2 {
					sess = parts[1]
				}
				distinctSessions[sess] = true
				if ev.Evidence == "direct" && ev.Territory != "" && !archivedAtlas[strings.ToLower(ev.Territory)] {
					directTerrsSet[ev.Territory] = true
					directFamilies[territoryFamily(ev.Territory)] = true
				}
			}
		}

		// Require genuine cross-session AND cross-codebase direct evidence.
		if len(distinctSessions) < 2 || len(directFamilies) < 2 {
			if isRegularFile(schemaPath) {
				if moved, _ := store.MoveToGraveyard(e.cfg.OKFDir, slug, "Single-project or single-session scope (belongs in project atlas)", asOfISO); moved {
					retired = append(retired, slug)
				}
			}
			continue
		}

		scored := score.Compute(events, asOf)
		if scored.Score <= 0 {
			if isRegularFile(schemaPath) {
				if moved, _ := store.MoveToGraveyard(e.cfg.OKFDir, slug, "Score decayed to 0 pts after update", asOfISO); moved {
					retired = append(retired, slug)
				}
			}
			continue
		}

		if isRegularFile(gravePath) {
			if r, err := fsutil.OpenRoot(e.cfg.OKFDir); err == nil {
				_ = r.Remove(filepath.Join("graveyard", slug+".md"))
				_ = r.Close()
			}
		}

		title := okf.SanitizeProse(firstNonEmptyStr(strField(pat, "title"), slug))
		desc := okf.CleanSummary(firstNonEmptyStr(strField(pat, "description"), strField(pat, "summary"), title), 220)
		whenToRead := okf.CleanTrigger(firstNonEmptyStr(strField(pat, "when_to_read"), fmt.Sprintf("Working on tasks related to %s.", title)), 200)
		summaryTxt := okf.SanitizeProse(firstNonEmptyStr(strField(pat, "summary"), desc))
		traps := sanitizeSlice(strSliceField(pat, "traps"))
		playbook := sanitizeSlice(strSliceField(pat, "playbook"))
		boundaries := okf.SanitizeProse(strField(pat, "boundaries"))

		terrs := sortedBoolKeys(directTerrsSet)
		tags := slugifyList(strSliceField(pat, "tags"))
		sources := make([]string, 0, len(distinctEps))
		for epID := range distinctEps {
			sources = append(sources, "../episodes/"+epID+".md")
		}
		sort.Strings(sources)

		// Lightweight PromotionNote on >=100pt schemas (NO 6-state machine).
		var promoNote *okf.PromotionNote
		if priorMeta.Promotion != nil && (priorMeta.Promotion.Dismissed || priorMeta.Promotion.GraduatedAs != "") {
			cp := *priorMeta.Promotion
			promoNote = &cp
		} else if _, isDismissed := state.DismissedPromotions[slug]; isDismissed {
			promoNote = &okf.PromotionNote{Dismissed: true, DismissReason: "dismissed"}
		} else if scored.Score >= score.PromotionThreshold {
			if pin, ok := pat["promotion"].(map[string]any); ok {
				eligible := boolField(pin, "eligible") && !boolField(pin, "covered_by_builtin_skill")
				targetType := strings.TrimSpace(strField(pin, "target_type"))
				if eligible && targetType != "" && targetType != "none" && len(distinctEps) >= 3 {
					promoNote = &okf.PromotionNote{
						Title:          okf.SanitizeProse(firstNonEmptyStr(strField(pin, "title"), title)),
						TargetType:     targetType,
						TargetLocation: okf.SanitizeProse(strField(pin, "target_location")),
						Rationale:      okf.SanitizeProse(firstNonEmptyStr(strField(pin, "rationale"), desc)),
						ProposedChange: okf.SanitizeProse(strField(pin, "proposed_change")),
						Feasibility:    okf.SanitizeProse(strField(pin, "feasibility_check")),
						NotedAt:        asOfISO,
					}
				}
			}
		}

		status := "draft"
		if scored.Score >= score.ActiveThreshold {
			status = "active"
		}

		bodyLines := []string{
			fmt.Sprintf("# %s", title),
			"",
			summaryTxt,
			"",
			fmt.Sprintf("- **Read when**: %s", whenToRead),
			fmt.Sprintf("- **Signal**: `%d pts` (`%s`) | **Projects**: %s", scored.Score, status, strings.Join(terrs, ", ")),
		}
		if len(traps) > 0 {
			bodyLines = append(bodyLines, "", "## Traps")
			for _, t := range traps {
				bodyLines = append(bodyLines, "- "+t)
			}
		}
		if len(playbook) > 0 {
			bodyLines = append(bodyLines, "", "## Playbook")
			for _, p := range playbook {
				bodyLines = append(bodyLines, "- "+p)
			}
		}
		if boundaries != "" {
			bodyLines = append(bodyLines, "", "## Boundaries", boundaries)
		}

		meta := okf.CardMeta{
			Type:           "insight",
			Origin:         "internal",
			Title:          title,
			Description:    desc,
			WhenToRead:     whenToRead,
			Status:         status,
			Score:          scored.Score,
			Territories:    terrs,
			Tags:           tags,
			EvidenceEvents: score.ToOKFEvents(events),
			Promotion:      promoNote,
			Generated:      &okf.GeneratedInfo{At: asOfISO, By: "dream/associative:" + model},
			Sources:        sources,
		}
		if err := okf.WriteDoc(e.cfg.OKFDir, "insights/"+slug+".md", meta, strings.Join(bodyLines, "\n")); err != nil {
			return upserted, retired, err
		}
		upserted = append(upserted, slug)
	}

	sort.Strings(upserted)
	sort.Strings(retired)
	return upserted, retired, nil
}

// ---------------------------------------------------------------------------
// Phase 4 (Diamond 2): Research Gate -> Collapsed Tier 1 / Tier 2 -> Synthesis
// ---------------------------------------------------------------------------

type researchOutcome struct {
	leads        int
	deepResearch int
	upserted     []string
	skipped      int
	skipReason   string
}

func (e *Engine) runStagedResearchDiamond(
	ctx context.Context,
	pipeCfg PipelineConfig,
	pending []string,
	asOf time.Time,
	asOfISO string,
	opts RunOpts,
	resolveStepModel func(StepConfig) string,
	resolveStepThinking func(StepConfig) string,
	runID, startedAt string,
	onProgress ProgressFunc,
) (researchOutcome, error) {
	gateStep, _ := pipeCfg.Step(StepResearchGate)
	searchStep, _ := pipeCfg.Step(StepResearchSearch)
	deepStep, _ := pipeCfg.Step(StepResearchDeep)
	consStep, _ := pipeCfg.Step(StepConsolidate)

	recordStep := func(stepID string, start time.Time, summary string, err error) {
		if opts.DryRun {
			return
		}
		lr := StepLastRun{
			At:         time.Now().UTC().Format(time.RFC3339),
			DurationMS: time.Since(start).Milliseconds(),
			Status:     "ok",
			Summary:    summary,
		}
		if err != nil {
			lr.Status = "error"
			lr.Error = err.Error()
		}
		_ = UpdateStepLastRun(e.cfg.OKFDir, stepID, lr)
	}

	// Stage 1: Research Gate
	gateStart := time.Now()
	e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
		Step: StepResearchGate, Status: "running", Message: "Running Open-Box Research Gate (Diamond 2)",
	})
	maxLeads := gateStep.Cap
	if maxLeads <= 0 {
		maxLeads = MaxResearchLeads
	}
	stageState, gateErr := e.runResearchGateStep(
		ctx, gateStep, pending, asOf, asOfISO,
		resolveStepModel(gateStep), resolveStepThinking(gateStep), maxLeads, opts.DryRun, onProgress,
	)
	recordStep(StepResearchGate, gateStart, fmt.Sprintf("gated %d lead(s)", len(stageState.Leads)), gateErr)
	if gateErr != nil {
		e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
			Step: StepResearchGate, Status: "failed", Error: gateErr.Error(),
		})
		return researchOutcome{}, gateErr
	}

	out := researchOutcome{
		leads:      len(stageState.Leads),
		skipReason: stageState.SkipReason,
	}

	// Stage 2: Grounded Search (if leads exist and step is scheduled or ResearchOnly)
	if len(stageState.Leads) > 0 && (opts.ResearchOnly || StepScheduledFor(searchStep, asOf)) {
		searchStart := time.Now()
		e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
			Step: StepResearchSearch, Status: "running", Message: "Running grounded web search sweep",
		})
		workers := opts.Workers
		if workers <= 0 {
			workers = searchStep.Workers
		}
		if workers <= 0 {
			workers = 3
		}
		n, searchErr := e.runResearchSearchStep(
			ctx, searchStep, resolveStepModel(searchStep), resolveStepThinking(searchStep), workers, opts.DryRun, onProgress,
		)
		recordStep(StepResearchSearch, searchStart, fmt.Sprintf("swept %d search lead(s)", n), searchErr)
		if searchErr != nil {
			e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
				Step: StepResearchSearch, Status: "failed", Error: searchErr.Error(),
			})
			return out, searchErr
		}
	}

	// Stage 3: Deep Research (if leads exist, scheduled or ResearchOnly, and cap > 0)
	capDR := deepStep.Cap
	if capDR <= 0 {
		capDR = DefaultMaxDeepResearch
	}
	if !StepScheduledFor(deepStep, asOf) && !opts.ResearchOnly {
		capDR = 0
	}
	if opts.MaxDeepResearch > 0 {
		capDR = opts.MaxDeepResearch
	} else if opts.MaxDeepResearch < 0 {
		capDR = 0
	}
	if len(stageState.Leads) > 0 && capDR > 0 {
		deepStart := time.Now()
		e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
			Step: StepResearchDeep, Status: "running", Message: "Running Deep Research agent",
		})
		agent := firstNonEmptyStr(opts.DeepResearchAgent, deepStep.Model, llm.DefaultDeepResearchAgent())
		workers := opts.Workers
		if workers <= 0 {
			workers = deepStep.Workers
		}
		if workers <= 0 {
			workers = 2
		}
		n, deepErr := e.runResearchDeepStep(ctx, deepStep, agent, workers, capDR, opts.DryRun, onProgress)
		out.deepResearch = n
		recordStep(StepResearchDeep, deepStart, fmt.Sprintf("completed %d deep research run(s)", n), deepErr)
		if deepErr != nil {
			e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
				Step: StepResearchDeep, Status: "failed", Error: deepErr.Error(),
			})
			return out, deepErr
		}
	}

	// Stage 4: Final Consolidation
	if opts.ResearchOnly || StepScheduledFor(consStep, asOf) {
		consStart := time.Now()
		e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
			Step: StepConsolidate, Status: "running", Message: "Consolidating memory bundle and staged insights",
		})
		upserted, skipped, consErr := e.runConsolidateStep(
			ctx, consStep, asOfISO, resolveStepModel(consStep), resolveStepThinking(consStep), true, opts.DryRun, onProgress,
		)
		out.upserted = upserted
		out.skipped = skipped
		if consErr == nil && !opts.DryRun {
			if _, err := store.RenderBundleViews(e.cfg.OKFDir, true); err != nil {
				consErr = err
			}
		}
		recordStep(StepConsolidate, consStart, fmt.Sprintf("consolidated bundle (%d new insights, %d skipped)", len(upserted), skipped), consErr)
		if consErr != nil {
			e.emitProgress(runID, startedAt, opts.DryRun, onProgress, ProgressEvent{
				Step: StepConsolidate, Status: "failed", Error: consErr.Error(),
			})
			return out, consErr
		}
	}

	return out, nil
}

// ---------------------------------------------------------------------------
// Pass-through methods for CLI and MCP
// ---------------------------------------------------------------------------

// ListCards lists OKF cards for CLI and visualizer views.
func (e *Engine) ListCards(kind, territory string, limit int) ([]store.CardSummary, error) {
	return store.ListCards(e.cfg.OKFDir, kind, territory, limit)
}

// ReadCard reads a single OKF card path-jailed inside OKFDir.
func (e *Engine) ReadCard(relPath string) (store.CardDetail, error) {
	return store.ReadCard(e.cfg.OKFDir, relPath)
}

// ReviveCard revives a graveyard card under .dream.lock and re-renders bundle views.
func (e *Engine) ReviveCard(slug, asOfISO string, boostDate *time.Time) (string, error) {
	unlock, err := e.lockBundle()
	if err != nil {
		return "", err
	}
	defer func() { _ = unlock() }()
	if asOfISO == "" {
		asOfISO = time.Now().UTC().Format(time.RFC3339)
	}
	dest, err := store.ReviveFromGraveyard(e.cfg.OKFDir, slug, asOfISO, boostDate)
	if err != nil {
		return "", err
	}
	_, _ = store.RenderBundleViews(e.cfg.OKFDir, true)
	return dest, nil
}

// DeleteCard moves an active card to graveyard/ or permanently deletes a graveyard card.
func (e *Engine) DeleteCard(relPath string) (bool, error) {
	unlock, err := e.lockBundle()
	if err != nil {
		return false, err
	}
	defer func() { _ = unlock() }()
	return store.DeleteCard(e.cfg.OKFDir, relPath, time.Now().UTC().Format(time.RFC3339))
}

// DeleteAllCards moves all cards in kind to graveyard/ or permanently empties graveyard/.
func (e *Engine) DeleteAllCards(kind string) (int, bool, error) {
	unlock, err := e.lockBundle()
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = unlock() }()
	return store.DeleteAllInLayer(e.cfg.OKFDir, kind, time.Now().UTC().Format(time.RFC3339))
}

func (e *Engine) loadPromptForStep(stepID, defaultFile string) (string, error) {
	if pipeCfg, err := LoadPipelineConfig(e.cfg.OKFDir); err == nil {
		if sc, ok := pipeCfg.Step(stepID); ok && strings.TrimSpace(sc.Prompt) != "" {
			return strings.TrimSpace(sc.Prompt), nil
		}
	}
	return prompts.Load(defaultFile)
}

// Recall searches active atlas, schemas, and discoveries.
func (e *Engine) Recall(query, territory string, showAll bool) (store.RecallResult, error) {
	return store.Recall(e.cfg.OKFDir, query, territory, showAll)
}

// Trace follows provenance links for a card target.
func (e *Engine) Trace(target string, includeRaw bool) (string, error) {
	return store.Trace(e.cfg.OKFDir, target, includeRaw, e.cfg.BrainDir)
}

// Stats optionally harvests telemetry (using .telemetry.lock) and summarizes usage.
func (e *Engine) Stats(days int, harvest bool) (telemetry.Summary, string, error) {
	if harvest {
		_, _ = telemetry.Harvest(e.cfg.OKFDir, e.cfg.BrainDir)
	}
	sum, err := telemetry.Summarize(e.cfg.OKFDir, days)
	if err != nil {
		return telemetry.Summary{}, "", err
	}
	return sum, telemetry.FormatReport(sum), nil
}

// Status returns a snapshot of bundle counts, state, routine config, and run state.
func (e *Engine) Status() (StatusSummary, error) {
	manifest, err := store.BuildManifest(e.cfg.OKFDir)
	if err != nil {
		return StatusSummary{}, err
	}
	st, err := LoadState(e.cfg.OKFDir)
	if err != nil {
		return StatusSummary{}, err
	}
	pipe, err := LoadPipelineConfig(e.cfg.OKFDir)
	if err != nil {
		return StatusSummary{}, err
	}
	rs, err := LoadRunState(e.cfg.OKFDir)
	if err != nil {
		return StatusSummary{}, err
	}
	return StatusSummary{
		OKFDir:          e.cfg.OKFDir,
		LastRunAt:       st.LastRunAt,
		PendingEpisodes: len(st.PendingEpisodes),
		AtlasCount:      len(manifest.Atlas),
		InsightCount:    len(manifest.Insights),
		GraveyardCount:  manifest.GraveyardCount,
		Pipeline:        pipe,
		RunState:        rs,
	}, nil
}

// GetRoutine returns the persisted pipeline.json configuration.
func (e *Engine) GetRoutine() (PipelineConfig, error) {
	return LoadPipelineConfig(e.cfg.OKFDir)
}

// SaveRoutine validates and persists pipeline.json.
func (e *Engine) SaveRoutine(cfg PipelineConfig) error {
	if err := store.EnsureBundle(e.cfg.OKFDir); err != nil {
		return err
	}
	return SavePipelineConfig(e.cfg.OKFDir, cfg)
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

func parseAsOf(raw string) (time.Time, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		now := time.Now().UTC()
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC), now.Format(time.RFC3339), nil
	}
	if len(s) == 10 {
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			return time.Time{}, "", fmt.Errorf("invalid as-of date %q: %w", raw, err)
		}
		return d.UTC(), s + "T23:59:59Z", nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("invalid as-of timestamp %q: %w", raw, err)
	}
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC), u.Format(time.RFC3339), nil
}

func episodeCompactDigest(doc store.Doc, maxChars int) string {
	ev := okf.NormalizeEvidence(doc.Meta.Evidence, "direct")
	sal := doc.Meta.Salience
	if sal == "" {
		sal = "notable"
	}
	title := doc.Meta.Title
	if title == "" {
		title = doc.Slug
	}
	lines := []string{
		fmt.Sprintf("### %s (%s | %s | %s): %s", doc.Slug, strings.Join(doc.Meta.Territories, ", "), ev, sal, title),
		"Summary: " + doc.Meta.Description,
	}
	keepPrefixes := []string{"## Goal", "## Obstacles", "## Resolution", "## Decisions", "## Hard Labor and Fix", "## Dead Ends and Mistakes"}
	capture := false
	var snippet []string
	for _, ln := range strings.Split(doc.Body, "\n") {
		if strings.HasPrefix(ln, "## ") {
			capture = false
			for _, p := range keepPrefixes {
				if strings.HasPrefix(ln, p) {
					capture = true
					break
				}
			}
			if capture {
				snippet = append(snippet, ln)
			}
			continue
		}
		if strings.HasPrefix(ln, "- **Goal**:") {
			snippet = append(snippet, ln)
		} else if capture && strings.TrimSpace(ln) != "" {
			snippet = append(snippet, strings.TrimSpace(ln))
		}
	}
	joined := strings.Join(snippet, "\n")
	if len(joined) > maxChars {
		joined = joined[:maxChars]
		if idx := strings.LastIndex(joined, "\n"); idx > 0 {
			joined = joined[:idx]
		}
		joined += "\n..."
	}
	if joined != "" {
		lines = append(lines, joined)
	}
	return strings.Join(lines, "\n")
}

func (e *Engine) resolveRepoDir(slug string) string {
	for _, base := range []string{e.cfg.ProjectsDir, e.cfg.PluginsDir} {
		if base == "" {
			continue
		}
		direct := filepath.Join(base, slug)
		if info, err := os.Stat(direct); err == nil && info.IsDir() {
			return direct
		}
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if ent.IsDir() && okf.CanonicalizeTerritory(ent.Name()) == slug {
				return filepath.Join(base, ent.Name())
			}
		}
	}
	return ""
}

func (e *Engine) repoLayoutHint(slug string) string {
	repoDir := e.resolveRepoDir(slug)
	if repoDir == "" {
		return ""
	}
	entries, err := os.ReadDir(repoDir)
	if err != nil {
		return ""
	}
	var names []string
	for _, ent := range entries {
		n := ent.Name()
		if strings.HasPrefix(n, ".") || n == "node_modules" || n == "__pycache__" || n == "dist" || n == "vendor" {
			continue
		}
		if ent.IsDir() {
			names = append(names, n+"/")
		} else {
			names = append(names, n)
		}
		if len(names) >= 40 {
			break
		}
	}
	return strings.Join(names, ", ")
}

func verifyRepoMarkers(repoDir, slug string, candidates []string) []string {
	var verified []string
	seen := make(map[string]bool)
	for _, raw := range candidates {
		m := strings.TrimRight(strings.TrimSpace(raw), "/")
		if m == "" || strings.HasPrefix(m, ".") || strings.HasPrefix(m, "~") || filepath.IsAbs(m) {
			continue
		}
		if !okf.IsValidWorkspaceMarker(m, slug, nil) {
			continue
		}
		low := strings.ToLower(m)
		if seen[low] {
			continue
		}
		if repoDir != "" {
			if _, err := os.Stat(filepath.Join(repoDir, m)); err != nil {
				continue
			}
		}
		seen[low] = true
		verified = append(verified, m)
	}
	sort.Slice(verified, func(i, j int) bool {
		si := strings.Contains(verified[i], "/")
		sj := strings.Contains(verified[j], "/")
		if si != sj {
			return si
		}
		return verified[i] < verified[j]
	})
	if len(verified) > 10 {
		verified = verified[:10]
	}
	return verified
}

func safeEpisodeExists(root, rawID string) (string, bool) {
	clean := strings.TrimSuffix(strings.TrimSpace(rawID), ".md")
	if clean == "" || strings.Contains(clean, "..") || !safeEpisodeIDRe.MatchString(clean) {
		return "", false
	}
	if !isRegularFile(filepath.Join(root, "episodes", clean+".md")) {
		return "", false
	}
	return clean, true
}

func territoryFamily(slug string) string {
	s := okf.CanonicalizeTerritory(slug)
	if idx := strings.IndexAny(s, "-_"); idx > 0 {
		prefix := s[:idx]
		if len(prefix) >= 3 {
			return prefix
		}
	}
	return s
}

func isSafeHTTPURL(u string) bool {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return false
	}
	return !strings.ContainsAny(u, " \t\r\n)<>\"'")
}

func normalizeProofTier(raw, fallback string) string {
	v := strings.ToUpper(strings.TrimSpace(raw))
	if validProofTiers[v] {
		return v
	}
	if validProofTiers[fallback] {
		return fallback
	}
	return "T2"
}

func sanitizeExternalSources(rawSources []map[string]any, citations []llm.Citation, retrievedAt string) []okf.ExternalSource {
	var out []okf.ExternalSource
	seen := make(map[string]bool)
	for _, item := range rawSources {
		u := strings.TrimSpace(strField(item, "url"))
		if !isSafeHTTPURL(u) || seen[u] {
			continue
		}
		seen[u] = true
		title := okf.SanitizeProse(firstNonEmptyStr(strField(item, "title"), u))
		if len(title) > 140 {
			title = title[:140]
		}
		out = append(out, okf.ExternalSource{
			URL:         u,
			Title:       title,
			Tier:        normalizeProofTier(strField(item, "tier"), "T2"),
			RetrievedAt: retrievedAt,
		})
		if len(out) >= 6 {
			return out
		}
	}
	if len(out) == 0 {
		for _, c := range citations {
			u := strings.TrimSpace(c.URL)
			if !isSafeHTTPURL(u) || seen[u] {
				continue
			}
			seen[u] = true
			title := okf.SanitizeProse(firstNonEmptyStr(c.Title, u))
			if len(title) > 140 {
				title = title[:140]
			}
			out = append(out, okf.ExternalSource{
				URL:         u,
				Title:       title,
				Tier:        "T2",
				RetrievedAt: retrievedAt,
			})
			if len(out) >= 6 {
				break
			}
		}
	}
	return out
}

func formatCitationBlock(citations []llm.Citation) string {
	if len(citations) == 0 {
		return "(none)"
	}
	limit := len(citations)
	if limit > 20 {
		limit = 20
	}
	lines := make([]string, 0, limit)
	for _, c := range citations[:limit] {
		title := firstNonEmptyStr(c.Title, c.URL)
		lines = append(lines, fmt.Sprintf("- %s: %s", title, c.URL))
	}
	return strings.Join(lines, "\n")
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func boolField(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	if v, ok := m[key].(bool); ok {
		return v
	}
	return false
}

func strSliceField(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	raw, ok := m[key].([]any)
	if !ok {
		if ss, ok := m[key].([]string); ok {
			return ss
		}
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func sliceOfMaps(raw any) []map[string]any {
	arr, ok := raw.([]any)
	if !ok {
		if ms, ok := raw.([]map[string]any); ok {
			return ms
		}
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func canonicalizeList(in []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, s := range in {
		c := okf.CanonicalizeTerritory(s)
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

func slugifyList(in []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, s := range in {
		c := okf.Slugify(s, 64)
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

func cleanMarkerList(in []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, s := range in {
		m := strings.TrimRight(strings.TrimSpace(s), "/")
		if m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

func sanitizeSlice(in []string) []string {
	var out []string
	for _, s := range in {
		if c := okf.SanitizeProse(s); c != "" {
			out = append(out, c)
		}
	}
	return out
}

func sortedBoolKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
