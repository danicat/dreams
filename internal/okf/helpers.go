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
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	slugCleanRe       = regexp.MustCompile(`[^a-z0-9]+`)
	whitespaceRunRe   = regexp.MustCompile(`[\r\n\t]+`)
	leadingMDPrefixRe = regexp.MustCompile(`^[#>*\-]+\s*`)
	doubleDashRe      = regexp.MustCompile(`\s+--\s+`)
	emDashRe          = regexp.MustCompile(`\s*\x{2014}\s*`)
	multiSpaceRe      = regexp.MustCompile(` {2,}`)
	shortcutTagRe     = regexp.MustCompile(`(^|[^A-Za-z0-9:/])::([a-z][a-z0-9_-]*)`)
	cueTriggerPrefix  = regexp.MustCompile(`(?i)^(?:read\s+when\s*:?\s*|read\s+before\s+|use\s+when\s*:?\s*|open\s+when\s*:?\s*|when\s+)`)
	cueSummaryPrefix  = regexp.MustCompile(`(?i)^(?:covers\s*:?\s*|specifies\s*:?\s*|documents\s*:?\s*|defines\s*:?\s*)`)
	epDateRe          = regexp.MustCompile(`^(\d{4})(\d{2})(\d{2})_`)
)

// territoryAliases contains only the canonical singular-to-plural alias.
var territoryAliases = map[string]string{
	"dream": "dreams",
}

var legacyTierMap = map[string]string{
	"T1": "direct",
	"T2": "secondary",
	"T3": "secondary",
	"T4": "secondary",
	"T5": "secondary",
}

// GenericWorkspaceMarkers lists boilerplate filenames and top-level directory
// names that are rejected as repo-distinctive workspace markers.
var GenericWorkspaceMarkers = map[string]struct{}{
	"makefile": {}, "go.mod": {}, "go.sum": {}, "readme.md": {}, "license": {}, "license.md": {},
	"changelog.md": {}, "contributing.md": {}, "architecture.md": {}, "gemini.md": {}, "agents.md": {},
	"claude.md": {}, "runbook.md": {}, "editorial.md": {}, "dockerfile": {}, "docker-compose.yml": {},
	"package.json": {}, "package-lock.json": {}, "tsconfig.json": {}, "pyproject.toml": {}, "uv.lock": {},
	"plugin.json": {}, "mcp_config.json": {}, "firebase.json": {}, "firestore.rules": {}, "gdd.md": {},
	"rules/agents.md": {}, "assets/logo.svg": {}, "check_env.sh": {}, "conversation_summaries.db": {},
	"skills": {}, "mcp": {}, "cmd": {}, "internal": {}, "pkg": {}, "src": {}, "lib": {},
	"web": {}, "public": {}, "assets": {}, "build": {}, "dist": {}, "docs": {}, "rules": {}, "prompts": {},
	"test": {}, "tests": {}, "scripts": {}, "examples": {}, "tools": {}, "data": {}, "content": {},
	"analytics": {}, "campaigns": {}, "games": {}, "launchagents": {},
}

func slugifyRaw(text string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = 64
	}
	slug := slugCleanRe.ReplaceAllString(strings.ToLower(text), "-")
	slug = strings.Trim(slug, "-")
	if len(slug) > maxLen {
		slug = strings.Trim(slug[:maxLen], "-")
	}
	return slug
}

// Slugify converts text to a lowercase hyphen-delimited slug capped at maxLen
// characters (default 64 when maxLen <= 0). Empty inputs return "untitled".
func Slugify(text string, maxLen int) string {
	if slug := slugifyRaw(text, maxLen); slug != "" {
		return slug
	}
	return "untitled"
}

