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

// Package hook implements the low-latency Antigravity SessionStart and
// PreInvocation hooks for Dreams. It reads the precomputed manifest.json
// directly without importing any LLM or consolidation engine packages.
package hook

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/transcript"
)

const (
	// MaxInjectChars caps the rendered systemMessage length.
	MaxInjectChars = 3200
	// MaxAtlas caps the number of atlas territory cards injected per session.
	MaxAtlas = 2
	// MaxInsights caps the number of unified insight cards injected per session.
	MaxInsights = 6
)

// SessionStartInput represents the JSON payload delivered on stdin to the
// Antigravity SessionStart hook.
type SessionStartInput struct {
	TranscriptPath string          `json:"transcriptPath"`
	SessionID      string          `json:"sessionId"`
	ConversationID string          `json:"conversationId"`
	WorkspacePaths json.RawMessage `json:"workspacePaths"`
	CWD            string          `json:"cwd"`
	InvocationNum  *int            `json:"invocationNum,omitempty"`
}

type hookOutput struct {
	InjectSteps []injectStep `json:"injectSteps,omitempty"`
}

type injectStep struct {
	SystemMessage systemMessageBody `json:"systemMessage"`
}

type systemMessageMetadata struct {
	UserMarkdown string `json:"user_markdown,omitempty"`
}

type systemMessageBody struct {
	SystemMessage string                 `json:"systemMessage"`
	Metadata      *systemMessageMetadata `json:"metadata,omitempty"`
}

type manifestDoc struct {
	UpdatedAt string            `json:"updated_at"`
	Atlas     []manifestAtlas   `json:"atlas"`
	Insights  []manifestInsight `json:"insights"`
}

type manifestAtlas struct {
	Slug             string   `json:"slug"`
	Path             string   `json:"path"`
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	WhenToRead       string   `json:"when_to_read"`
	WorkspaceMarkers []string `json:"workspace_markers"`
	ADRTitles        []string `json:"adr_titles"`
}

type manifestInsight struct {
	Slug        string   `json:"slug"`
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	WhenToRead  string   `json:"when_to_read"`
	Origin      string   `json:"origin"`
	Score       int      `json:"score"`
	ProofTier   string   `json:"proof_tier"`
	Territories []string `json:"territories"`
}

type injectTelemetryEvent struct {
	TS              string   `json:"ts"`
	Event           string   `json:"event"`
	SessionID       string   `json:"session_id"`
	Workspace       string   `json:"workspace"`
	AtlasOffered    []string `json:"atlas_offered"`
	InsightsOffered []string `json:"insights_offered"`
}

type matchedInsight struct {
	block   string
	relPath string
	absPath string
	title   string
	origin  string
	tier    string
}

// RunSessionStart reads the SessionStart JSON payload from r, builds the
// injection response for okfDir, and writes the JSON response to w.
func RunSessionStart(r io.Reader, w io.Writer, okfDir string) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("read session start input: %w", err)
	}
	binPath, err := os.Executable()
	if err != nil || strings.TrimSpace(binPath) == "" {
		binPath = "dreams"
	}
	out, err := BuildSessionStart(raw, okfDir, binPath)
	if err != nil {
		return err
	}
	_, err = w.Write(append(out, '\n'))
	return err
}

// BuildSessionStart computes the SessionStart hook JSON response from
// inputJSON using the precomputed manifest.json in okfDir.
func BuildSessionStart(inputJSON []byte, okfDir string, binPath string) ([]byte, error) {
	input, err := parseHookInput(inputJSON)
	if err != nil {
		return nil, fmt.Errorf("parse session start payload: %w", err)
	}
	if binPath == "" {
		binPath = "dreams"
	}
	if isSubagentOrDreamSession(input.TranscriptPath) {
		return []byte("{}"), nil
	}

	manifestPath := filepath.Join(okfDir, "manifest.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return marshalMessage(renderUninitializedMessage(okfDir, binPath), "")
		}
		return nil, fmt.Errorf("read manifest %s: %w", manifestPath, err)
	}

	var manifest manifestDoc
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", manifestPath, err)
	}
	if len(manifest.Atlas) == 0 && len(manifest.Insights) == 0 {
		return marshalMessage(renderUninitializedMessage(okfDir, binPath), "")
	}

	return buildInjection(input, manifest, okfDir, binPath, false)
}

