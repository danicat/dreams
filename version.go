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

// Package dreams exposes canonical build-time plugin metadata embedded from
// the root plugin.json manifest so Go binaries, MCP servers, and tests share a
// single source of truth for the Dreams version.
package dreams

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed plugin.json
var pluginManifestJSON []byte

// Version is the canonical Dreams version derived directly from plugin.json.
var Version = mustParseManifestVersion(pluginManifestJSON)

func parseManifestVersion(raw []byte) (string, error) {
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", fmt.Errorf("parse embedded plugin.json: %w", err)
	}
	v := strings.TrimSpace(manifest.Version)
	if v == "" {
		return "", fmt.Errorf("embedded plugin.json is missing a non-empty version field")
	}
	return v, nil
}

func mustParseManifestVersion(raw []byte) string {
	v, err := parseManifestVersion(raw)
	if err != nil {
		panic(err)
	}
	return v
}
