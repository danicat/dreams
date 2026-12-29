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

package okf

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	aiFillerWordRe = regexp.MustCompile(`(?i)\b(delve|delves|delved|delving|tapestry|seamless|seamlessly|quietly)\b`)
	negParallelRe  = regexp.MustCompile(`(?i)\bit(?:'s| is)\s+not\s+[^.,;\n]{1,60},\s*it(?:'s| is)\b`)
	metaCommentRe  = regexp.MustCompile(`(?i)\b(this\s+(?:guide|card|document|playbook|note|article)\s+(?:covers|documents|explains|stands\s+on\s+its\s+own)|in\s+early\s+drafts|layer\s+1|never\s+stored\s+through\s+this\s+ui)\b`)
	vanityCountRe  = regexp.MustCompile(`(?i)\b\d[\d,]*\s+(?:commits?|lines?\s+of\s+code|lines?\s+changed|files?\s+changed|steps?\s+audited|endpoints?\s+audited|batches?)\b`)
	inlineCodeRe   = regexp.MustCompile("`[^`\n]+`")
	rawURLRe       = regexp.MustCompile(`https?://[^\s)]+`)
	mdLinkLineRe   = regexp.MustCompile(`^\s*[-*]\s+(?:` + "`" + `\[T[1-4]\]` + "`" + `\s+)?\[[^\]]+\]\([^)]+\)`)
)

// ValidateCardQuality runs deterministic, fail-closed plain-English and signal
// checks on a Dreams card (atlas/territory, insight, or episode). It returns a
// slice of human-readable violation reasons; an empty slice means the card
// passes the quality gate.
func ValidateCardQuality(kind, origin string, meta CardMeta, body string) []string {
	var reasons []string
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "" {
		k = strings.ToLower(strings.TrimSpace(meta.Type))
	}
	orig := strings.ToLower(strings.TrimSpace(origin))
	if orig == "" {
		orig = strings.ToLower(strings.TrimSpace(meta.Origin))
	}
	if orig == "" && k == "insight" && len(meta.ExternalSources) > 0 {
		orig = "external"
	}

	title := strings.TrimSpace(meta.Title)
	desc := strings.TrimSpace(meta.Description)
	wtr := strings.TrimSpace(meta.WhenToRead)

	if title == "" {
		reasons = append(reasons, "missing title")
	}
	if desc == "" {
		reasons = append(reasons, "missing description")
	}
	if (k == "territory" || k == "atlas" || k == "insight") && meta.Status != "archived" && meta.Status != "graveyard" {
		if wtr == "" {
			reasons = append(reasons, "missing when_to_read trigger")
		}
	}

	// Plain-English checks on summary fields.
	for _, field := range []struct {
		name string
		val  string
	}{
		{"title", title},
		{"description", desc},
		{"when_to_read", wtr},
	} {
		if field.val == "" {
			continue
		}
		if strings.ContainsRune(field.val, '\u2014') {
			reasons = append(reasons, fmt.Sprintf("%s contains em dash", field.name))
		}
		if m := aiFillerWordRe.FindString(field.val); m != "" {
			reasons = append(reasons, fmt.Sprintf("%s contains AI filler (%q)", field.name, m))
		}
		if negParallelRe.MatchString(field.val) {
			reasons = append(reasons, fmt.Sprintf("%s uses negative-parallelism filler", field.name))
		}
		if m := metaCommentRe.FindString(field.val); m != "" {
			reasons = append(reasons, fmt.Sprintf("%s contains meta-commentary (%q)", field.name, m))
		}
		if m := vanityCountRe.FindString(field.val); m != "" {
			reasons = append(reasons, fmt.Sprintf("%s contains vanity count (%q)", field.name, m))
		}
		if field.name == "title" || field.name == "description" {
			if rawURLRe.MatchString(field.val) {
				reasons = append(reasons, fmt.Sprintf("%s contains raw URL", field.name))
			}
			if len(inlineCodeRe.FindAllString(field.val, -1)) >= 3 {
				reasons = append(reasons, fmt.Sprintf("%s dumps too many inline code symbols", field.name))
			}
		}
	}

	// Territory hygiene: never allow generic subfolder names.
	for _, t := range meta.Territories {
		if IsGenericSubfolderTerritory(t) {
			reasons = append(reasons, fmt.Sprintf("generic subfolder used as territory (%q)", t))
		}
	}

	// Body prose checks (outside fenced code blocks).
	prose := stripCodeFences(body)
	if m := aiFillerWordRe.FindString(prose); m != "" {
		reasons = append(reasons, fmt.Sprintf("body contains AI filler (%q)", m))
	}
	if negParallelRe.MatchString(prose) {
		reasons = append(reasons, "body uses negative-parallelism filler")
	}
	if m := metaCommentRe.FindString(prose); m != "" {
		reasons = append(reasons, fmt.Sprintf("body contains meta-commentary (%q)", m))
	}

	// Fail-closed substance & link-dump gate for active cards.
	if meta.Status != "archived" && meta.Status != "graveyard" {
		if orig == "external" {
			reasons = append(reasons, validateExternalInsightSubstance(meta, body)...)
		} else if k == "insight" {
			substantiveWords := countSubstantiveWords(body)
			if substantiveWords < 15 {
				reasons = append(reasons, "insight body lacks substantive plain-English prose")
			}
		} else if k == "territory" || k == "atlas" {
			substantiveWords := countSubstantiveWords(body)
			if substantiveWords < 15 {
				reasons = append(reasons, "atlas guide body lacks substantive rules")
			}
		}
	}

	return reasons
}

