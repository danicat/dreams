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

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/score"
)

var mdLinkRe = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

// AtlasEntry is a precomputed atlas territory record in manifest.json.
type AtlasEntry struct {
	Slug             string   `json:"slug"`
	Path             string   `json:"path"`
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	WhenToRead       string   `json:"when_to_read"`
	WorkspaceMarkers []string `json:"workspace_markers"`
	ADRTitles        []string `json:"adr_titles"`
	UpdatedAt        string   `json:"updated_at,omitempty"`
}

// EpisodeEntry is a precomputed episodic session record in manifest.json.
type EpisodeEntry struct {
	Slug        string   `json:"slug"`
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	WhenToRead  string   `json:"when_to_read"`
	Salience    string   `json:"salience,omitempty"`
	Territories []string `json:"territories"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

// InsightEntry is a precomputed active insight record in manifest.json.
// It unifies closed-loop internal insights, open-loop external research
// insights, and user-merged insights.
type InsightEntry struct {
	Slug              string             `json:"slug"`
	Path              string             `json:"path"`
	Title             string             `json:"title"`
	Description       string             `json:"description"`
	WhenToRead        string             `json:"when_to_read"`
	Origin            string             `json:"origin"`
	Score             int                `json:"score,omitempty"`
	Angle             string             `json:"angle,omitempty"`
	Depth             string             `json:"depth,omitempty"`
	ProofTier         string             `json:"proof_tier,omitempty"`
	Territories       []string           `json:"territories"`
	PromotionEligible bool               `json:"promotion_eligible,omitempty"`
	PromotionNote     *okf.PromotionNote `json:"promotion_note,omitempty"`
	UpdatedAt         string             `json:"updated_at,omitempty"`
}

// Manifest is the precomputed JSON index consumed by the SessionStart / PreInvocation hooks and visualizer.
type Manifest struct {
	OKFVersion     string         `json:"okf_version"`
	UpdatedAt      string         `json:"updated_at"`
	Atlas          []AtlasEntry   `json:"atlas"`
	Episodes       []EpisodeEntry `json:"episodes,omitempty"`
	Insights       []InsightEntry `json:"insights"`
	GraveyardCount int            `json:"graveyard_count"`
}

func docUpdatedAtISO(doc Doc) string {
	var best time.Time
	if !doc.ModTime.IsZero() {
		best = doc.ModTime.UTC()
	}
	if doc.Meta.Generated != nil {
		raw := strings.TrimSpace(doc.Meta.Generated.At)
		if raw != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
				if parsed.UTC().After(best) {
					best = parsed.UTC()
				}
			} else if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
				if parsed.UTC().After(best) {
					best = parsed.UTC()
				}
			}
		}
	}
	if best.IsZero() {
		return ""
	}
	return best.Format(time.RFC3339)
}

// BuildManifest scans the OKF bundle at root and builds the precomputed Manifest.
func BuildManifest(root string) (Manifest, error) {
	atlasDocs, err := ListDocs(filepath.Join(root, "atlas"))
	if err != nil {
		return Manifest{}, err
	}
	allAtlasSlugs := make(map[string]struct{}, len(atlasDocs))
	archivedSlugs := make(map[string]struct{})
	for _, doc := range atlasDocs {
		low := strings.ToLower(doc.Slug)
		allAtlasSlugs[low] = struct{}{}
		if doc.Meta.Status == "archived" {
			archivedSlugs[low] = struct{}{}
		}
	}

	atlasEntries := make([]AtlasEntry, 0, len(atlasDocs))
	for _, doc := range atlasDocs {
		if doc.Meta.Type != "territory" || doc.Meta.Status != "active" {
			continue
		}
		if okf.IsGenericSubfolderTerritory(doc.Slug) {
			continue
		}
		markers := make([]string, 0, len(doc.Meta.WorkspaceMarkers))
		for _, m := range doc.Meta.WorkspaceMarkers {
			if okf.IsValidWorkspaceMarker(m, doc.Slug, allAtlasSlugs) {
				markers = append(markers, strings.TrimRight(strings.TrimSpace(m), "/"))
			}
		}
		adrs := make([]string, 0, min(6, len(doc.Meta.ADRTitles)))
		for i, a := range doc.Meta.ADRTitles {
			if i >= 6 {
				break
			}
			adrs = append(adrs, a)
		}
		title := doc.Meta.Title
		if title == "" {
			title = doc.Slug
		}
		atlasEntries = append(atlasEntries, AtlasEntry{
			Slug:             doc.Slug,
			Path:             "atlas/" + doc.Name,
			Title:            title,
			Description:      okf.CleanSummary(doc.Meta.Description, 220),
			WhenToRead:       okf.CleanTrigger(doc.Meta.WhenToRead, 200),
			WorkspaceMarkers: markers,
			ADRTitles:        adrs,
			UpdatedAt:        docUpdatedAtISO(doc),
		})
	}

	insightDocs, err := ListDocs(filepath.Join(root, "insights"))
	if err != nil {
		return Manifest{}, err
	}
	insightEntries := make([]InsightEntry, 0, len(insightDocs))
	for _, doc := range insightDocs {
		if doc.Meta.Type != "insight" || doc.Meta.Status != "active" {
			continue
		}
		origin := strings.ToLower(strings.TrimSpace(doc.Meta.Origin))
		if origin == "" {
			if len(doc.Meta.ExternalSources) > 0 {
				origin = "external"
			} else {
				origin = "internal"
			}
		}
		if origin == "internal" && doc.Meta.Score < score.ActiveThreshold {
			continue
		}
		if origin == "external" {
			if issues := okf.ValidateCardQuality("insight", "external", doc.Meta, doc.Body); len(issues) > 0 {
				continue
			}
		}
		events := score.EventsFromOKF(doc.Meta.EvidenceEvents, time.Time{})
		directSet := make(map[string]struct{})
		for _, ev := range events {
			if !ev.Disconfirmed && ev.Evidence == "direct" {
				if canon := okf.CanonicalizeTerritory(ev.Territory); canon != "" {
					if _, arch := archivedSlugs[canon]; !arch {
						directSet[canon] = struct{}{}
					}
				}
			}
		}
		terrs := sortedKeys(directSet)
		if len(terrs) == 0 {
			fbSet := make(map[string]struct{})
			for _, t := range doc.Meta.Territories {
				if canon := okf.CanonicalizeTerritory(t); canon != "" {
					if _, arch := archivedSlugs[canon]; !arch {
						fbSet[canon] = struct{}{}
					}
				}
			}
			terrs = sortedKeys(fbSet)
		}
		title := doc.Meta.Title
		if title == "" {
			title = doc.Slug
		}
		tier := doc.Meta.ProofTier
		if tier == "" && len(doc.Meta.ExternalSources) > 0 {
			tier = "T2"
		}
		insightEntries = append(insightEntries, InsightEntry{
			Slug:              doc.Slug,
			Path:              "insights/" + doc.Name,
			Title:             title,
			Description:       okf.CleanSummary(doc.Meta.Description, 220),
			WhenToRead:        okf.CleanTrigger(doc.Meta.WhenToRead, 200),
			Origin:            origin,
			Score:             doc.Meta.Score,
			Angle:             doc.Meta.Angle,
			Depth:             doc.Meta.Depth,
			ProofTier:         tier,
			Territories:       terrs,
			PromotionEligible: doc.Meta.Score >= score.PromotionThreshold,
			PromotionNote:     doc.Meta.Promotion,
			UpdatedAt:         docUpdatedAtISO(doc),
		})
	}
	sort.Slice(insightEntries, func(i, j int) bool {
		if insightEntries[i].Score != insightEntries[j].Score {
			return insightEntries[i].Score > insightEntries[j].Score
		}
		if insightEntries[i].ProofTier != insightEntries[j].ProofTier {
			if insightEntries[i].ProofTier == "" {
				return false
			}
			if insightEntries[j].ProofTier == "" {
				return true
			}
			return insightEntries[i].ProofTier < insightEntries[j].ProofTier
		}
		return insightEntries[i].Slug < insightEntries[j].Slug
	})

	epDocs, err := ListDocs(filepath.Join(root, "episodes"))
	if err != nil {
		return Manifest{}, err
	}
	episodeEntries := make([]EpisodeEntry, 0, len(epDocs))
	for _, doc := range epDocs {
		if doc.Meta.Status == "archived" || doc.Meta.Status == "graveyard" {
			continue
		}
		terrSet := make(map[string]struct{})
		for _, t := range doc.Meta.Territories {
			if canon := okf.CanonicalizeTerritory(t); canon != "" {
				if _, arch := archivedSlugs[canon]; !arch {
					terrSet[canon] = struct{}{}
				}
			}
		}
		title := doc.Meta.Title
		if title == "" {
			title = doc.Slug
		}
		sal := strings.TrimSpace(doc.Meta.Salience)
		if sal == "" {
			sal = "notable"
		}
		episodeEntries = append(episodeEntries, EpisodeEntry{
			Slug:        doc.Slug,
			Path:        "episodes/" + doc.Name,
			Title:       title,
			Description: okf.CleanSummary(doc.Meta.Description, 220),
			WhenToRead:  okf.CleanTrigger(doc.Meta.WhenToRead, 200),
			Salience:    sal,
			Territories: sortedKeys(terrSet),
			UpdatedAt:   docUpdatedAtISO(doc),
		})
	}
	sort.Slice(episodeEntries, func(i, j int) bool {
		if episodeEntries[i].UpdatedAt != episodeEntries[j].UpdatedAt {
			return episodeEntries[i].UpdatedAt > episodeEntries[j].UpdatedAt
		}
		return episodeEntries[i].Slug > episodeEntries[j].Slug
	})

	graveDocs, err := ListDocs(filepath.Join(root, "graveyard"))
	if err != nil {
		return Manifest{}, err
	}

	return Manifest{
		OKFVersion:     okf.Version,
		UpdatedAt:      utcNowISO(),
		Atlas:          atlasEntries,
		Episodes:       episodeEntries,
		Insights:       insightEntries,
		GraveyardCount: len(graveDocs),
	}, nil
}

// RenderBundleViews writes manifest.json and (when writeMarkdown is true) root
// index.md atomically with mode 0600.
func RenderBundleViews(root string, writeMarkdown bool) (Manifest, error) {
	if err := EnsureBundle(root); err != nil {
		return Manifest{}, err
	}
	manifest, err := BuildManifest(root)
	if err != nil {
		return Manifest{}, err
	}

	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Manifest{}, fmt.Errorf("marshal manifest: %w", err)
	}
	raw = append(raw, '\n')
	if err := fsutil.AtomicWriteInRoot(root, "manifest.json", raw, 0o600); err != nil {
		return Manifest{}, err
	}

	if !writeMarkdown {
		return manifest, nil
	}

	epDocs, err := ListDocs(filepath.Join(root, "episodes"))
	if err != nil {
		return Manifest{}, err
	}

	lines := []string{
		"# Dream Memory Index",
		"",
		"Distilled architectural guides, non-obvious cross-project playbooks, and session provenance.",
		"",
		"## Project Architecture Guides (`atlas/`)",
	}
	if len(manifest.Atlas) > 0 {
		for _, a := range manifest.Atlas {
			wtr := ""
			if a.WhenToRead != "" {
				wtr = " Read when: " + a.WhenToRead
			}
			lines = append(lines, fmt.Sprintf("- [%s](%s): %s%s", a.Title, a.Path, a.Description, wtr))
		}
	} else {
		lines = append(lines, "- No project guides recorded yet.")
	}

	lines = append(lines, "", "## Insights (`insights/`)")
	if len(manifest.Insights) > 0 {
		for _, ins := range manifest.Insights {
			wtr := ""
			if ins.WhenToRead != "" {
				wtr = " Read when: " + ins.WhenToRead
			}
			var badges []string
			if ins.Origin != "" {
				badges = append(badges, ins.Origin)
			}
			if ins.ProofTier != "" {
				badges = append(badges, ins.ProofTier)
			}
			if ins.PromotionEligible {
				badges = append(badges, "promotion-ready")
			}
			tagStr := ""
			if len(badges) > 0 {
				tagStr = " [" + strings.Join(badges, " · ") + "]"
			}
			lines = append(lines, fmt.Sprintf("- [%s](%s)%s: %s%s", ins.Title, ins.Path, tagStr, ins.Description, wtr))
		}
	} else {
		lines = append(lines, "- No active insights yet.")
	}

	lines = append(lines,
		"",
		"## Graveyard and Episodes",
		fmt.Sprintf("- Retired insights in `graveyard/`: %d", manifest.GraveyardCount),
		fmt.Sprintf("- Episodic session logs in `episodes/`: %d (search via `dreams recall <query>` or `dreams trace <slug> --raw`)", len(epDocs)),
	)

	idxMeta := okf.CardMeta{
		Type:        "index",
		Title:       "Dream Slow-Path Memory",
		Description: "Root map of project guides, cross-project and external insights, and session provenance.",
		Status:      "active",
		OKFVersion:  okf.Version,
		Generated:   &okf.GeneratedInfo{At: manifest.UpdatedAt, By: "dreams/store"},
	}
	if err := okf.WriteDoc(root, "index.md", idxMeta, strings.Join(lines, "\n")); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// ValidateBundle checks structural invariants across the OKF bundle: YAML
// frontmatter fields, relative Markdown links, episode transcript provenance,
// and discovery external_sources http(s) URLs.
func ValidateBundle(root string, checkTranscripts bool, brainDir ...string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{fmt.Sprintf("Bundle directory missing: %s", root)}, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return []string{fmt.Sprintf("Bundle path is not a directory: %s", root)}, nil
	}

	r, err := fsutil.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()

	allowedBrain := resolveBrainDir(brainDir...)

	var mdFiles []string
	topIdx := filepath.Join(root, "index.md")
	if st, err := os.Stat(topIdx); err == nil && !st.IsDir() {
		mdFiles = append(mdFiles, topIdx)
	}
	for _, layer := range []string{"episodes", "atlas", "insights", "graveyard"} {
		layerDir := filepath.Join(root, layer)
		entries, err := os.ReadDir(layerDir)
		if err != nil {
			continue
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && e.Name() != "index.md" {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, n := range names {
			mdFiles = append(mdFiles, filepath.Join(layerDir, n))
		}
	}

	var errs []string
	for _, md := range mdFiles {
		rel, err := filepath.Rel(root, md)
		if err != nil {
			rel = md
		}
		rawDoc, err := r.ReadFile(rel)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: failed to read/parse (%v)", rel, err))
			continue
		}
		meta, body, err := okf.ParseFrontmatter(string(rawDoc))
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: failed to read/parse (%v)", rel, err))
			continue
		}
		if meta.Type == "" && meta.Title == "" && meta.Description == "" && meta.Status == "" {
			errs = append(errs, fmt.Sprintf("%s: missing YAML frontmatter", rel))
			continue
		}
		if strings.TrimSpace(meta.Type) == "" {
			errs = append(errs, fmt.Sprintf("%s: missing required frontmatter field 'type'", rel))
		}
		if strings.TrimSpace(meta.Title) == "" {
			errs = append(errs, fmt.Sprintf("%s: missing required frontmatter field 'title'", rel))
		}
		if strings.TrimSpace(meta.Description) == "" {
			errs = append(errs, fmt.Sprintf("%s: missing required frontmatter field 'description'", rel))
		}
		if strings.TrimSpace(meta.Status) == "" {
			errs = append(errs, fmt.Sprintf("%s: missing required frontmatter field 'status'", rel))
		}

		// Verify relative Markdown card links resolve to real files.
		for _, match := range mdLinkRe.FindAllStringSubmatch(body, -1) {
			target := match[2]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			clean := strings.TrimSpace(strings.SplitN(target, "#", 2)[0])
			if clean == "" || !strings.HasSuffix(clean, ".md") {
				continue
			}
			contained, exists := checkRootRelativeRef(r, rel, clean)
			if !contained {
				errs = append(errs, fmt.Sprintf("%s: uncontained relative link '%s'", rel, target))
				continue
			}
			if !exists {
				errs = append(errs, fmt.Sprintf("%s: broken relative link '%s'", rel, target))
			}
		}

		// Verify episode raw transcript provenance.
		if meta.Type == "episode" {
			if len(meta.EpisodeSources) == 0 {
				errs = append(errs, fmt.Sprintf("%s: episode missing sources provenance", rel))
			}
			for _, src := range meta.EpisodeSources {
				if strings.TrimSpace(src.ID) == "" || strings.TrimSpace(src.Steps) == "" || strings.TrimSpace(src.Transcript) == "" {
					errs = append(errs, fmt.Sprintf("%s: episode source missing id, steps, or transcript", rel))
				} else if checkTranscripts {
					if err := fsutil.VerifyFileInRoot(allowedBrain, src.Transcript); err != nil {
						if errors.Is(err, os.ErrNotExist) {
							errs = append(errs, fmt.Sprintf("%s: transcript missing on disk: %s", rel, src.Transcript))
						} else {
							errs = append(errs, fmt.Sprintf("%s: uncontained transcript path: %s", rel, src.Transcript))
						}
					}
				}
			}
		}

		// Verify derived card source links and retrieval cues resolve.
		if meta.Type == "territory" || meta.Type == "insight" {
			if meta.Status == "active" && strings.TrimSpace(meta.WhenToRead) == "" {
				errs = append(errs, fmt.Sprintf("%s: active %s missing 'when_to_read' trigger", rel, meta.Type))
			}
			for _, src := range meta.Sources {
				contained, exists := checkRootRelativeRef(r, rel, src)
				if !contained {
					errs = append(errs, fmt.Sprintf("%s: uncontained source reference '%s'", rel, src))
					continue
				}
				if !exists {
					errs = append(errs, fmt.Sprintf("%s: broken source reference '%s'", rel, src))
				}
			}
		}

		// Verify external_sources citations on external insights (and whenever present).
		if meta.Type == "insight" && strings.ToLower(strings.TrimSpace(meta.Origin)) == "external" && len(meta.ExternalSources) == 0 {
			errs = append(errs, fmt.Sprintf("%s: external insight missing external_sources citations", rel))
		}
		for _, ext := range meta.ExternalSources {
			u := strings.TrimSpace(ext.URL)
			if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
				errs = append(errs, fmt.Sprintf("%s: external_sources entry missing http(s) url", rel))
			}
		}

		// Verify generic subfolder territories are never used on active cards.
		if meta.Status != "graveyard" && !strings.HasPrefix(filepath.ToSlash(rel), "graveyard/") {
			if meta.Type == "territory" && okf.IsGenericSubfolderTerritory(strings.TrimSuffix(filepath.Base(rel), ".md")) {
				errs = append(errs, fmt.Sprintf("%s: generic subfolder used as atlas territory", rel))
			}
			for _, t := range meta.Territories {
				if okf.IsGenericSubfolderTerritory(t) {
					errs = append(errs, fmt.Sprintf("%s: generic subfolder used in territories (%q)", rel, t))
				}
			}
		}

		// Reject shallow link dumps and plain-English violations on external insights.
		if meta.Type == "insight" && strings.ToLower(strings.TrimSpace(meta.Origin)) == "external" && meta.Status == "active" {
			for _, issue := range okf.ValidateCardQuality("insight", "external", meta, body) {
				errs = append(errs, fmt.Sprintf("%s: quality gate: %s", rel, issue))
			}
		}
	}
	return errs, nil
}

func checkRootRelativeRef(r *os.Root, baseRel, ref string) (contained bool, exists bool) {
	if strings.TrimSpace(ref) == "" || strings.ContainsRune(ref, '\x00') || strings.ContainsRune(ref, '\\') || strings.HasPrefix(ref, "/") || filepath.IsAbs(ref) {
		return false, false
	}
	joined := path.Join(path.Dir(filepath.ToSlash(baseRel)), ref)
	if joined == "" || joined == "." || joined == ".." || strings.HasPrefix(joined, "../") || strings.HasPrefix(joined, "/") {
		return false, false
	}
	_, err := r.Stat(joined)
	if err == nil {
		return true, true
	}
	if errors.Is(err, os.ErrNotExist) {
		return true, false
	}
	return false, false
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
