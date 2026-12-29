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
	"crypto/sha256"
	"encoding/hex"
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
	// MaxEpisodes caps the number of updated episode cards surfaced per refresh.
	MaxEpisodes = 4
	// MaxInsights caps the number of unified insight cards injected per session.
	MaxInsights = 6
)

// SessionStartInput represents the JSON payload delivered on stdin to the
// Antigravity SessionStart hook.
type SessionStartInput struct {
	TranscriptPath       string          `json:"transcriptPath"`
	SessionID            string          `json:"sessionId"`
	ConversationID       string          `json:"conversationId"`
	WorkspacePaths       json.RawMessage `json:"workspacePaths"`
	CWD                  string          `json:"cwd"`
	InvocationNum        *int            `json:"invocationNum,omitempty"`
	IsSubagent           bool            `json:"isSubagent,omitempty"`
	Subagent             bool            `json:"subagent,omitempty"`
	ParentSessionID      string          `json:"parentSessionId,omitempty"`
	ParentConversationID string          `json:"parentConversationId,omitempty"`
	SessionKind          string          `json:"sessionKind,omitempty"`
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
	Episodes  []manifestEpisode `json:"episodes,omitempty"`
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
	UpdatedAt        string   `json:"updated_at,omitempty"`
}

type manifestEpisode struct {
	Slug        string   `json:"slug"`
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	WhenToRead  string   `json:"when_to_read"`
	Salience    string   `json:"salience,omitempty"`
	Territories []string `json:"territories"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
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
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

// RefreshCard describes a single updated atlas, episode, or insight card
// surfaced by a memory refresh delta.
type RefreshCard struct {
	Kind        string   `json:"kind"`
	Slug        string   `json:"slug"`
	RelPath     string   `json:"rel_path"`
	AbsPath     string   `json:"abs_path"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	WhenToRead  string   `json:"when_to_read,omitempty"`
	Origin      string   `json:"origin,omitempty"`
	ProofTier   string   `json:"proof_tier,omitempty"`
	Salience    string   `json:"salience,omitempty"`
	Territories []string `json:"territories,omitempty"`
	ADRTitles   []string `json:"adr_titles,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

// RefreshResult holds the current manifest watermark and any atlas, episode,
// or insight cards updated after Since.
type RefreshResult struct {
	ManifestUpdatedAt string        `json:"manifest_updated_at"`
	Since             string        `json:"since,omitempty"`
	Changed           bool          `json:"changed"`
	ScopedTerritories []string      `json:"scoped_territories,omitempty"`
	Atlas             []RefreshCard `json:"atlas,omitempty"`
	Episodes          []RefreshCard `json:"episodes,omitempty"`
	Insights          []RefreshCard `json:"insights,omitempty"`
	Total             int           `json:"total"`
}

type sessionWatermark struct {
	SessionID         string `json:"session_id"`
	ManifestUpdatedAt string `json:"manifest_updated_at"`
	UpdatedAt         string `json:"updated_at"`
}

type injectTelemetryEvent struct {
	TS              string   `json:"ts"`
	Event           string   `json:"event"`
	SessionID       string   `json:"session_id"`
	Workspace       string   `json:"workspace"`
	AtlasOffered    []string `json:"atlas_offered"`
	EpisodesOffered []string `json:"episodes_offered,omitempty"`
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
	return RunSessionStartWithState(r, w, okfDir, "")
}

// RunSessionStartWithState reads the SessionStart JSON payload from r, builds
// the injection response for okfDir, records the session's initial manifest
// watermark under stateDir, and writes the JSON response to w.
func RunSessionStartWithState(r io.Reader, w io.Writer, okfDir, stateDir string) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("read session start input: %w", err)
	}
	binPath, err := os.Executable()
	if err != nil || strings.TrimSpace(binPath) == "" {
		binPath = "dreams"
	}
	out, err := BuildSessionStartWithState(raw, okfDir, stateDir, binPath)
	if err != nil {
		return err
	}
	_, err = w.Write(append(out, '\n'))
	return err
}

// BuildSessionStart computes the SessionStart hook JSON response from
// inputJSON using the precomputed manifest.json in okfDir.
func BuildSessionStart(inputJSON []byte, okfDir string, binPath string) ([]byte, error) {
	return BuildSessionStartWithState(inputJSON, okfDir, "", binPath)
}

// BuildSessionStartWithState computes the SessionStart hook JSON response from
// inputJSON using manifest.json in okfDir and records the initial per-session
// manifest watermark under stateDir (defaulting to okfDir/.hook_state when
// stateDir is empty).
func BuildSessionStartWithState(inputJSON []byte, okfDir, stateDir, binPath string) ([]byte, error) {
	input, err := parseHookInput(inputJSON)
	if err != nil {
		return nil, fmt.Errorf("parse session start payload: %w", err)
	}
	if binPath == "" {
		binPath = "dreams"
	}
	if isSubagentOrDreamSession(input) {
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
	if sid := resolveSessionID(input); sid != "" && strings.TrimSpace(manifest.UpdatedAt) != "" {
		_ = writeSessionWatermark(okfDir, stateDir, sid, strings.TrimSpace(manifest.UpdatedAt))
	}
	if len(manifest.Atlas) == 0 && len(manifest.Episodes) == 0 && len(manifest.Insights) == 0 {
		return marshalMessage(renderUninitializedMessage(okfDir, binPath), "")
	}

	return buildInjection(input, manifest, okfDir, binPath, false)
}

// RunPreInvocation reads the PreInvocation JSON payload from r, checks whether
// manifest.json has advanced since the session's recorded watermark, and writes
// either `{}` (no-op) or a compact delta refresh injection to w.
func RunPreInvocation(r io.Reader, w io.Writer, okfDir, stateDir string) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("read pre-invocation input: %w", err)
	}
	binPath, err := os.Executable()
	if err != nil || strings.TrimSpace(binPath) == "" {
		binPath = "dreams"
	}
	out, err := BuildPreInvocation(raw, okfDir, stateDir, binPath)
	if err != nil {
		return err
	}
	_, err = w.Write(append(out, '\n'))
	return err
}

// BuildPreInvocation evaluates the per-session manifest watermark and returns
// `{}` when unchanged, on sub-turn invocations (invocationNum > 0), or for
// subagent/DreamEngine sessions. When new consolidations landed after the
// session's watermark, it advances the watermark and returns a compact
// `# Dream Memory Refresh` injection covering updated atlas/, episodes/, and
// insights/ cards.
func BuildPreInvocation(inputJSON []byte, okfDir, stateDir, binPath string) ([]byte, error) {
	input, err := parseHookInput(inputJSON)
	if err != nil {
		return nil, fmt.Errorf("parse pre-invocation payload: %w", err)
	}
	if input.InvocationNum != nil && *input.InvocationNum > 0 {
		return []byte("{}"), nil
	}
	if binPath == "" {
		binPath = "dreams"
	}
	if isSubagentOrDreamSession(input) {
		return []byte("{}"), nil
	}

	sid := resolveSessionID(input)
	if sid == "" {
		return []byte("{}"), nil
	}

	manifestPath := filepath.Join(okfDir, "manifest.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []byte("{}"), nil
		}
		return nil, fmt.Errorf("read manifest %s: %w", manifestPath, err)
	}

	var manifest manifestDoc
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", manifestPath, err)
	}
	currentUpdatedAt := strings.TrimSpace(manifest.UpdatedAt)
	if currentUpdatedAt == "" {
		return []byte("{}"), nil
	}

	wm, exists, err := readSessionWatermark(okfDir, stateDir, sid)
	if err != nil {
		return nil, fmt.Errorf("read session watermark: %w", err)
	}
	if !exists {
		if err := writeSessionWatermark(okfDir, stateDir, sid, currentUpdatedAt); err != nil {
			return nil, fmt.Errorf("initialize session watermark: %w", err)
		}
		return []byte("{}"), nil
	}

	prevUpdatedAt := strings.TrimSpace(wm.ManifestUpdatedAt)
	if prevUpdatedAt == currentUpdatedAt {
		return []byte("{}"), nil
	}
	if prevUpdatedAt != "" && !isAfterTimestamp(currentUpdatedAt, prevUpdatedAt) {
		return []byte("{}"), nil
	}

	rawWS := parseWorkspacePaths(input.WorkspacePaths)
	if input.CWD != "" && !containsString(rawWS, input.CWD) {
		rawWS = append(rawWS, input.CWD)
	}
	workspaceRoots := filterWorkspaceRoots(rawWS)

	delta, err := computeRefreshDeltaFromManifest(manifest, okfDir, prevUpdatedAt, "", workspaceRoots)
	if err != nil {
		return nil, err
	}

	if err := writeSessionWatermark(okfDir, stateDir, sid, currentUpdatedAt); err != nil {
		return nil, fmt.Errorf("update session watermark: %w", err)
	}
	if delta.Total == 0 {
		return []byte("{}"), nil
	}

	return buildRefreshInjection(input, delta, okfDir, binPath, workspaceRoots)
}

