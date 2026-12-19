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
	"strings"
	"testing"
)

func TestDotEnvTemplateAndLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLUGIN_DATA", dir)
	t.Setenv("GOOGLE_GENAI_USE_ENTERPRISE", "")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "")
	t.Setenv("GOOGLE_CLOUD_LOCATION", "")
	t.Setenv("GEMINI_API_KEY", "")

	// EnsureDotEnvTemplate creates a 0600 commented template without activating credentials.
	p, created, err := EnsureDotEnvTemplate()
	if err != nil {
		t.Fatalf("EnsureDotEnvTemplate: %v", err)
	}
	if !created {
		t.Fatal("expected template to be created on first call")
	}
	if p != filepath.Join(dir, ".env") {
		t.Fatalf("DotEnvPath = %q, want %q", p, filepath.Join(dir, ".env"))
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat .env: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf(".env perm = %04o, want 0600", perm)
	}

	// Second call is idempotent and does not overwrite.
	_, created2, err := EnsureDotEnvTemplate()
	if err != nil || created2 {
		t.Fatalf("second EnsureDotEnvTemplate: created=%v err=%v", created2, err)
	}

	// Write active values and verify LoadDotEnv applies them without clobbering explicit env.
	content := strings.Join([]string{
		"# comment",
		"GOOGLE_GENAI_USE_ENTERPRISE=true",
		`export GOOGLE_CLOUD_PROJECT="my-test-project"`,
		"GOOGLE_CLOUD_LOCATION='global'",
	}, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	t.Setenv("GOOGLE_CLOUD_LOCATION", "us-central1")

	_, loaded, err := LoadDotEnv()
	if err != nil || !loaded {
		t.Fatalf("LoadDotEnv: loaded=%v err=%v", loaded, err)
	}
	if got := os.Getenv("GOOGLE_GENAI_USE_ENTERPRISE"); got != "true" {
		t.Errorf("GOOGLE_GENAI_USE_ENTERPRISE = %q, want true", got)
	}
	if got := os.Getenv("GOOGLE_CLOUD_PROJECT"); got != "my-test-project" {
		t.Errorf("GOOGLE_CLOUD_PROJECT = %q, want my-test-project", got)
	}
	// Explicit process env must win over .env.
	if got := os.Getenv("GOOGLE_CLOUD_LOCATION"); got != "us-central1" {
		t.Errorf("GOOGLE_CLOUD_LOCATION = %q, want us-central1", got)
	}

	// WriteEnterpriseDotEnv + UpsertDotEnvVar preserve 0600 permissions and update values cleanly.
	ep, err := WriteEnterpriseDotEnv("gcp-proj-2", "global")
	if err != nil || ep != p {
		t.Fatalf("WriteEnterpriseDotEnv: path=%q err=%v", ep, err)
	}
	if _, err := UpsertDotEnvVar("GOOGLE_CLOUD_LOCATION", "europe-west1"); err != nil {
		t.Fatalf("UpsertDotEnvVar: %v", err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	if !strings.Contains(string(raw), "GOOGLE_CLOUD_PROJECT=gcp-proj-2") || !strings.Contains(string(raw), "GOOGLE_CLOUD_LOCATION=europe-west1") {
		t.Fatalf("unexpected .env contents:\n%s", string(raw))
	}

	// ReloadDotEnv clears stale env vars and loads the latest .env values live.
	if _, loaded, err := ReloadDotEnv(); err != nil || !loaded {
		t.Fatalf("ReloadDotEnv: loaded=%v err=%v", loaded, err)
	}
	if got := os.Getenv("GOOGLE_CLOUD_PROJECT"); got != "gcp-proj-2" {
		t.Errorf("after ReloadDotEnv GOOGLE_CLOUD_PROJECT = %q, want gcp-proj-2", got)
	}
	if got := os.Getenv("GOOGLE_CLOUD_LOCATION"); got != "europe-west1" {
		t.Errorf("after ReloadDotEnv GOOGLE_CLOUD_LOCATION = %q, want europe-west1", got)
	}
}

func TestReloadDotEnvClearsGoogleApplicationCredentials(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLUGIN_DATA", dir)
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/tmp/stale-adc.json")

	p := filepath.Join(dir, ".env")
	if err := os.WriteFile(p, []byte("GOOGLE_GENAI_USE_ENTERPRISE=false\nGEMINI_API_KEY=test-key\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	if _, loaded, err := ReloadDotEnv(); err != nil || !loaded {
		t.Fatalf("ReloadDotEnv: loaded=%v err=%v", loaded, err)
	}
	if got := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); got != "" {
		t.Errorf("GOOGLE_APPLICATION_CREDENTIALS = %q after ReloadDotEnv, want empty", got)
	}
	if got := os.Getenv("GEMINI_API_KEY"); got != "test-key" {
		t.Errorf("GEMINI_API_KEY = %q after ReloadDotEnv, want test-key", got)
	}
}

func TestPluginDataDirIgnoresUnexpandedPlaceholder(t *testing.T) {
	t.Setenv("PLUGIN_DATA", "${PLUGIN_DATA}")

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Fatalf("os.UserHomeDir: %v", err)
	}
	want := filepath.Join(home, ".gemini", "antigravity", "plugin_data", "dreams")
	if got := PluginDataDir(); got != want {
		t.Errorf("PluginDataDir() = %q, want fallback %q", got, want)
	}
}

func TestLoadDotEnvOverridesUnexpandedPlaceholder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PLUGIN_DATA", dir)
	t.Setenv("GEMINI_API_KEY", "${GEMINI_API_KEY}")

	p := filepath.Join(dir, ".env")
	if err := os.WriteFile(p, []byte("GEMINI_API_KEY=real-key-from-dotenv\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	if _, loaded, err := LoadDotEnv(); err != nil || !loaded {
		t.Fatalf("LoadDotEnv: loaded=%v err=%v", loaded, err)
	}
	if got := os.Getenv("GEMINI_API_KEY"); got != "real-key-from-dotenv" {
		t.Errorf("GEMINI_API_KEY = %q, want real-key-from-dotenv", got)
	}
}