// GenericSubfolderTerritories lists generic subfolder and boilerplate names
// that must never be used as project territory slugs.
var GenericSubfolderTerritories = map[string]struct{}{
	"internal": {}, "cmd": {}, "docs": {}, "doc": {}, "ui": {}, "examples": {}, "example": {},
	"mcp": {}, "pkg": {}, "src": {}, "lib": {}, "web": {}, "public": {}, "assets": {},
	"build": {}, "dist": {}, "rules": {}, "prompts": {}, "test": {}, "tests": {},
	"scripts": {}, "tools": {}, "data": {}, "content": {}, "bin": {}, "config": {}, "configs": {},
	"api": {}, "app": {}, "client": {}, "server": {}, "common": {}, "shared": {},
	"utils": {}, "util": {}, "helpers": {}, "types": {}, "models": {}, "views": {},
	"components": {}, "pages": {}, "styles": {}, "static": {}, "migrations": {},
	"fixtures": {}, "mocks": {}, "vendor": {}, "node-modules": {}, "node_modules": {},
	"tmp": {}, "temp": {}, "untitled": {}, "unknown": {}, "misc": {},
	"workspace": {}, "worktrees": {}, "repo": {}, "project": {}, "projects": {},
	"plugin": {}, "plugins": {},
}

// IsGenericSubfolderTerritory reports whether raw canonicalizes to a generic
// subfolder name (such as internal, cmd, docs, ui, examples, or mcp) rather
// than a real repository name.
func IsGenericSubfolderTerritory(raw string) bool {
	slug := slugifyRaw(raw, 64)
	if slug == "" {
		return false
	}
	_, generic := GenericSubfolderTerritories[slug]
	return generic
}