func buildInjection(input SessionStartInput, manifest manifestDoc, okfDir, binPath string, isRefresh bool) ([]byte, error) {
	rootHandle, err := fsutil.OpenRoot(okfDir)
	if err != nil {
		return nil, fmt.Errorf("open dreams root %s: %w", okfDir, err)
	}
	defer rootHandle.Close()

	absRoot := resolveDir(okfDir)

	rawWS := parseWorkspacePaths(input.WorkspacePaths)
	if input.CWD != "" && !containsString(rawWS, input.CWD) {
		rawWS = append(rawWS, input.CWD)
	}
	workspaceRoots := filterWorkspaceRoots(rawWS)

	matchedAtlas := matchAtlas(manifest.Atlas, workspaceRoots)
	matchedSlugs := make(map[string]struct{}, len(matchedAtlas))
	var validAtlas []manifestAtlas
	var offeredAtlasPaths []string
	for _, a := range matchedAtlas {
		if _, ok := safeCardPath(absRoot, rootHandle, a.Path); !ok {
			continue
		}
		validAtlas = append(validAtlas, a)
		offeredAtlasPaths = append(offeredAtlasPaths, a.Path)
		slug := okf.CanonicalizeTerritory(a.Slug)
		if slug != "" {
			matchedSlugs[slug] = struct{}{}
		}
	}

	var linkedInsights []matchedInsight
	for _, ins := range manifest.Insights {
		if len(matchedSlugs) == 0 || !intersectsTerritories(ins.Territories, matchedSlugs) {
			continue
		}
		absPath, ok := safeCardPath(absRoot, rootHandle, ins.Path)
		if !ok {
			continue
		}
		linkedInsights = append(linkedInsights, matchedInsight{
			block:   formatInsightBlock(ins, absPath),
			relPath: ins.Path,
			absPath: absPath,
			title:   okf.SafeInline(ins.Title, 100),
			origin:  okf.SafeInline(ins.Origin, 16),
			tier:    okf.SafeInline(ins.ProofTier, 8),
		})
		if len(linkedInsights) >= MaxInsights {
			break
		}
	}

	keptInsights := linkedInsights
	message := renderMessage(absRoot, rootHandle, binPath, validAtlas, insightBlocksOf(keptInsights), matchedSlugs, isRefresh)
	for len([]rune(message)) > MaxInjectChars && len(keptInsights) > 0 {
		keptInsights = keptInsights[:len(keptInsights)-1]
		message = renderMessage(absRoot, rootHandle, binPath, validAtlas, insightBlocksOf(keptInsights), matchedSlugs, isRefresh)
	}

	keptInsightPaths := make([]string, 0, len(keptInsights))
	var highlightInsights []matchedInsight
	for _, ins := range keptInsights {
		keptInsightPaths = append(keptInsightPaths, ins.relPath)
		if ins.origin == "external" || ins.origin == "merged" || ins.tier != "" {
			highlightInsights = append(highlightInsights, ins)
		}
	}

	if os.Getenv("DREAM_DISABLE_TELEMETRY") != "1" {
		appendInjectTelemetry(okfDir, input, workspaceRoots, offeredAtlasPaths, keptInsightPaths)
	}

	userMD := formatInsightUserMarkdown(highlightInsights)
	return marshalMessage(message, userMD)
}

func insightBlocksOf(items []matchedInsight) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, len(items))
	for i, d := range items {
		out[i] = d.block
	}
	return out
}

func formatInsightUserMarkdown(insights []matchedInsight) string {
	if len(insights) == 0 {
		return ""
	}
	parts := make([]string, 0, len(insights))
	for _, d := range insights {
		label := d.title
		if label == "" {
			label = filepath.Base(d.relPath)
		}
		link := fmt.Sprintf("[%s](file://%s)", label, filepath.ToSlash(d.absPath))
		if d.tier != "" {
			link += fmt.Sprintf(" (`%s`)", d.tier)
		}
		parts = append(parts, link)
	}
	prefix := "💡 **Insight**"
	if len(parts) > 1 {
		prefix = "💡 **Insights**"
	}
	return fmt.Sprintf("%s: %s", prefix, strings.Join(parts, " · "))
}

