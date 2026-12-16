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
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/danicat/dreams/internal/fsutil"
)

const dotEnvTemplate = `# Dreams AI Configuration (Layer 1 · mode 0600)
# Uncomment ONE of the two provider options below, save, then run: dreams setup --check

# --- Option 1: Gemini Enterprise (Google Cloud ADC) ---
# Run 'gcloud auth application-default login' once in your terminal first.
# GOOGLE_GENAI_USE_ENTERPRISE=true
# GOOGLE_CLOUD_PROJECT=your-gcp-project-id
# GOOGLE_CLOUD_LOCATION=global

# --- Option 2: Gemini Developer API (Google AI Studio) ---
# Create a key at https://aistudio.google.com/apikey
# GOOGLE_GENAI_USE_ENTERPRISE=false
# GEMINI_API_KEY=your-api-key
`

// PluginDataDir returns the persistent, update-safe data directory for Dreams.
// Uses Antigravity's PLUGIN_DATA environment variable when present, falling back
// to ~/.gemini/antigravity/plugin_data/dreams for standalone CLI and scheduler runs.
func PluginDataDir() string {
	if p := strings.TrimSpace(os.Getenv("PLUGIN_DATA")); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity", "plugin_data", "dreams")
}

// DotEnvPath returns the canonical .env path inside PluginDataDir().
func DotEnvPath() string {
	dir := PluginDataDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, ".env")
}

// DotEnvExists reports whether DotEnvPath() exists as a regular file.
func DotEnvExists() bool {
	p := DotEnvPath()
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// EnsureDotEnvTemplate creates a commented, inactive 0600 .env template at
// DotEnvPath() if the file does not already exist. It never overwrites an
// existing .env file and never activates any credentials automatically.
func EnsureDotEnvTemplate() (string, bool, error) {
	p := DotEnvPath()
	if p == "" {
		return "", false, errors.New("could not resolve PLUGIN_DATA directory")
	}
	if _, err := os.Stat(p); err == nil {
		return p, false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return p, false, fmt.Errorf("stat %s: %w", p, err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return p, false, fmt.Errorf("mkdir %s: %w", filepath.Dir(p), err)
	}
	if err := fsutil.AtomicWrite(p, []byte(dotEnvTemplate), 0o600); err != nil {
		return p, false, fmt.Errorf("write %s: %w", p, err)
	}
	return p, true, nil
}

// LoadDotEnv reads KEY=VALUE pairs from DotEnvPath() and sets them in the
// current process environment when not already explicitly set (or empty).
// Returns (path, loaded, err). A missing .env file is not an error.
func LoadDotEnv() (string, bool, error) {
	return LoadDotEnvFile(DotEnvPath())
}

// LoadDotEnvFile reads KEY=VALUE pairs from path and applies any variable that
// is not already set to a non-empty value in the process environment.
func LoadDotEnvFile(path string) (string, bool, error) {
	if strings.TrimSpace(path) == "" {
		return "", false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return path, false, nil
		}
		return path, false, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		val := strings.TrimSpace(v)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if strings.TrimSpace(os.Getenv(key)) == "" && val != "" {
			_ = os.Setenv(key, val)
		}
	}
	if err := scanner.Err(); err != nil {
		return path, false, fmt.Errorf("scan %s: %w", path, err)
	}
	return path, true, nil
}