// ComputeRefreshDelta computes updated atlas/, episodes/, and insights/ cards
// from manifest.json in okfDir strictly newer than since (RFC3339). When since
// is empty, it returns the current manifest watermark and matching cards.
// Scoping applies explicit territory first, then workspaceRoots, and falls back
// to cross-territory refresh when neither is provided (unscoped sessions).
func ComputeRefreshDelta(okfDir, since, territory string, workspaceRoots []string) (RefreshResult, error) {
	trimmedSince := strings.TrimSpace(since)
	if trimmedSince != "" {
		if _, err := parseRFC3339(trimmedSince); err != nil {
			return RefreshResult{}, fmt.Errorf("invalid since timestamp %q; expected RFC3339 format (e.g. 2026-12-26T00:00:00Z)", trimmedSince)
		}
	}

	manifestPath := filepath.Join(okfDir, "manifest.json")
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RefreshResult{Since: trimmedSince, Changed: false}, nil
		}
		return RefreshResult{}, fmt.Errorf("read manifest %s: %w", manifestPath, err)
	}

	var manifest manifestDoc
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return RefreshResult{}, fmt.Errorf("parse manifest %s: %w", manifestPath, err)
	}

	filteredWS := filterWorkspaceRoots(workspaceRoots)
	return computeRefreshDeltaFromManifest(manifest, okfDir, trimmedSince, territory, filteredWS)
}

