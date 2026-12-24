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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/danicat/dreams/internal/fsutil"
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
	ThemePreference      string `json:"theme_preference,omitempty"`
}

// NormalizeThemePreference validates and normalizes a UI theme preference.
// Valid values are "", "system", "light", and "dark".
func NormalizeThemePreference(raw string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(raw)); v {
	case "", "system", "light", "dark":
		return v, nil
	default:
		return "", fmt.Errorf("invalid theme_preference %q (allowed: \"system\", \"light\", \"dark\", or empty)", raw)
	}
}

// NormalizeRuntimeConfig trims fields and validates thinking levels and theme preference.
func NormalizeRuntimeConfig(rc RuntimeConfig) (RuntimeConfig, error) {
	rc.DefaultModel = strings.TrimSpace(rc.DefaultModel)
	rc.NapModel = strings.TrimSpace(rc.NapModel)
	rc.DefaultThinkingLevel = normalizeThinkingLevel(rc.DefaultThinkingLevel)
	rc.NapThinkingLevel = normalizeThinkingLevel(rc.NapThinkingLevel)
	rc.DeepResearchAgent = strings.TrimSpace(rc.DeepResearchAgent)
	rc.ProjectsDir = strings.TrimSpace(rc.ProjectsDir)
	rc.SkillPreviewPrompt = strings.TrimSpace(rc.SkillPreviewPrompt)
	theme, err := NormalizeThemePreference(rc.ThemePreference)
	if err != nil {
		return RuntimeConfig{}, err
	}
	rc.ThemePreference = theme
	return rc, nil
}

var (
	blockedSystemPrefixes = []string{
		"/etc",
		"/private/etc",
		"/usr",
		"/bin",
		"/sbin",
		"/system",
		"/library",
		"/proc",
		"/sys",
	}
	blockedSensitiveSegments = map[string]struct{}{
		".ssh":             {},
		".gnupg":           {},
		".aws":             {},
		".kube":            {},
		".docker":          {},
		".azure":           {},
		".gcp":             {},
		".git-credentials": {},
		".netrc":           {},
		".npmrc":           {},
		"keychains":        {},
	}
)

// ValidateProjectsDir rejects null bytes, OS system directories, and sensitive
// credential directories while allowing normal user directories and
// ~/.gemini/antigravity/worktrees. An empty string is allowed (resets to default).
func ValidateProjectsDir(dir string) error {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return nil
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return errors.New("projects_dir must not contain null bytes")
	}

	candidates := []string{trimmed}
	expanded := trimmed
	if expanded == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			expanded = home
		}
	} else if strings.HasPrefix(expanded, "~/") || strings.HasPrefix(expanded, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			expanded = filepath.Join(home, expanded[2:])
		}
	}
	if expanded != trimmed {
		candidates = append(candidates, expanded)
	}
	if abs, err := filepath.Abs(expanded); err == nil {
		cleanedAbs := filepath.Clean(abs)
		candidates = append(candidates, cleanedAbs)
		if resolved, ok := resolveDeepestExistingAncestor(cleanedAbs); ok {
			candidates = append(candidates, resolved)
		}
	}

	for _, cand := range candidates {
		if err := checkProjectsDirCandidate(cand, trimmed); err != nil {
			return err
		}
	}
	return nil
}

// resolveDeepestExistingAncestor walks filepath.Dir upward until
// filepath.EvalSymlinks succeeds on an existing ancestor, then rejoins any
// non-existent trailing path segments onto the resolved ancestor path.
func resolveDeepestExistingAncestor(absPath string) (string, bool) {
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		return resolved, true
	}
	cur := absPath
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, resolved)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Join(parts...), true
		}
	}
}

func checkProjectsDirCandidate(cand, orig string) error {
	slash := strings.ReplaceAll(cand, `\`, "/")
	// Collapse repeated slashes and clean while keeping slash separators.
	for strings.Contains(slash, "//") {
		slash = strings.ReplaceAll(slash, "//", "/")
	}
	low := strings.ToLower(strings.TrimRight(slash, "/"))
	if low == "" && strings.HasPrefix(slash, "/") {
		return fmt.Errorf("projects_dir %q cannot be the filesystem root", orig)
	}

	// Check Windows system directory (e.g. C:\Windows, C:\Windows\System32).
	if len(low) >= 2 && low[0] >= 'a' && low[0] <= 'z' && low[1] == ':' {
		rest := low[2:]
		if rest == "" || rest == "/windows" || strings.HasPrefix(rest, "/windows/") {
			return fmt.Errorf("projects_dir %q targets a restricted OS system directory", orig)
		}
	}

	// Check Unix / macOS system directories.
	for _, sysPrefix := range blockedSystemPrefixes {
		if low == sysPrefix || strings.HasPrefix(low, sysPrefix+"/") {
			return fmt.Errorf("projects_dir %q targets a restricted OS system directory", orig)
		}
	}

	// Check sensitive credential directories and files in path segments.
	segs := strings.Split(low, "/")
	for i, seg := range segs {
		if seg == "" {
			continue
		}
		if _, blocked := blockedSensitiveSegments[seg]; blocked {
			return fmt.Errorf("projects_dir %q targets a restricted credential directory (%s)", orig, seg)
		}
		if seg == ".config" && i+1 < len(segs) && segs[i+1] == "gcloud" {
			return fmt.Errorf("projects_dir %q targets a restricted credential directory (.config/gcloud)", orig)
		}
	}
	return nil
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

// LoadRuntimeConfig reads <okfDir>/config.json. If absent, returns defaults
// with ProjectsDir resolved to its effective default.
func LoadRuntimeConfig(okfDir string) (RuntimeConfig, error) {
	if strings.TrimSpace(okfDir) == "" {
		var rc RuntimeConfig
		rc.ProjectsDir = rc.ResolvedProjectsDir()
		return rc, nil
	}
	path := filepath.Join(okfDir, ConfigFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			var rc RuntimeConfig
			rc.ProjectsDir = rc.ResolvedProjectsDir()
			return rc, nil
		}
		return RuntimeConfig{}, fmt.Errorf("read runtime config %s: %w", path, err)
	}
	var rc RuntimeConfig
	if err := json.Unmarshal(raw, &rc); err != nil {
		return RuntimeConfig{}, fmt.Errorf("parse runtime config %s: %w", path, err)
	}
	norm, err := NormalizeRuntimeConfig(rc)
	if err != nil {
		return RuntimeConfig{}, err
	}
	norm.ProjectsDir = norm.ResolvedProjectsDir()
	return norm, nil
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
	if err := ValidateProjectsDir(norm.ProjectsDir); err != nil {
		return RuntimeConfig{}, err
	}
	raw, err := json.MarshalIndent(norm, "", "  ")
	if err != nil {
		return RuntimeConfig{}, fmt.Errorf("marshal runtime config: %w", err)
	}
	raw = append(raw, '\n')
	if err := fsutil.AtomicWriteInRoot(okfDir, ConfigFile, raw, 0o600); err != nil {
		return RuntimeConfig{}, err
	}
	norm.ProjectsDir = norm.ResolvedProjectsDir()
	return norm, nil
}
