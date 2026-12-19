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

// Package engine implements the Dream tri-memory Map-Reduce consolidation
// engine, Double-Diamond research pipeline, and routine configuration.
package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/prompts"
)

const (
	StepMap            = "map"
	StepSpatial        = "spatial"
	StepAssociative    = "associative"
	StepResearchGate   = "research_gate"
	StepResearchSearch = "research_search"
	StepResearchDeep   = "research_deep"
	StepConsolidate    = "consolidate"

	// StepResearch is a legacy combined alias kept for CLI/pipeline.json compatibility.
	StepResearch = "research"

	DefaultMaxDeepResearch = 2
	MaxResearchLeads       = 3
)

var (
	orderedStepIDs = []string{
		StepMap,
		StepSpatial,
		StepAssociative,
		StepResearchGate,
		StepResearchSearch,
		StepResearchDeep,
		StepConsolidate,
	}
	stepPromptFiles = map[string]string{
		StepMap:            "map.md",
		StepSpatial:        "spatial.md",
		StepAssociative:    "associative.md",
		StepResearchGate:   "research_gate.md",
		StepResearchSearch: "research_search.md",
		StepResearchDeep:   "research_deep.md",
		StepConsolidate:    "discovery_synthesize.md",
	}
	allWeekdays    = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	validWeekdays  = map[string]string{
		"mon": "Mon",
		"tue": "Tue",
		"wed": "Wed",
		"thu": "Thu",
		"fri": "Fri",
		"sat": "Sat",
		"sun": "Sun",
	}
)

// StepLastRun records the outcome of the most recent execution of a pipeline step.
type StepLastRun struct {
	At         string `json:"at"`
	DurationMS int64  `json:"duration_ms"`
	Status     string `json:"status"`
	Summary    string `json:"summary,omitempty"`
	Error      string `json:"error,omitempty"`
}

// StepConfig defines the schedule, model, thinking level, concurrency, limits,
// prompt override, and last-run metadata for one pipeline step.
type StepConfig struct {
	ID            string       `json:"id"`
	Enabled       bool         `json:"enabled"`
	Days          []string     `json:"days"`
	Model         string       `json:"model,omitempty"`
	ThinkingLevel string       `json:"thinking_level,omitempty"`
	Workers       int          `json:"workers,omitempty"`
	Cap           int          `json:"cap,omitempty"`
	Prompt        string       `json:"prompt,omitempty"`
	LastRun       *StepLastRun `json:"last_run,omitempty"`
}

// DefaultStepPrompts returns the embedded default prompt text for every LLM step.
func DefaultStepPrompts() map[string]string {
	out := make(map[string]string, len(stepPromptFiles))
	for stepID, fileName := range stepPromptFiles {
		if txt, err := prompts.Load(fileName); err == nil {
			out[stepID] = txt
		}
	}
	return out
}

// ResolveStepPrompt returns step.Prompt if non-empty, otherwise the embedded default prompt.
func ResolveStepPrompt(step StepConfig) (string, error) {
	if custom := strings.TrimSpace(step.Prompt); custom != "" {
		return custom, nil
	}
	fileName, ok := stepPromptFiles[step.ID]
	if !ok {
		return "", fmt.Errorf("no default prompt registered for step %q", step.ID)
	}
	return prompts.Load(fileName)
}

// PipelineConfig is persisted at DREAM_OKF_DIR/pipeline.json.
type PipelineConfig struct {
	Version int          `json:"version"`
	Steps   []StepConfig `json:"steps"`
}

// DefaultPipelineConfig returns the standard ordered 7-step Dream pipeline configuration.
func DefaultPipelineConfig() PipelineConfig {
	return PipelineConfig{
		Version: 2,
		Steps: []StepConfig{
			{
				ID:      StepMap,
				Enabled: true,
				Days:    append([]string(nil), allWeekdays...),
				Workers: 4,
			},
			{
				ID:      StepSpatial,
				Enabled: true,
				Days:    append([]string(nil), allWeekdays...),
				Workers: 2,
			},
			{
				ID:      StepAssociative,
				Enabled: true,
				Days:    append([]string(nil), allWeekdays...),
			},
			{
				ID:      StepResearchGate,
				Enabled: true,
				Days:    append([]string(nil), allWeekdays...),
				Cap:     MaxResearchLeads,
			},
			{
				ID:      StepResearchSearch,
				Enabled: true,
				Days:    append([]string(nil), allWeekdays...),
				Workers: 3,
			},
			{
				ID:      StepResearchDeep,
				Enabled: true,
				Days:    append([]string(nil), allWeekdays...),
				Workers: 2,
				Cap:     DefaultMaxDeepResearch,
			},
			{
				ID:      StepConsolidate,
				Enabled: true,
				Days:    append([]string(nil), allWeekdays...),
			},
		},
	}
}

