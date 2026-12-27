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
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestValidateProjectsDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	allowed := []string{
		"",
		"~/projects",
		"~/.gemini/antigravity/worktrees",
		filepath.Join(t.TempDir(), "my-repos"),
		"/Users/alice/projects",
	}
	for _, p := range allowed {
		if err := ValidateProjectsDir(p); err != nil {
			t.Errorf("ValidateProjectsDir(%q) unexpected error: %v", p, err)
		}
	}

	rejected := []string{
		"/Users/alice/projects\x00evil",
		"/",
		"/etc",
		"/etc/ssh",
		"/usr",
		"/usr/local/bin",
		"/bin",
		"/sbin",
		"/System",
		"/System/Library",
		"/Library",
		"/Library/Preferences",
		"/proc",
		"/proc/self",
		"/sys",
		"/sys/kernel",
		`C:\Windows`,
		`C:\Windows\System32`,
		"~/.ssh",
		"/Users/alice/.ssh/keys",
		"~/.gnupg",
		"~/.aws",
		"~/.kube",
		"~/.docker",
		"~/.azure",
		"~/.gcp",
		"~/.config/gcloud",
		"~/.git-credentials",
		"~/.netrc",
		"~/.npmrc",
		"~/Library/Keychains",
	}
	for _, p := range rejected {
		if err := ValidateProjectsDir(p); err == nil {
			t.Errorf("ValidateProjectsDir(%q) expected error, got nil", p)
		}
	}

	// Symlink inside temp dir pointing to a restricted OS system directory
	// (and any non-existent child beneath it) must be rejected.
	sysTarget := "/etc"
	if runtime.GOOS == "windows" {
		sysTarget = `C:\Windows`
	}
	link := filepath.Join(t.TempDir(), "sys-link")
	if err := os.Symlink(sysTarget, link); err == nil {
		if err := ValidateProjectsDir(link); err == nil {
			t.Errorf("ValidateProjectsDir(%q -> %s) expected error, got nil", link, sysTarget)
		}
		nonExistentChild := filepath.Join(link, "nonexistent-child")
		if err := ValidateProjectsDir(nonExistentChild); err == nil {
			t.Errorf("ValidateProjectsDir(%q -> %s/nonexistent-child) expected error, got nil", nonExistentChild, sysTarget)
		}
		deepChild := filepath.Join(link, "nonexistent", "deep", "child")
		if err := ValidateProjectsDir(deepChild); err == nil {
			t.Errorf("ValidateProjectsDir(%q -> %s/nonexistent/deep/child) expected error, got nil", deepChild, sysTarget)
		}
	}
}

func TestNormalizeThemePreference(t *testing.T) {
	valid := map[string]string{
		"":       "",
		"  ":     "",
		"system": "system",
		"SYSTEM": "system",
		"light":  "light",
		" Dark ": "dark",
	}
	for in, want := range valid {
		got, err := NormalizeThemePreference(in)
		if err != nil {
			t.Errorf("NormalizeThemePreference(%q) unexpected error: %v", in, err)
		}
		if got != want {
			t.Errorf("NormalizeThemePreference(%q) = %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{"auto", "host", "neon", "solarized"} {
		if _, err := NormalizeThemePreference(bad); err == nil {
			t.Errorf("NormalizeThemePreference(%q) expected error, got nil", bad)
		}
	}
}

func TestSettingsRoundTripAndStrictStorage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DREAM_PROJECTS_DIR", "")

	dataDir := t.TempDir()
	okfDir := t.TempDir()

	// Seed a legacy config.json inside okfDir AND dataDir to prove zero fallback.
	legacyJSON := []byte(`{"default_model":"legacy-model","projects_dir":"/legacy/projects"}`)
	if err := os.WriteFile(filepath.Join(okfDir, "config.json"), legacyJSON, 0o600); err != nil {
		t.Fatalf("seed okf legacy config.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.json"), legacyJSON, 0o600); err != nil {
		t.Fatalf("seed dataDir legacy config.json: %v", err)
	}

	// Before saving settings.json, LoadSettings must return clean defaults and ignore config.json.
	defaults, err := LoadSettings(dataDir)
	if err != nil {
		t.Fatalf("LoadSettings defaults: %v", err)
	}
	if defaults.DefaultModel != "" {
		t.Errorf("expected empty default_model when settings.json is absent, got %q", defaults.DefaultModel)
	}
	if defaults.ProjectsDir == "/legacy/projects" {
		t.Errorf("LoadSettings must not fall back to legacy config.json, got %q", defaults.ProjectsDir)
	}

	store, err := NewSettingsStore(dataDir, "")
	if err != nil {
		t.Fatalf("NewSettingsStore: %v", err)
	}
	customProjects := filepath.Join(home, "code")
	saved, err := SaveSettings(store, RuntimeConfig{
		DefaultModel:         "fake-model-alpha",
		NapModel:             "fake-model-fast",
		DefaultThinkingLevel: "high",
		NapThinkingLevel:     "low",
		DeepResearchAgent:    "fake-agent-deep",
		ProjectsDir:          customProjects,
		ThemePreference:      "dark",
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if saved.DefaultModel != "fake-model-alpha" || saved.NapModel != "fake-model-fast" || saved.ProjectsDir != customProjects || saved.ThemePreference != "dark" {
		t.Fatalf("unexpected saved config: %+v", saved)
	}

	// Verify strictly <dataDir>/settings.json was written with 0600 permissions.
	settingsPath := filepath.Join(dataDir, "settings.json")
	info, err := os.Stat(settingsPath)
	if err != nil {
		t.Fatalf("stat %s: %v", settingsPath, err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("settings.json perm = %04o, want 0600", perm)
		}
	}

	reloaded, err := LoadSettings(dataDir)
	if err != nil {
		t.Fatalf("LoadSettings after save: %v", err)
	}
	if reloaded != saved {
		t.Errorf("reloaded = %+v, want %+v", reloaded, saved)
	}
}
