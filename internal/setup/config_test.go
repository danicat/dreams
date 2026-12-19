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
	"testing"
)

func TestValidateProjectsDir(t *testing.T) {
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

	// Symlink inside temp dir pointing to /etc (and any non-existent child beneath it) must be rejected.
	link := filepath.Join(t.TempDir(), "etc-link")
	if err := os.Symlink("/etc", link); err == nil {
		if err := ValidateProjectsDir(link); err == nil {
			t.Errorf("ValidateProjectsDir(%q -> /etc) expected error, got nil", link)
		}
		nonExistentChild := filepath.Join(link, "nonexistent-child")
		if err := ValidateProjectsDir(nonExistentChild); err == nil {
			t.Errorf("ValidateProjectsDir(%q -> /etc/nonexistent-child) expected error, got nil", nonExistentChild)
		}
		deepChild := filepath.Join(link, "nonexistent", "deep", "child")
		if err := ValidateProjectsDir(deepChild); err == nil {
			t.Errorf("ValidateProjectsDir(%q -> /etc/nonexistent/deep/child) expected error, got nil", deepChild)
		}
	}
}
