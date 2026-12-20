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

	"github.com/danicat/mcp-app-kit/auth"
	"github.com/danicat/mcp-app-kit/auth/gemini"
	"github.com/danicat/mcp-app-kit/stdio"
)

// EnvTemplate is the commented .env template written by InitEnvFile when
// initializing a new Dreams plugin data directory.
const EnvTemplate = `# Dreams AI authentication configuration (mode 0600)
# Edit this file directly or run: dreams setup auth --enterprise <project-id>
#
# Option 1: Gemini Enterprise (Google Cloud ADC)
# GOOGLE_GENAI_USE_ENTERPRISE=true
# GOOGLE_CLOUD_PROJECT=your-gcp-project-id
# GOOGLE_CLOUD_LOCATION=global
#
# Option 2: Gemini Developer API Key
# GOOGLE_GENAI_USE_ENTERPRISE=false
# GEMINI_API_KEY=your-gemini-api-key
`

func cleanEnv(name string) string {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" || stdio.IsUnexpandedPlaceholder(v) {
		return ""
	}
	return v
}

// DefaultPluginDataDir resolves the persistent Dreams plugin data directory
// from PLUGIN_DATA (ignoring empty or unexpanded ${...} placeholders) and falls
// back to ~/.gemini/antigravity/plugin_data/dreams.
func DefaultPluginDataDir() string {
	if v := cleanEnv("PLUGIN_DATA"); v != "" {
		return filepath.Clean(v)
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".gemini", "antigravity", "plugin_data", "dreams")
}

// NewAuthStore constructs an isolated file-backed auth.Store for Dreams.
// Empty dataDir defaults to DefaultPluginDataDir() and nil provider defaults
// to gemini.NewProvider().
func NewAuthStore(dataDir string, provider auth.Provider, onReload func(auth.Snapshot) error) (*auth.Store, error) {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = DefaultPluginDataDir()
	}
	if provider == nil {
		provider = gemini.NewProvider()
	}
	return auth.NewStore(auth.StoreOptions{
		DataDir:     dataDir,
		Provider:    provider,
		OnReload:    onReload,
		EnvTemplate: EnvTemplate,
	})
}