func computeRefreshDeltaFromManifest(manifest manifestDoc, okfDir, since, territory string, workspaceRoots []string) (RefreshResult, error) {
	currentUpdatedAt := strings.TrimSpace(manifest.UpdatedAt)
	res := RefreshResult{
		ManifestUpdatedAt: currentUpdatedAt,
		Since:             since,
	}
	if currentUpdatedAt == "" {
		return res, nil
	}

	var sinceTime time.Time
	hasSince := since != ""
	if hasSince {
		var err error
		sinceTime, err = parseRFC3339(since)
		if err != nil {
			return RefreshResult{}, fmt.Errorf("invalid since timestamp %q; expected RFC3339 format (e.g. 2026-12-26T00:00:00Z)", since)
		}
		if currentUpdatedAt == since {
			return res, nil
		}
		if manifestTime, err := parseRFC3339(currentUpdatedAt); err == nil && !manifestTime.After(sinceTime) {
			return res, nil
		}
		res.Changed = true
	}

	rootHandle, err := fsutil.OpenRoot(okfDir)
	if err != nil {
		return RefreshResult{}, fmt.Errorf("open dreams root %s: %w", okfDir, err)
	}
	defer rootHandle.Close()
	absRoot := resolveDir(okfDir)

	scoped := false
	scopedSlugs := make(map[string]struct{})
	if terr := okf.CanonicalizeTerritory(territory); terr != "" {
		scoped = true
		scopedSlugs[terr] = struct{}{}
	} else if len(workspaceRoots) > 0 {
		scoped = true
		for _, a := range matchAtlas(manifest.Atlas, workspaceRoots) {
			if slug := okf.CanonicalizeTerritory(a.Slug); slug != "" {
				scopedSlugs[slug] = struct{}{}
			}
		}
		if len(scopedSlugs) == 0 {
			for _, wp := range workspaceRoots {
				if slug := okf.ResolveRepoTerritory(wp); slug != "" && slug != "general" {
					scopedSlugs[slug] = struct{}{}
				}
			}
		}
	}

	if len(scopedSlugs) > 0 {
		res.ScopedTerritories = make([]string, 0, len(scopedSlugs))
		for s := range scopedSlugs {
			res.ScopedTerritories = append(res.ScopedTerritories, s)
		}
		sort.Strings(res.ScopedTerritories)
	}

	for _, a := range manifest.Atlas {
		if len(res.Atlas) >= MaxAtlas {
			break
		}
		slug := okf.CanonicalizeTerritory(a.Slug)
		if scoped {
			if _, ok := scopedSlugs[slug]; !ok {
				continue
			}
		}
		if !cardUpdatedAfter(a.UpdatedAt, currentUpdatedAt, sinceTime, hasSince) {
			continue
		}
		absPath, ok := safeCardPath(absRoot, rootHandle, a.Path)
		if !ok {
			continue
		}
		res.Atlas = append(res.Atlas, RefreshCard{
			Kind:        "atlas",
			Slug:        a.Slug,
			RelPath:     a.Path,
			AbsPath:     absPath,
			Title:       okf.SafeInline(a.Title, 100),
			Description: okf.SafeInline(a.Description, 220),
			WhenToRead:  okf.SafeInline(a.WhenToRead, 200),
			ADRTitles:   a.ADRTitles,
			UpdatedAt:   effectiveUpdatedAt(a.UpdatedAt, currentUpdatedAt),
		})
	}

	for _, ep := range manifest.Episodes {
		if len(res.Episodes) >= MaxEpisodes {
			break
		}
		if scoped && !intersectsTerritories(ep.Territories, scopedSlugs) {
			continue
		}
		if !cardUpdatedAfter(ep.UpdatedAt, currentUpdatedAt, sinceTime, hasSince) {
			continue
		}
		absPath, ok := safeCardPath(absRoot, rootHandle, ep.Path)
		if !ok {
			continue
		}
		res.Episodes = append(res.Episodes, RefreshCard{
			Kind:        "episode",
			Slug:        ep.Slug,
			RelPath:     ep.Path,
			AbsPath:     absPath,
			Title:       okf.SafeInline(ep.Title, 100),
			Description: okf.SafeInline(ep.Description, 220),
			WhenToRead:  okf.SafeInline(ep.WhenToRead, 200),
			Salience:    okf.SafeInline(ep.Salience, 16),
			Territories: ep.Territories,
			UpdatedAt:   effectiveUpdatedAt(ep.UpdatedAt, currentUpdatedAt),
		})
	}

	for _, ins := range manifest.Insights {
		if len(res.Insights) >= MaxInsights {
			break
		}
		if scoped && !intersectsTerritories(ins.Territories, scopedSlugs) {
			continue
		}
		if !cardUpdatedAfter(ins.UpdatedAt, currentUpdatedAt, sinceTime, hasSince) {
			continue
		}
		absPath, ok := safeCardPath(absRoot, rootHandle, ins.Path)
		if !ok {
			continue
		}
		res.Insights = append(res.Insights, RefreshCard{
			Kind:        "insight",
			Slug:        ins.Slug,
			RelPath:     ins.Path,
			AbsPath:     absPath,
			Title:       okf.SafeInline(ins.Title, 100),
			Description: okf.SafeInline(ins.Description, 220),
			WhenToRead:  okf.SafeInline(ins.WhenToRead, 200),
			Origin:      okf.SafeInline(ins.Origin, 16),
			ProofTier:   okf.SafeInline(ins.ProofTier, 8),
			Territories: ins.Territories,
			UpdatedAt:   effectiveUpdatedAt(ins.UpdatedAt, currentUpdatedAt),
		})
	}

	res.Total = len(res.Atlas) + len(res.Episodes) + len(res.Insights)
	if !hasSince {
		res.Changed = res.Total > 0
	}
	return res, nil
}

