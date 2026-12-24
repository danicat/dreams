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