// CanonicalizeTerritory slugifies raw, strips repository subfolder paths down
// to the real repository name, maps the "dream" alias to "dreams", and rejects
// generic subfolder names (internal, cmd, docs, ui, examples, mcp, etc.).
// Empty, symbol-only, or generic subfolder inputs return "".
func CanonicalizeTerritory(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.ContainsAny(trimmed, `/\`) {
		if resolved := territoryFromPathString(trimmed); resolved != "" {
			return resolved
		}
		return ""
	}
	slug := slugifyRaw(trimmed, 64)
	if canon, ok := territoryAliases[slug]; ok {
		slug = canon
	}
	if _, generic := GenericSubfolderTerritories[slug]; generic {
		return ""
	}
	return slug
}

// ResolveRepoTerritory resolves a local workspace or subdirectory path to its
// real repository territory slug. It walks upward looking for a .git directory
// or worktree .git file so git worktrees and subdirectories (e.g.
// <repo>/internal/engine or .../worktrees/T-0338) always map to the real
// repository name rather than a subfolder or ticket ID.
func ResolveRepoTerritory(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	cleaned := filepath.Clean(trimmed)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	if eval, err := filepath.EvalSymlinks(cleaned); err == nil {
		cleaned = eval
	}

	cur := cleaned
	if info, err := os.Stat(cur); err == nil && !info.IsDir() {
		cur = filepath.Dir(cur)
	}
	for {
		gitPath := filepath.Join(cur, ".git")
		if info, err := os.Stat(gitPath); err == nil {
			if info.IsDir() {
				if slug := CanonicalizeTerritory(filepath.Base(cur)); slug != "" {
					return slug
				}
			} else {
				if mainRoot := resolveWorktreeMainRoot(cur, gitPath); mainRoot != "" {
					if slug := CanonicalizeTerritory(filepath.Base(mainRoot)); slug != "" {
						return slug
					}
				}
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	if slug := territoryFromPathString(cleaned); slug != "" {
		return slug
	}
	return CanonicalizeTerritory(filepath.Base(cleaned))
}

func resolveWorktreeMainRoot(worktreeDir, gitFile string) string {
	data, err := os.ReadFile(gitFile)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToLower(line), "gitdir:") {
			continue
		}
		rawTarget := strings.TrimSpace(line[len("gitdir:"):])
		if rawTarget == "" {
			continue
		}
		if !filepath.IsAbs(rawTarget) {
			rawTarget = filepath.Join(worktreeDir, rawTarget)
		}
		rawTarget = filepath.Clean(rawTarget)
		slashed := filepath.ToSlash(rawTarget)
		if idx := strings.Index(slashed, "/.git/worktrees/"); idx > 0 {
			return filepath.FromSlash(slashed[:idx])
		}
		if strings.HasSuffix(slashed, "/.git") {
			return filepath.FromSlash(strings.TrimSuffix(slashed, "/.git"))
		}
	}
	return ""
}

func territoryFromPathString(p string) string {
	slashed := filepath.ToSlash(strings.TrimSpace(p))
	parts := strings.Split(slashed, "/")
	for i, part := range parts {
		low := strings.ToLower(part)
		if (low == "projects" || low == "plugins") && i+1 < len(parts) {
			if slug := slugifyRaw(parts[i+1], 64); slug != "" {
				if canon, ok := territoryAliases[slug]; ok {
					slug = canon
				}
				if _, generic := GenericSubfolderTerritories[slug]; !generic {
					return slug
				}
			}
		}
	}
	isAbs := strings.HasPrefix(slashed, "/") || (len(slashed) >= 2 && slashed[1] == ':')
	if isAbs {
		// For absolute paths outside projects/ or plugins/ (for example temp test
		// dirs or custom checkouts), use the final directory name unless generic.
		base := filepath.Base(strings.TrimRight(slashed, "/"))
		if base == "" || base == "." || base == "/" {
			return ""
		}
		slug := slugifyRaw(base, 64)
		if canon, ok := territoryAliases[slug]; ok {
			slug = canon
		}
		if _, generic := GenericSubfolderTerritories[slug]; generic {
			return ""
		}
		return slug
	}
	// Relative path like "dreams/internal/engine" -> first non-generic segment.
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") {
			continue
		}
		slug := slugifyRaw(part, 64)
		if canon, ok := territoryAliases[slug]; ok {
			slug = canon
		}
		if slug == "" {
			continue
		}
		if _, generic := GenericSubfolderTerritories[slug]; generic {
			return ""
		}
		return slug
	}
	return ""
}

// SafeInline flattens untrusted card strings into a single safe line by
// replacing newlines/tabs with spaces, stripping leading Markdown formatting
// prefixes, and truncating to maxChars runes (when maxChars > 0).
func SafeInline(text string, maxChars int) string {
	s := strings.TrimSpace(whitespaceRunRe.ReplaceAllString(text, " "))
	s = leadingMDPrefixRe.ReplaceAllString(s, "")
	if maxChars > 0 {
		runes := []rune(s)
		if len(runes) > maxChars {
			return string(runes[:maxChars])
		}
	}
	return s
}

// SanitizeProse normalizes prose on write: removes em dashes, double-dash
// separators, and accidental shortcut prefixes, and collapses repeated spaces.
func SanitizeProse(text string) string {
	if text == "" {
		return ""
	}
	out := emDashRe.ReplaceAllString(text, ", ")
	out = strings.ReplaceAll(out, "\u2013", "-")
	out = doubleDashRe.ReplaceAllString(out, ", ")
	out = shortcutTagRe.ReplaceAllString(out, "${1}${2}")
	out = multiSpaceRe.ReplaceAllString(out, " ")
	return strings.TrimSpace(out)
}

// ClipProse clamps prose cleanly at sentence or word boundaries without
// mid-word truncation. maxChars defaults to 220 when <= 0.
func ClipProse(text string, maxChars int) string {
	if maxChars <= 0 {
		maxChars = 220
	}
	s := strings.TrimSpace(text)
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	window := string(runes[:maxChars])
	minIdx := int(float64(maxChars) * 0.55)
	for _, sep := range []string{". ", "; ", ", "} {
		if idx := strings.LastIndex(window, sep); idx >= 0 && utf8.RuneCountInString(window[:idx]) >= minIdx {
			return strings.TrimRight(window[:idx], ".,;:") + "."
		}
	}
	if space := strings.LastIndex(window, " "); space > 0 {
		return strings.TrimRight(window[:space], ".,;:") + "."
	}
	return strings.TrimRight(window, ".,;:") + "."
}

// CleanTrigger normalizes a card's when_to_read cue, stripping boilerplate
// trigger prefixes and capitalizing the leading letter. maxChars defaults to 200.
func CleanTrigger(text string, maxChars int) string {
	if maxChars <= 0 {
		maxChars = 200
	}
	cleaned := SanitizeProse(text)
	cleaned = whitespaceRunRe.ReplaceAllString(cleaned, " ")
	cleaned = leadingMDPrefixRe.ReplaceAllString(cleaned, "")
	cleaned = strings.TrimSpace(cueTriggerPrefix.ReplaceAllString(cleaned, ""))
	cleaned = capitalizeFirst(cleaned)
	return ClipProse(cleaned, maxChars)
}

// CleanSummary normalizes a card's description summary, stripping boilerplate
// lead-in verbs and capitalizing the leading letter. maxChars defaults to 220.
func CleanSummary(text string, maxChars int) string {
	if maxChars <= 0 {
		maxChars = 220
	}
	cleaned := SanitizeProse(text)
	cleaned = whitespaceRunRe.ReplaceAllString(cleaned, " ")
	cleaned = leadingMDPrefixRe.ReplaceAllString(cleaned, "")
	cleaned = strings.TrimSpace(cueSummaryPrefix.ReplaceAllString(cleaned, ""))
	cleaned = capitalizeFirst(cleaned)
	return ClipProse(cleaned, maxChars)
}

func capitalizeFirst(s string) string {
	if s == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

// IsValidWorkspaceMarker returns true only for repo-distinctive relative
// markers, rejecting absolute/dot paths, null bytes, backslashes, parent
// traversal, boilerplate filenames, and other territory slugs.
func IsValidWorkspaceMarker(raw, ownSlug string, allSlugs map[string]struct{}) bool {
	rawTrim := strings.TrimSpace(raw)
	if rawTrim == "" {
		return false
	}
	if strings.ContainsRune(rawTrim, '\x00') || strings.Contains(rawTrim, `\`) || strings.Contains(rawTrim, "..") {
		return false
	}
	if len(rawTrim) >= 2 && rawTrim[1] == ':' {
		return false
	}
	if strings.HasPrefix(rawTrim, ".") || strings.HasPrefix(rawTrim, "~") || strings.HasPrefix(rawTrim, "/") || filepath.IsAbs(rawTrim) {
		return false
	}
	s := strings.TrimSpace(strings.Trim(rawTrim, "/"))
	if s == "" {
		return false
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, ".") || strings.HasPrefix(low, "~") || strings.HasPrefix(low, "/") {
		return false
	}
	rawParts := strings.Split(low, "/")
	parts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if p == "" {
			continue
		}
		if p == ".." || strings.HasPrefix(p, ".") {
			return false
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return false
	}
	if _, generic := GenericWorkspaceMarkers[low]; generic {
		return false
	}
	if len(parts) == 1 {
		if _, generic := GenericWorkspaceMarkers[parts[0]]; generic {
			return false
		}
		if len(allSlugs) > 0 && ownSlug != "" && parts[0] != strings.ToLower(ownSlug) {
			if _, isOtherSlug := allSlugs[parts[0]]; isOtherSlug {
				return false
			}
		}
	}
	return true
}

// EpisodeDateFromID extracts the leading YYYYMMDD_ calendar date from an
// episode ID. If absent or invalid, it returns fallback (or today's UTC date
// when fallback is zero).
func EpisodeDateFromID(epID string, fallback time.Time) time.Time {
	if m := epDateRe.FindStringSubmatch(strings.TrimSpace(epID)); m != nil {
		y, err1 := strconv.Atoi(m[1])
		mo, err2 := strconv.Atoi(m[2])
		d, err3 := strconv.Atoi(m[3])
		if err1 == nil && err2 == nil && err3 == nil {
			t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
			if t.Year() == y && int(t.Month()) == mo && t.Day() == d {
				return t
			}
		}
	}
	if !fallback.IsZero() {
		u := fallback.UTC()
		return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
	}
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// NormalizeEvidence maps raw evidence strings and legacy T1..T5 tiers to
// "direct" or "secondary", falling back to defaultLevel (or "direct" if empty).
func NormalizeEvidence(raw, defaultLevel string) string {
	if defaultLevel == "" {
		defaultLevel = "direct"
	}
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	if low == "direct" || low == "secondary" {
		return low
	}
	upper := strings.Trim(strings.ToUpper(s), "[]")
	if mapped, ok := legacyTierMap[upper]; ok {
		return mapped
	}
	return defaultLevel
}