func buildRefreshInjection(input SessionStartInput, delta RefreshResult, okfDir, binPath string, workspaceRoots []string) ([]byte, error) {
	absRoot := resolveDir(okfDir)
	keptAtlas := delta.Atlas
	keptEpisodes := delta.Episodes
	keptInsights := delta.Insights

	message := renderRefreshMessage(absRoot, binPath, keptAtlas, keptEpisodes, keptInsights, delta.ScopedTerritories)
	for len([]rune(message)) > MaxInjectChars && len(keptInsights) > 0 {
		keptInsights = keptInsights[:len(keptInsights)-1]
		message = renderRefreshMessage(absRoot, binPath, keptAtlas, keptEpisodes, keptInsights, delta.ScopedTerritories)
	}
	for len([]rune(message)) > MaxInjectChars && len(keptEpisodes) > 0 {
		keptEpisodes = keptEpisodes[:len(keptEpisodes)-1]
		message = renderRefreshMessage(absRoot, binPath, keptAtlas, keptEpisodes, keptInsights, delta.ScopedTerritories)
	}
	for len([]rune(message)) > MaxInjectChars && len(keptAtlas) > 1 {
		keptAtlas = keptAtlas[:len(keptAtlas)-1]
		message = renderRefreshMessage(absRoot, binPath, keptAtlas, keptEpisodes, keptInsights, delta.ScopedTerritories)
	}

	atlasPaths := make([]string, 0, len(keptAtlas))
	for _, a := range keptAtlas {
		atlasPaths = append(atlasPaths, a.RelPath)
	}
	episodePaths := make([]string, 0, len(keptEpisodes))
	for _, ep := range keptEpisodes {
		episodePaths = append(episodePaths, ep.RelPath)
	}
	insightPaths := make([]string, 0, len(keptInsights))
	for _, ins := range keptInsights {
		insightPaths = append(insightPaths, ins.RelPath)
	}

	if os.Getenv("DREAM_DISABLE_TELEMETRY") != "1" {
		appendTelemetryEvent(okfDir, "refresh", input, workspaceRoots, atlasPaths, episodePaths, insightPaths)
	}

	userMD := formatRefreshUserMarkdown(keptAtlas, keptEpisodes, keptInsights)
	return marshalMessage(message, userMD)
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

func isSubagentOrDreamSession(input SessionStartInput) bool {
	if input.IsSubagent || input.Subagent {
		return true
	}
	if strings.TrimSpace(input.ParentSessionID) != "" || strings.TrimSpace(input.ParentConversationID) != "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(input.SessionKind)) {
	case "subagent", "dream_engine":
		return true
	}
	if strings.TrimSpace(input.TranscriptPath) == "" {
		return false
	}
	kind, err := transcript.ClassifySession(input.TranscriptPath)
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
	wsBaseSlugs := make(map[string]struct{}, len(workspaceRoots))
	for _, wp := range workspaceRoots {
		if repoSlug := okf.ResolveRepoTerritory(wp); repoSlug != "" && repoSlug != "general" {
			wsSlugs[repoSlug] = struct{}{}
		}
		if base := okf.CanonicalizeTerritory(filepath.Base(wp)); base != "" && base != "general" {
			wsBaseSlugs[base] = struct{}{}
		}
	}

	// 1. Exact real-repository or canonical workspace folder match.
	var exact []manifestAtlas
	for _, entry := range atlasList {
		slug := okf.CanonicalizeTerritory(entry.Slug)
		if slug == "" || slug == "general" {
			continue
		}
		if _, ok := wsSlugs[slug]; ok {
			exact = append(exact, entry)
			continue
		}
		if _, ok := wsBaseSlugs[slug]; ok {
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

	// 2. Fallback for renamed checkouts / git worktrees without .git metadata
	// (requires >= 10 pts, matching only the workspace basename + verified markers
	// so parent directories like plugin_data/tabby/worktrees never collide).
	type scoredAtlas struct {
		score int
		slug  string
		entry manifestAtlas
	}
	var scored []scoredAtlas
	for _, entry := range atlasList {
		slug := okf.CanonicalizeTerritory(entry.Slug)
		if slug == "" || slug == "general" {
			continue
		}
		pts := 0
		for bs := range wsBaseSlugs {
			if bs == slug || strings.HasPrefix(bs, slug+"-") {
				pts += 8
				break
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
	if trimmed == "" || strings.ContainsAny(trimmed, "\x00\\") {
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
		if canon := okf.CanonicalizeTerritory(t); canon != "" && canon != "general" {
			if _, ok := matched[canon]; ok {
				return true
			}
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
		"- Call `open_dreams` so the user can check auth, run an initial nap, and enable the nightly schedule directly in the Dreams UI.",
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
	appendTelemetryEvent(okfDir, "inject", input, workspaceRoots, atlasOffered, nil, insightsOffered)
}

func appendTelemetryEvent(
	okfDir string,
	eventName string,
	input SessionStartInput,
	workspaceRoots []string,
	atlasOffered []string,
	episodesOffered []string,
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
		Event:           eventName,
		SessionID:       sid,
		Workspace:       wsLabel,
		AtlasOffered:    atlasOffered,
		EpisodesOffered: episodesOffered,
		InsightsOffered: insightsOffered,
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	_ = fsutil.AppendJSONL(filepath.Join(okfDir, "telemetry.jsonl"), []string{string(data) + "\n"})
}

func renderRefreshMessage(
	absRoot string,
	binPath string,
	atlasCards []RefreshCard,
	episodeCards []RefreshCard,
	insightCards []RefreshCard,
	scopedTerritories []string,
) string {
	indexPath := filepath.Join(absRoot, "index.md")
	lines := []string{
		"# Dream Memory Refresh",
		"Dreams consolidated new memories since this session started. Call `read_file` on an updated file below whenever your current task matches its `Read when` trigger:",
	}
	sec := 1
	if len(atlasCards) > 0 {
		lines = append(lines, "", fmt.Sprintf("## %d. Updated Atlas Architecture and Traps", sec))
		sec++
		for _, a := range atlasCards {
			wtr := a.WhenToRead
			if wtr == "" {
				wtr = "Working on " + a.Slug
			}
			var cleanADRs []string
			for _, adr := range a.ADRTitles {
				if c := okf.SafeInline(adr, 120); c != "" {
					cleanADRs = append(cleanADRs, c)
				}
			}
			covers := strings.Join(cleanADRs, "; ")
			if covers == "" {
				covers = a.Description
			}
			title := a.Title
			if title == "" {
				title = a.Slug
			}
			lines = append(lines, fmt.Sprintf("- **%s** (`%s`)", title, a.AbsPath))
			lines = append(lines, "  - Read when: "+wtr)
			if covers != "" {
				lines = append(lines, "  - Covers: "+covers)
			}
		}
	}
	if len(episodeCards) > 0 {
		lines = append(lines, "", fmt.Sprintf("## %d. Updated Episodes", sec))
		sec++
		for _, ep := range episodeCards {
			title := ep.Title
			if title == "" {
				title = ep.Slug
			}
			tag := ""
			if ep.Salience != "" {
				tag = " [" + ep.Salience + "]"
			}
			wtr := ep.WhenToRead
			if wtr == "" {
				if len(ep.Territories) > 0 {
					wtr = "Continuing recent session work on " + strings.Join(ep.Territories, ", ")
				} else {
					wtr = "Continuing recent session work"
				}
			}
			lines = append(lines, fmt.Sprintf("- **%s**%s (`%s`)", title, tag, ep.AbsPath))
			lines = append(lines, "  - Read when: "+wtr)
			if ep.Description != "" {
				lines = append(lines, "  - Covers: "+ep.Description)
			}
		}
	}
	if len(insightCards) > 0 {
		lines = append(lines, "", fmt.Sprintf("## %d. 💡 Updated Insights", sec))
		sec++
		for _, ins := range insightCards {
			var badges []string
			if ins.Origin != "" {
				badges = append(badges, ins.Origin)
			}
			if ins.ProofTier != "" {
				badges = append(badges, ins.ProofTier)
			}
			tag := ""
			if len(badges) > 0 {
				tag = " [" + strings.Join(badges, " · ") + "]"
			}
			title := ins.Title
			if title == "" {
				title = ins.Slug
			}
			wtr := ins.WhenToRead
			if wtr == "" {
				wtr = "Matching patterns in " + title
			}
			lines = append(lines, fmt.Sprintf("- **%s**%s (`%s`)", title, tag, ins.AbsPath))
			lines = append(lines, "  - Read when: "+wtr)
			if ins.Description != "" {
				lines = append(lines, "  - Covers: "+ins.Description)
			}
		}
	}

	slugHint := "<project>"
	if len(scopedTerritories) > 0 {
		slugHint = scopedTerritories[0]
	}
	lines = append(lines,
		"",
		fmt.Sprintf("## %d. On-Demand Refresh & Recall", sec),
		fmt.Sprintf("- Call `dreams_memory(action=\"refresh\", since=\"...\")` for later deltas, read `%s`, or run `%s recall --territory %s`.", indexPath, binPath, slugHint),
	)
	return strings.Join(lines, "\n")
}

func formatRefreshUserMarkdown(atlasCards, episodeCards, insightCards []RefreshCard) string {
	var parts []string
	appendCard := func(c RefreshCard) {
		label := c.Title
		if label == "" {
			label = filepath.Base(c.RelPath)
		}
		link := fmt.Sprintf("[%s](file://%s)", label, filepath.ToSlash(c.AbsPath))
		if c.ProofTier != "" {
			link += fmt.Sprintf(" (`%s`)", c.ProofTier)
		}
		parts = append(parts, link)
	}
	for _, a := range atlasCards {
		appendCard(a)
	}
	for _, ep := range episodeCards {
		appendCard(ep)
	}
	for _, ins := range insightCards {
		appendCard(ins)
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("🔄 **Dream Memory Refreshed**: %s", strings.Join(parts, " · "))
}

func parseRFC3339(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("parse RFC3339 timestamp %q", raw)
}

func isAfterTimestamp(candidate, baseline string) bool {
	candTime, errC := parseRFC3339(candidate)
	baseTime, errB := parseRFC3339(baseline)
	if errC != nil || errB != nil {
		return candidate != baseline
	}
	return candTime.After(baseTime)
}

func effectiveUpdatedAt(cardUpdatedAt, manifestUpdatedAt string) string {
	if s := strings.TrimSpace(cardUpdatedAt); s != "" {
		return s
	}
	return strings.TrimSpace(manifestUpdatedAt)
}

func cardUpdatedAfter(cardUpdatedAt, manifestUpdatedAt string, sinceTime time.Time, hasSince bool) bool {
	if !hasSince {
		return true
	}
	raw := effectiveUpdatedAt(cardUpdatedAt, manifestUpdatedAt)
	if raw == "" {
		return false
	}
	t, err := parseRFC3339(raw)
	if err != nil {
		return false
	}
	return t.After(sinceTime)
}

func watermarkLocation(okfDir, stateDir, sessionID string) (rootDir, relPath string) {
	safeFile := safeSessionFilename(sessionID) + ".json"
	if s := strings.TrimSpace(stateDir); s != "" {
		return s, "hook_state/" + safeFile
	}
	return okfDir, ".hook_state/" + safeFile
}

func safeSessionFilename(sessionID string) string {
	trimmed := strings.TrimSpace(sessionID)
	var b strings.Builder
	needsHash := false
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			if b.Len() < 64 {
				b.WriteRune(r)
			} else {
				needsHash = true
			}
		} else {
			needsHash = true
		}
	}
	prefix := b.String()
	if prefix == "" {
		prefix = "session"
		needsHash = true
	}
	if needsHash {
		sum := sha256.Sum256([]byte(trimmed))
		return prefix + "-" + hex.EncodeToString(sum[:6])
	}
	return prefix
}

func readSessionWatermark(okfDir, stateDir, sessionID string) (sessionWatermark, bool, error) {
	rootDir, relPath := watermarkLocation(okfDir, stateDir, sessionID)
	fullPath := filepath.Join(rootDir, filepath.FromSlash(relPath))
	raw, err := os.ReadFile(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return sessionWatermark{}, false, nil
		}
		return sessionWatermark{}, false, err
	}
	var wm sessionWatermark
	if err := json.Unmarshal(raw, &wm); err != nil {
		return sessionWatermark{}, false, fmt.Errorf("parse watermark %s: %w", fullPath, err)
	}
	return wm, true, nil
}

func writeSessionWatermark(okfDir, stateDir, sessionID, manifestUpdatedAt string) error {
	rootDir, relPath := watermarkLocation(okfDir, stateDir, sessionID)
	wm := sessionWatermark{
		SessionID:         sessionID,
		ManifestUpdatedAt: manifestUpdatedAt,
		UpdatedAt:         time.Now().UTC().Format(time.RFC3339),
	}
	data, err := json.Marshal(wm)
	if err != nil {
		return err
	}
	return fsutil.AtomicWriteInRoot(rootDir, relPath, append(data, '\n'), 0o600)
}

func containsString(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}
