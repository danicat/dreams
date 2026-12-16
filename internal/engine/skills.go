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

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/danicat/dreams/internal/okf"
)

// SkillCatalog holds portable skill summaries scanned from host directories
// so Associative Reduce avoids restating already-documented skill rules.
type SkillCatalog struct {
	Builtin            []string
	Installed          []string
	LocalInstalled     []string
	BuiltinAliases     []string
	BuiltinSummaries   map[string]string
	InstalledSummaries map[string]string
}

var (
	reHeadingPrefix = regexp.MustCompile(`^\d+\.\s*`)
	reListPrefix    = regexp.MustCompile(`^(?:[-*]|\d+\.)\s+`)
	reMultiSpace    = regexp.MustCompile(`\s+`)
	reCodeSpan      = regexp.MustCompile("`([A-Za-z0-9_./:@-]+)`")
	reSkillMDRef    = regexp.MustCompile(`\bskills/([a-z][a-z0-9_-]{1,48})/SKILL\.md\b`)
)

var (
	episodeSkillStopwords = map[string]struct{}{
		"call": {}, "calls": {}, "command": {}, "commands": {}, "error": {}, "errors": {},
		"existing-skill": {}, "existing-skill-name": {}, "flag": {}, "flags": {},
		"instruction": {}, "instructions": {}, "name": {}, "new-name": {}, "new-skill": {},
		"output": {}, "owned-skill": {}, "page": {}, "pages": {}, "skill": {},
		"skilla": {}, "skillb": {}, "skill-name": {}, "skills": {}, "split": {},
		"test": {}, "tests": {},
	}
	skillAffixStopwords = map[string]struct{}{
		"agy": {}, "antigravity": {}, "development": {}, "dev": {}, "guide": {},
		"navigation": {}, "settings": {}, "native": {}, "migrate": {},
	}
	overlapStopwords = map[string]struct{}{
		"about": {}, "active": {}, "after": {}, "agent": {}, "agents": {}, "also": {},
		"antigravity": {}, "before": {}, "build": {}, "building": {}, "check": {}, "code": {},
		"create": {}, "default": {}, "file": {}, "files": {}, "from": {}, "guide": {},
		"host": {}, "into": {}, "local": {}, "manage": {}, "model": {}, "models": {},
		"only": {}, "open": {}, "over": {}, "page": {}, "path": {}, "read": {}, "rule": {},
		"rules": {}, "server": {}, "servers": {}, "session": {}, "skill": {}, "skills": {},
		"state": {}, "step": {}, "steps": {}, "task": {}, "tasks": {}, "that": {}, "them": {},
		"this": {}, "tool": {}, "tools": {}, "turn": {}, "user": {}, "users": {}, "using": {},
		"view": {}, "when": {}, "with": {}, "work": {}, "workspace": {},
	}
)

// ScanSkills scans builtin, local, and plugin skill directories for SKILL.md files.
func ScanSkills(skillsDir, builtinDir, pluginsDir, contextText string) SkillCatalog {
	builtinDesc := make(map[string]string)
	installedDesc := make(map[string]string)
	localNames := make(map[string]struct{})
	builtinAliases := make(map[string]struct{})
	contextLower := strings.ToLower(contextText)

	if entries, err := os.ReadDir(builtinDir); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			smd := filepath.Join(builtinDir, ent.Name(), "SKILL.md")
			if !isRegularFile(smd) {
				continue
			}
			cname := readSkillFrontmatterName(smd, ent.Name())
			if s := okf.Slugify(cname, 64); s != "" {
				builtinAliases[s] = struct{}{}
			}
			if s := okf.Slugify(ent.Name(), 64); s != "" {
				builtinAliases[s] = struct{}{}
			}
			if _, exists := builtinDesc[cname]; !exists {
				summary := extractSkillSummary(smd, 380, true)
				if builtinOverlapsContext(cname, summary, smd, contextLower) {
					if rules := extractBuiltinDocumentedRules(smd, 1300); rules != "" {
						summary = fmt.Sprintf("%s [Documented out of the box: %s]", summary, rules)
					}
				}
				builtinDesc[cname] = summary
			}
		}
	}

	recordInstalled := func(sdir string, dirName string, isLocal bool) {
		smd := filepath.Join(sdir, "SKILL.md")
		if !isRegularFile(smd) {
			return
		}
		cname := readSkillFrontmatterName(smd, dirName)
		if _, isBuiltin := builtinDesc[cname]; isBuiltin {
			return
		}
		if _, isAlias := builtinAliases[okf.Slugify(cname, 64)]; isAlias {
			return
		}
		if _, isAlias := builtinAliases[okf.Slugify(dirName, 64)]; isAlias {
			return
		}
		if _, exists := installedDesc[cname]; !exists {
			installedDesc[cname] = extractSkillSummary(smd, 380, true)
		}
		if isLocal {
			localNames[cname] = struct{}{}
		}
	}

	if entries, err := os.ReadDir(skillsDir); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			recordInstalled(filepath.Join(skillsDir, ent.Name()), ent.Name(), true)
		}
	}

	if plugs, err := os.ReadDir(pluginsDir); err == nil {
		for _, plug := range plugs {
			if !plug.IsDir() {
				continue
			}
			pskills := filepath.Join(pluginsDir, plug.Name(), "skills")
			entries, err := os.ReadDir(pskills)
			if err != nil {
				continue
			}
			for _, ent := range entries {
				if !ent.IsDir() {
					continue
				}
				recordInstalled(filepath.Join(pskills, ent.Name()), ent.Name(), false)
			}
		}
	}

	return SkillCatalog{
		Builtin:            sortedKeys(builtinDesc),
		Installed:          sortedKeys(installedDesc),
		LocalInstalled:     sortedSetKeys(localNames),
		BuiltinAliases:     sortedSetKeys(builtinAliases),
		BuiltinSummaries:   builtinDesc,
		InstalledSummaries: installedDesc,
	}
}