// Step returns the StepConfig for stepID if present.
func (p PipelineConfig) Step(stepID string) (StepConfig, bool) {
	for _, s := range p.Steps {
		if s.ID == stepID {
			return s, true
		}
	}
	return StepConfig{}, false
}

// StepScheduledFor reports whether step is enabled and scheduled to run on date d.
func StepScheduledFor(step StepConfig, d time.Time) bool {
	if !step.Enabled {
		return false
	}
	if len(step.Days) == 0 {
		return true
	}
	want := weekdayShort(d)
	for _, day := range step.Days {
		if norm, ok := validWeekdays[strings.ToLower(strings.TrimSpace(day))]; ok && norm == want {
			return true
		}
	}
	return false
}

func weekdayShort(d time.Time) string {
	switch d.Weekday() {
	case time.Monday:
		return "Mon"
	case time.Tuesday:
		return "Tue"
	case time.Wednesday:
		return "Wed"
	case time.Thursday:
		return "Thu"
	case time.Friday:
		return "Fri"
	case time.Saturday:
		return "Sat"
	default:
		return "Sun"
	}
}

// NormalizePipelineConfig validates and merges cfg with the fixed ordered 8-step list.
// Legacy pipeline.json files containing a single "research" step are transparently
// migrated into research_gate, research_search, research_deep, and consolidate.
func NormalizePipelineConfig(cfg PipelineConfig) (PipelineConfig, error) {
	def := DefaultPipelineConfig()
	byID := make(map[string]StepConfig, len(cfg.Steps))
	var legacyResearch *StepConfig

	for _, s := range cfg.Steps {
		id := strings.TrimSpace(s.ID)
		if id == "" {
			return PipelineConfig{}, errors.New("pipeline step missing id")
		}
		normDays := make([]string, 0, len(s.Days))
		seenDay := make(map[string]bool, len(s.Days))
		for _, d := range s.Days {
			canon, ok := validWeekdays[strings.ToLower(strings.TrimSpace(d))]
			if !ok {
				return PipelineConfig{}, fmt.Errorf("pipeline step %q has invalid weekday %q", id, d)
			}
			if !seenDay[canon] {
				seenDay[canon] = true
				normDays = append(normDays, canon)
			}
		}
		s.ID = id
		s.Days = normDays
		s.Model = strings.TrimSpace(s.Model)
		s.ThinkingLevel = normalizeStepThinking(s.ThinkingLevel)
		s.Prompt = strings.TrimSpace(s.Prompt)
		if s.Workers < 0 {
			s.Workers = 0
		}
		if s.Workers > 16 {
			s.Workers = 16
		}
		if id == StepResearch {
			cp := s
			legacyResearch = &cp
			continue
		}
		if id == "housekeeping" {
			// Silently drop legacy opt-in housekeeping entries from older pipeline.json files.
			continue
		}
		if _, known := def.Step(id); !known {
			return PipelineConfig{}, fmt.Errorf("unknown pipeline step %q", id)
		}
		byID[id] = s
	}

	if legacyResearch != nil {
		for _, targetID := range []string{StepResearchGate, StepResearchSearch, StepResearchDeep, StepConsolidate} {
			if _, exists := byID[targetID]; exists {
				continue
			}
			d, _ := def.Step(targetID)
			d.Enabled = legacyResearch.Enabled
			if len(legacyResearch.Days) > 0 {
				d.Days = append([]string(nil), legacyResearch.Days...)
			}
			if targetID != StepResearchDeep && legacyResearch.Model != "" {
				d.Model = legacyResearch.Model
			}
			if targetID == StepResearchDeep && legacyResearch.Cap > 0 {
				d.Cap = legacyResearch.Cap
			}
			if legacyResearch.LastRun != nil {
				cp := *legacyResearch.LastRun
				d.LastRun = &cp
			}
			byID[targetID] = d
		}
	}

	out := PipelineConfig{
		Version: 2,
		Steps:   make([]StepConfig, 0, len(orderedStepIDs)),
	}
	for _, id := range orderedStepIDs {
		if provided, ok := byID[id]; ok {
			out.Steps = append(out.Steps, provided)
		} else {
			d, _ := def.Step(id)
			out.Steps = append(out.Steps, d)
		}
	}
	return out, nil
}

// LoadPipelineConfig reads pipeline.json from okfDir or returns DefaultPipelineConfig
// if the file does not exist yet.
func LoadPipelineConfig(okfDir string) (PipelineConfig, error) {
	path := filepath.Join(okfDir, "pipeline.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultPipelineConfig(), nil
		}
		return PipelineConfig{}, fmt.Errorf("read pipeline config %s: %w", path, err)
	}
	var cfg PipelineConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return PipelineConfig{}, fmt.Errorf("parse pipeline config %s: %w", path, err)
	}
	return NormalizePipelineConfig(cfg)
}

