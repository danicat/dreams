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

package dreams

import "testing"

func TestParseManifestVersion(t *testing.T) {
	if Version == "" {
		t.Fatal("Version must not be empty")
	}
	got, err := parseManifestVersion([]byte(`{"version":" 1.2.3 "}`))
	if err != nil || got != "1.2.3" {
		t.Fatalf("parseManifestVersion valid = (%q, %v), want (%q, nil)", got, err, "1.2.3")
	}
	for _, bad := range [][]byte{
		[]byte(`{}`),
		[]byte(`{"version":"   "}`),
		[]byte(`not-json`),
	} {
		if _, err := parseManifestVersion(bad); err == nil {
			t.Errorf("parseManifestVersion(%q) expected error, got nil", string(bad))
		}
	}
}
