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

package prompts_test

import (
	"strings"
	"testing"

	"github.com/danicat/dreams/prompts"
)

func TestLoadAllPrompts(t *testing.T) {
	names := []string{
		"associative.md",
		"combine_insights.md",
		"dig_deeper.md",
		"discovery_synthesize.md",
		"map.md",
		"research_deep.md",
		"research_gate.md",
		"research_search.md",
		"spatial.md",
		"uno_reverse_review.md",
	}
	for _, name := range names {
		got, err := prompts.Load(name)
		if err != nil {
			t.Fatalf("Load(%q) failed: %v", name, err)
		}
		if strings.TrimSpace(got) == "" {
			t.Errorf("Load(%q) returned empty content", name)
		}
		low := strings.ToLower(got)
		if !strings.Contains(low, "plain english") && !strings.Contains(low, "plain-english") {
			t.Errorf("prompt %q does not enforce plain-English rules", name)
		}
		if !strings.Contains(low, "em dash") {
			t.Errorf("prompt %q does not ban em dashes", name)
		}
	}
}