func parseHookInput(inputJSON []byte) (SessionStartInput, error) {
	var input SessionStartInput
	trimmed := strings.TrimSpace(string(inputJSON))
	if trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &input); err != nil {
			return SessionStartInput{}, err
		}
	}
	return input, nil
}

func marshalMessage(message, userMarkdown string) ([]byte, error) {
	body := systemMessageBody{SystemMessage: message}
	if userMarkdown != "" {
		body.Metadata = &systemMessageMetadata{UserMarkdown: userMarkdown}
	}
	out := hookOutput{
		InjectSteps: []injectStep{
			{SystemMessage: body},
		},
	}
	return json.Marshal(out)
}

func resolveSessionID(input SessionStartInput) string {
	if s := strings.TrimSpace(input.SessionID); s != "" {
		return s
	}
	if s := strings.TrimSpace(input.ConversationID); s != "" {
		return s
	}
	if strings.Contains(filepath.ToSlash(input.TranscriptPath), "/.system_generated/") {
		return filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(input.TranscriptPath))))
	}
	return ""
}

func isSubagentOrDreamSession(transcriptPath string) bool {
	if strings.TrimSpace(transcriptPath) == "" {
		return false
	}
	kind, err := transcript.ClassifySession(transcriptPath)
	if err != nil {
		return false
	}
	return kind == transcript.Subagent || kind == transcript.DreamEngine
}

func parseWorkspacePaths(raw json.RawMessage) []string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var list []string
	if err := json.Unmarshal([]byte(trimmed), &list); err == nil {
		var out []string
		for _, item := range list {
			if s := strings.TrimSpace(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	var single string
	if err := json.Unmarshal([]byte(trimmed), &single); err == nil {
		if s := strings.TrimSpace(single); s != "" {
			return []string{s}
		}
	}
	return nil
}

func filterWorkspaceRoots(rawPaths []string) []string {
	home, _ := os.UserHomeDir()
	ignored := make(map[string]struct{})
	if home != "" {
		resolvedHome := resolveDir(home)
		ignored[resolvedHome] = struct{}{}
		ignored[resolveDir(filepath.Join(resolvedHome, "projects"))] = struct{}{}
		ignored[resolveDir(filepath.Join(resolvedHome, ".gemini", "antigravity", "scratch"))] = struct{}{}
	}

	seen := make(map[string]struct{})
	var out []string
	for _, rp := range rawPaths {
		if rp == "" {
			continue
		}
		expanded := expandHome(rp, home)
		resolved := resolveDir(expanded)
		if _, skip := ignored[resolved]; skip {
			continue
		}
		if _, dup := seen[resolved]; dup {
			continue
		}
		seen[resolved] = struct{}{}
		out = append(out, resolved)
	}
	return out
}

func expandHome(p, home string) string {
	if home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

func resolveDir(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		return eval
	}
	return abs
}

func matchAtlas(atlasList []manifestAtlas, workspaceRoots []string) []manifestAtlas {
	if len(atlasList) == 0 || len(workspaceRoots) == 0 {
		return nil
	}

	wsSlugs := make(map[string]struct{}, len(workspaceRoots))
	wsPartSlugs := make(map[string]struct{})
	for _, wp := range workspaceRoots {
		if base := okf.CanonicalizeTerritory(filepath.Base(wp)); base != "" {
			wsSlugs[base] = struct{}{}
		}
		for _, part := range strings.Split(filepath.ToSlash(wp), "/") {
			if part == "" {
				continue
			}
			if ps := okf.CanonicalizeTerritory(part); ps != "" {
				wsPartSlugs[ps] = struct{}{}
			}
		}
	}

	// 1. Exact canonical workspace folder match.
	var exact []manifestAtlas
	for _, entry := range atlasList {
		slug := okf.CanonicalizeTerritory(entry.Slug)
		if _, ok := wsSlugs[slug]; ok && slug != "" {
			exact = append(exact, entry)
		}
	}
	if len(exact) > 0 {
		sort.Slice(exact, func(i, j int) bool {
			return exact[i].Slug < exact[j].Slug
		})
		if len(exact) > MaxAtlas {
			exact = exact[:MaxAtlas]
		}
		return exact
	}

	// 2. Fallback for renamed checkouts / git worktrees (requires >= 10 pts).
	type scoredAtlas struct {
		score int
		slug  string
		entry manifestAtlas
	}
	var scored []scoredAtlas
	for _, entry := range atlasList {
		slug := okf.CanonicalizeTerritory(entry.Slug)
		pts := 0
		if slug != "" {
			for ps := range wsPartSlugs {
				if ps == slug || strings.HasPrefix(ps, slug+"-") {
					pts += 8
					break
				}
			}
		}
		for _, rawM := range entry.WorkspaceMarkers {
			mStr := strings.Trim(strings.TrimSpace(rawM), "/")
			if !isSafeMarker(mStr) {
				continue
			}
			for _, wp := range workspaceRoots {
				if _, err := os.Stat(filepath.Join(wp, filepath.FromSlash(mStr))); err == nil {
					if strings.Contains(mStr, "/") {
						pts += 6
					} else {
						pts += 3
					}
					break
				}
			}
		}
		if pts >= 10 {
			scored = append(scored, scoredAtlas{score: pts, slug: slug, entry: entry})
		}
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].slug < scored[j].slug
	})

	limit := len(scored)
	if limit > MaxAtlas {
		limit = MaxAtlas
	}
	out := make([]manifestAtlas, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, scored[i].entry)
	}
	return out
}