// CompactGlobalSkillContext formats installed and built-in skills as a single
// compact comma-separated list of names so spatial prompts do not burn tens of
// thousands of redundant tokens repeating full skill descriptions per territory.
func CompactGlobalSkillContext(cat SkillCatalog) []string {
	var out []string
	if len(cat.Builtin) > 0 {
		out = append(out, "Built-in skills (already documented out of the box): "+strings.Join(cat.Builtin, ", "))
	}
	if len(cat.Installed) > 0 {
		out = append(out, "Installed skills: "+strings.Join(cat.Installed, ", "))
	}
	return out
}

// ExtractEpisodeReferencedSkills finds SKILL.md-referenced skills in episode text.
func ExtractEpisodeReferencedSkills(blobs []string, exclude map[string]struct{}) []string {
	found := make(map[string]struct{})
	for _, blob := range blobs {
		for _, m := range reSkillMDRef.FindAllStringSubmatch(blob, -1) {
			if len(m) < 2 {
				continue
			}
			sk := okf.Slugify(m[1], 64)
			if sk == "" {
				continue
			}
			if _, stop := episodeSkillStopwords[sk]; stop {
				continue
			}
			if _, ex := exclude[sk]; ex {
				continue
			}
			found[sk] = struct{}{}
		}
	}
	return sortedSetKeys(found)
}

func readSkillFrontmatterName(skillMD, fallback string) string {
	raw, err := os.ReadFile(skillMD)
	if err != nil {
		return fallback
	}
	head := string(raw)
	if len(head) > 1500 {
		head = head[:1500]
	}
	if !strings.HasPrefix(head, "---") {
		return fallback
	}
	parts := strings.SplitN(head, "---", 3)
	if len(parts) < 3 {
		return fallback
	}
	for _, line := range strings.Split(parts[1], "\n") {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "name:") {
			val := strings.TrimSpace(strings.TrimPrefix(s, "name:"))
			val = strings.Trim(val, `"'`)
			if val != "" {
				return val
			}
		}
	}
	return fallback
}

