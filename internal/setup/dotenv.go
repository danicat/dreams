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

const dotEnvTemplate = `# Dreams AI Configuration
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

func cleanEnv(name string) string {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" || (strings.HasPrefix(v, "${") && strings.HasSuffix(v, "}")) {
		return ""
	}
	return v
}

// PluginDataDir returns the persistent, update-safe data directory for Dreams.
// Uses Antigravity's PLUGIN_DATA environment variable when present, falling back
// to ~/.gemini/antigravity/plugin_data/dreams for standalone CLI and scheduler runs.
func PluginDataDir() string {
	if p := cleanEnv("PLUGIN_DATA"); p != "" {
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

// managedAuthEnvVars are cleared and reloaded from ${PLUGIN_DATA}/.env on
// ReloadDotEnv so edits to .env take effect live without restarting the server.
var managedAuthEnvVars = []string{
	"GOOGLE_GENAI_USE_ENTERPRISE",
	"GOOGLE_GENAI_USE_VERTEXAI",
	"GOOGLE_CLOUD_PROJECT",
	"GOOGLE_CLOUD_LOCATION",
	"GOOGLE_CLOUD_REGION",
	"GOOGLE_APPLICATION_CREDENTIALS",
	"GOOGLE_API_KEY",
	"GEMINI_API_KEY",
}

// ReloadDotEnv clears managed auth environment variables and re-reads
// DotEnvPath() fresh into the current process environment.
func ReloadDotEnv() (string, bool, error) {
	return ReloadDotEnvFile(DotEnvPath())
}

// ReloadDotEnvFile clears managed auth environment variables and re-reads path
// fresh into the current process environment.
func ReloadDotEnvFile(path string) (string, bool, error) {
	for _, k := range managedAuthEnvVars {
		_ = os.Unsetenv(k)
	}
	return LoadDotEnvFile(path)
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
		if cleanEnv(key) == "" && val != "" {
			_ = os.Setenv(key, val)
		}
	}
	if err := scanner.Err(); err != nil {
		return path, false, fmt.Errorf("scan %s: %w", path, err)
	}
	return path, true, nil
}

// WriteEnterpriseDotEnv writes a Gemini Enterprise (Google Cloud ADC) .env file
// to DotEnvPath() with mode 0600.
func WriteEnterpriseDotEnv(project, location string) (string, error) {
	project = strings.TrimSpace(project)
	location = strings.TrimSpace(location)
	if project == "" {
		return "", errors.New("Google Cloud project ID is required")
	}
	if location == "" {
		location = "global"
	}
	if strings.ContainsAny(project, "\r\n") || strings.ContainsAny(location, "\r\n") {
		return "", errors.New("invalid newline in project or location")
	}
	p := DotEnvPath()
	if p == "" {
		return "", errors.New("could not resolve PLUGIN_DATA directory")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", filepath.Dir(p), err)
	}
	body := fmt.Sprintf(
		"# Dreams AI Configuration (Gemini Enterprise · Google Cloud ADC)\n"+
			"GOOGLE_GENAI_USE_ENTERPRISE=true\n"+
			"GOOGLE_CLOUD_PROJECT=%s\n"+
			"GOOGLE_CLOUD_LOCATION=%s\n",
		project, location,
	)
	if err := fsutil.AtomicWrite(p, []byte(body), 0o600); err != nil {
		return "", fmt.Errorf("write %s: %w", p, err)
	}
	return p, nil
}

// UpsertDotEnvVar sets or replaces key=value inside DotEnvPath() (mode 0600),
// creating the commented template first if the file does not exist.
func UpsertDotEnvVar(key, value string) (string, error) {
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	if key == "" || strings.ContainsAny(key, "=\r\n \t") {
		return "", fmt.Errorf("invalid variable name %q", key)
	}
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("value must be non-empty and single-line")
	}
	p, _, err := EnsureDotEnvTemplate()
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", p, err)
	}
	var kept []string
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		unexported := strings.TrimPrefix(trimmed, "export ")
		if k, _, ok := strings.Cut(unexported, "="); ok && strings.TrimSpace(k) == key {
			continue
		}
		kept = append(kept, line)
	}
	kept = append(kept, fmt.Sprintf("%s=%s", key, value))
	out := strings.Join(kept, "\n") + "\n"
	if err := fsutil.AtomicWrite(p, []byte(out), 0o600); err != nil {
		return "", fmt.Errorf("write %s: %w", p, err)
	}
	return p, nil
}