func validateExternalInsightSubstance(meta CardMeta, body string) []string {
	var reasons []string
	if len(meta.ExternalSources) == 0 {
		reasons = append(reasons, "external insight missing verified external sources")
	}
	for _, ext := range meta.ExternalSources {
		low := strings.ToLower(strings.TrimSpace(ext.URL))
		if strings.Contains(low, "google.com/search") || strings.Contains(low, "bing.com/search") || strings.Contains(low, "duckduckgo.com/?") {
			reasons = append(reasons, "external source is a bare search results URL")
			break
		}
	}

	substantive, linkLines, totalLines := splitBodySubstance(body)
	words := len(strings.Fields(substantive))
	if words < 25 {
		reasons = append(reasons, fmt.Sprintf("external insight is too thin (%d substantive words; shallow link dump)", words))
	}
	if totalLines > 0 && linkLines*2 > totalLines {
		reasons = append(reasons, "external insight is mostly raw links instead of plain-English analysis")
	}

	// Require a verdict/summary paragraph or at least two substantive sections
	// outside External Sources and Local Grounding.
	if !hasSummaryOrMultiSection(body) {
		reasons = append(reasons, "external insight missing plain-English summary or trade-off analysis")
	}
	return reasons
}

func stripCodeFences(body string) string {
	var out []string
	inFence := false
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if !inFence {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

func splitBodySubstance(body string) (substantive string, linkLines int, totalLines int) {
	var kept []string
	inSources := false
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		totalLines++
		if strings.HasPrefix(line, "## ") {
			low := strings.ToLower(line)
			if strings.Contains(low, "external sources") || strings.Contains(low, "local grounding") || strings.Contains(low, "provenance") {
				inSources = true
				continue
			}
			inSources = false
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}
		if inSources || mdLinkLineRe.MatchString(line) {
			linkLines++
			continue
		}
		if strings.HasPrefix(line, "- **Read when**:") || strings.HasPrefix(line, "- **Proof Tier**:") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, " "), linkLines, totalLines
}

func countSubstantiveWords(body string) int {
	substantive, _, _ := splitBodySubstance(body)
	return len(strings.Fields(substantive))
}

func hasSummaryOrMultiSection(body string) bool {
	hasLeadProse := false
	substantiveSections := 0
	seenH2 := false
	inIgnored := false
	for _, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "# ") {
			continue
		}
		if strings.HasPrefix(line, "## ") {
			seenH2 = true
			low := strings.ToLower(line)
			if strings.Contains(low, "external sources") || strings.Contains(low, "local grounding") || strings.Contains(low, "provenance") {
				inIgnored = true
			} else {
				inIgnored = false
				substantiveSections++
			}
			continue
		}
		if !seenH2 && !strings.HasPrefix(line, "- ") && len(strings.Fields(line)) >= 6 {
			hasLeadProse = true
		}
		if inIgnored {
			continue
		}
	}
	return hasLeadProse || substantiveSections >= 2
}