// SavePipelineConfig validates, redacts secrets from last-run errors, and
// atomically writes pipeline.json with mode 0600 inside okfDir.
func SavePipelineConfig(okfDir string, cfg PipelineConfig) error {
	norm, err := NormalizePipelineConfig(cfg)
	if err != nil {
		return err
	}
	for i := range norm.Steps {
		if norm.Steps[i].LastRun != nil {
			cp := *norm.Steps[i].LastRun
			cp.Error = fsutil.RedactSecrets(cp.Error)
			cp.Summary = fsutil.RedactSecrets(cp.Summary)
			norm.Steps[i].LastRun = &cp
		}
	}
	data, err := json.MarshalIndent(norm, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal pipeline config: %w", err)
	}
	data = append(data, '\n')
	return fsutil.AtomicWriteInRoot(okfDir, "pipeline.json", data, 0o600)
}

// UpdateStepLastRun updates the LastRun metadata for stepID in pipeline.json.
func UpdateStepLastRun(okfDir, stepID string, lr StepLastRun) error {
	cfg, err := LoadPipelineConfig(okfDir)
	if err != nil {
		return err
	}
	found := false
	for i := range cfg.Steps {
		if cfg.Steps[i].ID == stepID {
			cp := lr
			cfg.Steps[i].LastRun = &cp
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("unknown pipeline step %q", stepID)
	}
	return SavePipelineConfig(okfDir, cfg)
}

// ClearStepsLastRun removes stale LastRun metadata from pipeline.json for the
// specified step IDs (or for all enabled steps when stepIDs is empty).
func ClearStepsLastRun(okfDir string, stepIDs ...string) error {
	cfg, err := LoadPipelineConfig(okfDir)
	if err != nil {
		return err
	}
	target := make(map[string]bool, len(stepIDs))
	for _, id := range stepIDs {
		if id != "" {
			target[id] = true
		}
	}
	changed := false
	for i := range cfg.Steps {
		if cfg.Steps[i].LastRun == nil {
			continue
		}
		if len(target) == 0 {
			if cfg.Steps[i].Enabled {
				cfg.Steps[i].LastRun = nil
				changed = true
			}
		} else if target[cfg.Steps[i].ID] {
			cfg.Steps[i].LastRun = nil
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return SavePipelineConfig(okfDir, cfg)
}

// MaxRunLogs bounds the timestamped live log ring buffer stored in RunState.
const MaxRunLogs = 120

// RunState tracks live or last-known execution progress at .run_state.json.
type RunState struct {
	RunID      string   `json:"run_id"`
	Step       string   `json:"step"`
	Status     string   `json:"status"`
	Current    int      `json:"current"`
	Total      int      `json:"total"`
	Message    string   `json:"message,omitempty"`
	StartedAt  string   `json:"started_at,omitempty"`
	FinishedAt string   `json:"finished_at,omitempty"`
	Error      string   `json:"error,omitempty"`
	ResultPath string   `json:"result_path,omitempty"`
	Logs       []string `json:"logs,omitempty"`
}

// AppendRunLog appends a secret-redacted [HH:MM:SS]-prefixed line to logs and
// keeps the most recent MaxRunLogs lines.
func AppendRunLog(logs []string, msg string) []string {
	m := fsutil.RedactSecrets(strings.TrimSpace(msg))
	if m == "" {
		return logs
	}
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), m)
	logs = append(logs, line)
	if len(logs) > MaxRunLogs {
		logs = logs[len(logs)-MaxRunLogs:]
	}
	return logs
}

func normalizeStepThinking(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low", "medium", "high", "xhigh":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

// ProgressEvent is emitted to ProgressFunc callbacks during engine runs.
type ProgressEvent struct {
	RunID   string `json:"run_id"`
	Step    string `json:"step"`
	Status  string `json:"status"`
	Current int    `json:"current"`
	Total   int    `json:"total"`
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ProgressFunc receives live progress events during engine execution.
type ProgressFunc func(ProgressEvent)

// LoadRunState reads .run_state.json from okfDir. Returns a zero RunState if absent.
func LoadRunState(okfDir string) (RunState, error) {
	path := filepath.Join(okfDir, ".run_state.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RunState{}, nil
		}
		return RunState{}, fmt.Errorf("read run state %s: %w", path, err)
	}
	var st RunState
	if err := json.Unmarshal(raw, &st); err != nil {
		return RunState{}, fmt.Errorf("parse run state %s: %w", path, err)
	}
	return st, nil
}

// SaveRunState redacts secrets and atomically persists .run_state.json with mode 0600.
func SaveRunState(okfDir string, st RunState) error {
	st.Error = fsutil.RedactSecrets(st.Error)
	st.Message = fsutil.RedactSecrets(st.Message)
	if len(st.Logs) > 0 {
		redactedLogs := make([]string, len(st.Logs))
		for i, line := range st.Logs {
			redactedLogs[i] = fsutil.RedactSecrets(line)
		}
		st.Logs = redactedLogs
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal run state: %w", err)
	}
	data = append(data, '\n')
	return fsutil.AtomicWriteInRoot(okfDir, ".run_state.json", data, 0o600)
}