func isSafeMarker(m string) bool {
	if m == "" {
		return false
	}
	if strings.HasPrefix(m, ".") || strings.HasPrefix(m, "~") || strings.HasPrefix(m, "/") || strings.Contains(m, "\\") {
		return false
	}
	for _, seg := range strings.Split(m, "/") {
		if seg == ".." || seg == "." || seg == "" {
			return false
		}
	}
	return true
}

func safeCardPath(absRoot string, rootHandle *os.Root, relPath string) (string, bool) {
	trimmed := strings.TrimSpace(relPath)
	if trimmed == "" || strings.Contains(trimmed, "\\") {
		return "", false
	}
	cleaned := filepath.Clean(filepath.FromSlash(trimmed))
	if cleaned == "." || cleaned == ".." || filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", false
	}
	if _, err := rootHandle.Stat(cleaned); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	joined := filepath.Join(absRoot, cleaned)
	rel, err := filepath.Rel(absRoot, joined)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return joined, true
}

func intersectsTerritories(territories []string, matched map[string]struct{}) bool {
	for _, t := range territories {
		if _, ok := matched[okf.CanonicalizeTerritory(t)]; ok {
			return true
		}
	}
	return false
}

func formatInsightBlock(ins manifestInsight, absPath string) string {
	var badges []string
	if o := okf.SafeInline(ins.Origin, 16); o != "" {
		badges = append(badges, o)
	}
	if t := okf.SafeInline(ins.ProofTier, 8); t != "" {
		badges = append(badges, t)
	}
	tag := ""
	if len(badges) > 0 {
		tag = " [" + strings.Join(badges, " · ") + "]"
	}
	lines := []string{
		fmt.Sprintf("- **%s**%s (`%s`)", okf.SafeInline(ins.Title, 100), tag, absPath),
	}
	if wtr := okf.SafeInline(ins.WhenToRead, 200); wtr != "" {
		lines = append(lines, "  - Read when: "+wtr)
	}
	if desc := okf.SafeInline(ins.Description, 220); desc != "" {
		lines = append(lines, "  - Covers: "+desc)
	}
	return strings.Join(lines, "\n")
}

func renderUninitializedMessage(okfDir, binPath string) string {
	return strings.Join([]string{
		"# Dream Memory System (Not Yet Initialized)",
		fmt.Sprintf("The `dreams` memory plugin is installed, but `%s` has no consolidated memories yet.", okfDir),
		"- Call `open_dreams` so the user can check auth, run an initial nap, and enable the nightly schedule directly in the Dreams side-pane UI.",
		fmt.Sprintf("- For terminal diagnostics, you can also run `%s setup --check`.", binPath),
	}, "\n")
}