func extractSkillSummary(skillMD string, maxChars int, includeHeadings bool) string {
	raw, err := os.ReadFile(skillMD)
	if err != nil {
		return ""
	}
	full := string(raw)
	head := full
	if len(head) > 3500 {
		head = head[:3500]
	}
	desc := ""
	if strings.HasPrefix(head, "---") {
		parts := strings.SplitN(head, "---", 3)
		if len(parts) >= 3 {
			lines := strings.Split(parts[1], "\n")
			for i, line := range lines {
				s := strings.TrimSpace(line)
				if !strings.HasPrefix(s, "description:") {
					continue
				}
				val := strings.TrimSpace(strings.TrimPrefix(s, "description:"))
				if val == ">" || val == ">-" || val == "|" || val == "|-" || val == "" {
					var folded []string
					for _, nxt := range lines[i+1:] {
						if nxt != "" && !strings.HasPrefix(nxt, " ") && !strings.HasPrefix(nxt, "\t") {
							break
						}
						if t := strings.TrimSpace(nxt); t != "" {
							folded = append(folded, t)
						}
					}
					desc = strings.Join(folded, " ")
				} else {
					desc = strings.Trim(val, `"'`)
				}
				desc = strings.TrimSpace(reMultiSpace.ReplaceAllString(desc, " "))
				break
			}
		}
	}
	out := okf.ClipProse(desc, maxChars)
	if !includeHeadings {
		return out
	}
	var headings []string
	seen := make(map[string]struct{})
	inFence := false
	for _, ln := range strings.Split(full, "\n") {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if strings.HasPrefix(ln, "## ") || strings.HasPrefix(ln, "### ") {
			h := strings.TrimSpace(strings.TrimLeft(ln, "#"))
			h = strings.TrimSpace(reHeadingPrefix.ReplaceAllString(h, ""))
			if h != "" {
				if _, dup := seen[h]; !dup {
					seen[h] = struct{}{}
					headings = append(headings, h)
					if len(headings) >= 10 {
						break
					}
				}
			}
		}
	}
	if len(headings) > 0 {
		sec := fmt.Sprintf("[Sections: %s]", strings.Join(headings, "; "))
		if out != "" {
			return out + " " + sec
		}
		return sec
	}
	return out
}

func extractBuiltinDocumentedRules(skillMD string, maxChars int) string {
	raw, err := os.ReadFile(skillMD)
	if err != nil {
		return ""
	}
	full := string(raw)
	body := full
	if strings.HasPrefix(full, "---") && strings.Count(full, "---") >= 2 {
		parts := strings.SplitN(full, "---", 3)
		if len(parts) == 3 {
			body = parts[2]
		}
	}
	var snippets []string
	totalLen := 0
	inFence := false
	for _, line := range strings.Split(body, "\n") {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "```") {
			inFence = !inFence
			continue
		}
		if inFence || s == "" {
			continue
		}
		if strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "* ") || reListPrefix.MatchString(s) {
			clean := reListPrefix.ReplaceAllString(s, "")
			clean = strings.TrimSpace(reMultiSpace.ReplaceAllString(clean, " "))
			if strings.Contains(clean, "`") || len(clean) >= 35 {
				clip := okf.ClipProse(clean, 180)
				snippets = append(snippets, clip)
				totalLen += len(clip)
			}
		} else if strings.HasPrefix(s, "|") && strings.Contains(s, "`") && !strings.Contains(s, "---") {
			rawCols := strings.Split(strings.Trim(s, "|"), "|")
			var cols []string
			for _, c := range rawCols {
				if tc := strings.TrimSpace(c); tc != "" {
					cols = append(cols, tc)
				}
			}
			if len(cols) >= 2 {
				clip := okf.ClipProse(fmt.Sprintf("%s: %s", cols[0], cols[len(cols)-1]), 180)
				snippets = append(snippets, clip)
				totalLen += len(clip)
			}
		}
		if totalLen >= maxChars*2 {
			break
		}
	}
	if len(snippets) == 0 {
		return ""
	}
	return okf.ClipProse(strings.Join(snippets, " | "), maxChars)
}

func builtinOverlapsContext(skillName, summary, skillMD, contextLower string) bool {
	if contextLower == "" {
		return false
	}
	slug := okf.Slugify(skillName, 64)
	if slug != "" && strings.Contains(contextLower, slug) {
		return true
	}
	var stems []string
	for _, t := range strings.Split(slug, "-") {
		if t == "" {
			continue
		}
		if _, stop := skillAffixStopwords[t]; !stop {
			stems = append(stems, t)
		}
	}
	if len(stems) > 0 && strings.Contains(contextLower, strings.Join(stems, "-")) {
		return true
	}
	spans := make(map[string]struct{})
	addSpans := func(src string, minLen int) {
		for _, m := range reCodeSpan.FindAllStringSubmatch(src, -1) {
			if len(m) < 2 {
				continue
			}
			tok := strings.ToLower(strings.TrimSpace(m[1]))
			if len(tok) < minLen {
				continue
			}
			if _, stop := overlapStopwords[tok]; stop {
				continue
			}
			spans[tok] = struct{}{}
		}
	}
	addSpans(summary, 4)
	if raw, err := os.ReadFile(skillMD); err == nil {
		addSpans(string(raw), 5)
	}
	hits := 0
	for tok := range spans {
		if strings.Contains(contextLower, tok) {
			hits++
			if hits >= 2 {
				return true
			}
		}
	}
	return false
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedSetKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
