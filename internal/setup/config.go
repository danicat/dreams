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

package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/llm"
)

// ConfigFile is the persisted non-secret app preferences file inside the OKF
// bundle root (mode 0600). Layer 1 AI credentials live strictly in
// ${PLUGIN_DATA}/.env or explicit process environment variables.
const ConfigFile = "config.json"

// RuntimeConfig holds non-secret app preferences stored at <okfDir>/config.json.
type RuntimeConfig struct {
	DefaultModel         string `json:"default_model,omitempty"`
	NapModel             string `json:"nap_model,omitempty"`
	DefaultThinkingLevel string `json:"default_thinking_level,omitempty"`
	NapThinkingLevel     string `json:"nap_thinking_level,omitempty"`
	DeepResearchAgent    string `json:"deep_research_agent,omitempty"`
	ProjectsDir          string `json:"projects_dir,omitempty"`
	SkillPreviewPrompt   string `json:"skill_preview_prompt,omitempty"`
}

// PublicRuntimeConfig is the UI-facing projection of RuntimeConfig.
type PublicRuntimeConfig struct {
	DefaultModel         string `json:"default_model,omitempty"`
	NapModel             string `json:"nap_model,omitempty"`
	DefaultThinkingLevel string `json:"default_thinking_level,omitempty"`
	NapThinkingLevel     string `json:"nap_thinking_level,omitempty"`
	DeepResearchAgent    string `json:"deep_research_agent,omitempty"`
	ProjectsDir          string `json:"projects_dir,omitempty"`
	SkillPreviewPrompt   string `json:"skill_preview_prompt,omitempty"`
}

// NormalizeRuntimeConfig trims fields and validates thinking levels.
func NormalizeRuntimeConfig(rc RuntimeConfig) (RuntimeConfig, error) {
	rc.DefaultModel = strings.TrimSpace(rc.DefaultModel)
	rc.NapModel = strings.TrimSpace(rc.NapModel)
	rc.DefaultThinkingLevel = normalizeThinkingLevel(rc.DefaultThinkingLevel)
	rc.NapThinkingLevel = normalizeThinkingLevel(rc.NapThinkingLevel)
	rc.DeepResearchAgent = strings.TrimSpace(rc.DeepResearchAgent)
	rc.ProjectsDir = strings.TrimSpace(rc.ProjectsDir)
	rc.SkillPreviewPrompt = strings.TrimSpace(rc.SkillPreviewPrompt)
	return rc, nil
}

// Public returns the UI-facing view of RuntimeConfig.
func (rc RuntimeConfig) Public() PublicRuntimeConfig {
	return PublicRuntimeConfig{
		DefaultModel:         rc.DefaultModel,
		NapModel:             rc.NapModel,
		DefaultThinkingLevel: rc.DefaultThinkingLevel,
		NapThinkingLevel:     rc.NapThinkingLevel,
		DeepResearchAgent:    rc.DeepResearchAgent,
		ProjectsDir:          rc.ResolvedProjectsDir(),
		SkillPreviewPrompt:   rc.SkillPreviewPrompt,
	}
}

// ResolvedProjectsDir returns ProjectsDir, DREAM_PROJECTS_DIR, or ~/projects.
func (rc RuntimeConfig) ResolvedProjectsDir() string {
	if p := strings.TrimSpace(rc.ProjectsDir); p != "" {
		return p
	}
	if env := strings.TrimSpace(os.Getenv("DREAM_PROJECTS_DIR")); env != "" {
		return env
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "projects")
	}
	return "~/projects"
}

func normalizeThinkingLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "low", "medium", "high", "xhigh":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

// LoadRuntimeConfig reads <okfDir>/config.json. If absent, returns empty defaults.
func LoadRuntimeConfig(okfDir string) (RuntimeConfig, error) {
	if strings.TrimSpace(okfDir) == "" {
		return RuntimeConfig{}, nil
	}
	path := filepath.Join(okfDir, ConfigFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RuntimeConfig{}, nil
		}
		return RuntimeConfig{}, fmt.Errorf("read runtime config %s: %w", path, err)
	}
	var rc RuntimeConfig
	if err := json.Unmarshal(raw, &rc); err != nil {
		return RuntimeConfig{}, fmt.Errorf("parse runtime config %s: %w", path, err)
	}
	return NormalizeRuntimeConfig(rc)
}

// SaveRuntimeConfig validates and atomically writes <okfDir>/config.json with mode 0600.
func SaveRuntimeConfig(okfDir string, rc RuntimeConfig) (RuntimeConfig, error) {
	if strings.TrimSpace(okfDir) == "" {
		return RuntimeConfig{}, errors.New("okf directory is required")
	}
	norm, err := NormalizeRuntimeConfig(rc)
	if err != nil {
		return RuntimeConfig{}, err
	}
	raw, err := json.MarshalIndent(norm, "", "  ")
	if err != nil {
		return RuntimeConfig{}, fmt.Errorf("marshal runtime config: %w", err)
	}
	raw = append(raw, '\n')
	if err := fsutil.AtomicWrite(filepath.Join(okfDir, ConfigFile), raw, 0o600); err != nil {
		return RuntimeConfig{}, err
	}
	return norm, nil
}

// BuildLLMClient creates a *llm.GenAIClient configured strictly from Layer 1
// credentials (${PLUGIN_DATA}/.env and explicit process environment variables).
func BuildLLMClient(ctx context.Context, _ RuntimeConfig) (*llm.GenAIClient, error) {
	return llm.NewClient(ctx)
}

// CheckAuthWithConfig reports Layer 1 auth readiness from ${PLUGIN_DATA}/.env
// and explicit process environment variables.
func CheckAuthWithConfig(ctx context.Context, _ RuntimeConfig) llm.AuthStatus {
	return llm.CheckAuth(ctx)
}