func renderMessage(
	absRoot string,
	rootHandle *os.Root,
	binPath string,
	matchedAtlas []manifestAtlas,
	insightBlocks []string,
	matchedSlugs map[string]struct{},
	isRefresh bool,
) string {
	indexPath := filepath.Join(absRoot, "index.md")
	title := "# Dream Memory System"
	intro := "You have access to a persistent memory system powered by the Dreams plugin that distills non-obvious architectural decisions and technical traps from previous sessions. Call `read_file` on a file below whenever your current task matches its `Read when` trigger:"
	if isRefresh {
		title = "# Dream Memory Refresh"
		intro = "Dreams consolidated new memories while you were away from this session. Call `read_file` on any updated file below whenever your current task matches its `Read when` trigger:"
	}

	if len(matchedAtlas) == 0 && len(insightBlocks) == 0 {
		if isRefresh {
			return strings.Join([]string{
				title,
				"Dreams consolidated new memories while you were away from this session.",
				fmt.Sprintf("- Call `read_file` on `%s` or run `%s recall <query>` to check updated guides and playbooks.", indexPath, binPath),
			}, "\n")
		}
		return strings.Join([]string{
			title,
			"You have access to a persistent memory system powered by the Dreams plugin that distills architectural decisions, non-obvious technical traps, and session history from previous coding sessions.",
			"",
			"## When to Access It",
			fmt.Sprintf("- **Referencing another project or past architectural decisions**: Call `read_file` on `%s` to check recorded project guides and technical playbooks.", indexPath),
			fmt.Sprintf("- **Searching past sessions or tracing exact transcript quotes**: Activate the `dreams` skill or run `%s recall <query>` / `%s trace <slug> --raw`.", binPath, binPath),
		}, "\n")
	}

	lines := []string{
		title,
		intro,
	}
	sec := 1
	if len(matchedAtlas) > 0 {
		lines = append(lines, "", fmt.Sprintf("## %d. Repository Architecture and Traps", sec))
		sec++
		for _, a := range matchedAtlas {
			absPath, ok := safeCardPath(absRoot, rootHandle, a.Path)
			if !ok {
				continue
			}
			wtr := okf.SafeInline(a.WhenToRead, 200)
			var cleanADRs []string
			for _, adr := range a.ADRTitles {
				if c := okf.SafeInline(adr, 120); c != "" {
					cleanADRs = append(cleanADRs, c)
				}
			}
			covers := strings.Join(cleanADRs, "; ")
			if covers == "" {
				covers = okf.SafeInline(a.Description, 220)
			}
			lines = append(lines, fmt.Sprintf("- **%s** (`%s`)", okf.SafeInline(a.Title, 100), absPath))
			if wtr != "" {
				lines = append(lines, "  - Read when: "+wtr)
			}
			if covers != "" {
				lines = append(lines, "  - Covers: "+covers)
			}
		}
	}
	if len(insightBlocks) > 0 {
		lines = append(lines, "", fmt.Sprintf("## %d. 💡 Insights", sec))
		lines = append(lines, insightBlocks...)
		sec++
	}

	slugHint := "<project>"
	if len(matchedSlugs) > 0 {
		slugs := make([]string, 0, len(matchedSlugs))
		for s := range matchedSlugs {
			slugs = append(slugs, s)
		}
		sort.Strings(slugs)
		slugHint = slugs[0]
	}

	lines = append(lines,
		"",
		fmt.Sprintf("## %d. Session History and Provenance Search", sec),
		fmt.Sprintf("- When continuing unfinished work from a recent session, investigating when a regression started, or referencing another repo, read `%s` or run `%s recall --territory %s` / `%s trace <slug> --raw`.", indexPath, binPath, slugHint, binPath),
	)
	return strings.Join(lines, "\n")
}

func appendInjectTelemetry(
	okfDir string,
	input SessionStartInput,
	workspaceRoots []string,
	atlasOffered []string,
	insightsOffered []string,
) {
	sid := resolveSessionID(input)
	wsLabel := "(unscoped)"
	if len(workspaceRoots) > 0 {
		wsLabel = filepath.Base(workspaceRoots[0])
	}
	if atlasOffered == nil {
		atlasOffered = []string{}
	}
	if insightsOffered == nil {
		insightsOffered = []string{}
	}

	ev := injectTelemetryEvent{
		TS:              time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		Event:           "inject",
		SessionID:       sid,
		Workspace:       wsLabel,
		AtlasOffered:    atlasOffered,
		InsightsOffered: insightsOffered,
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	_ = fsutil.AppendJSONL(filepath.Join(okfDir, "telemetry.jsonl"), []string{string(data) + "\n"})
}

func containsString(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}
