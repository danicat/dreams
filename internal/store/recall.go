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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/score"
	"github.com/danicat/dreams/internal/transcript"
)

// RecallResult holds the formatted Markdown recall output and query metadata.
type RecallResult struct {
	Text      string `json:"text"`
	Mode      string `json:"mode"`
	Query     string `json:"query"`
	Territory string `json:"territory"`
	Hits      int    `json:"hits"`
}

// SupportingEpisode represents a grounding episode referenced by a card.
type SupportingEpisode struct {
	Slug     string `json:"slug"`
	RelPath  string `json:"rel_path"`
	Title    string `json:"title"`
	Date     string `json:"date,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Takeaway string `json:"takeaway,omitempty"`
	Exists   bool   `json:"exists"`
}

// CardSummary is the lightweight visualizer/API summary of a single OKF card.
type CardSummary struct {
	Kind               string              `json:"kind"`
	Origin             string              `json:"origin,omitempty"`
	Slug               string              `json:"slug"`
	Path               string              `json:"path"`
	Title              string              `json:"title"`
	Description        string              `json:"description"`
	WhenToRead         string              `json:"when_to_read,omitempty"`
	Status             string              `json:"status"`
	Score              int                 `json:"score,omitempty"`
	Territories        []string            `json:"territories,omitempty"`
	Tags               []string            `json:"tags,omitempty"`
	Sources            []string            `json:"sources,omitempty"`
	ProofTier          string              `json:"proof_tier,omitempty"`
	PromotionEligible  bool                `json:"promotion_eligible,omitempty"`
	PromotionNote      *okf.PromotionNote  `json:"promotion_note,omitempty"`
	GeneratedAt        string              `json:"generated_at,omitempty"`
	UpdatedAt          string              `json:"updated_at,omitempty"`
	EpisodeCount       int                 `json:"episode_count,omitempty"`
	SupportingEpisodes []SupportingEpisode `json:"supporting_episodes,omitempty"`
}

// CardDetail is the full parsed card returned by ReadCard.
type CardDetail struct {
	Path               string              `json:"path"`
	Meta               okf.CardMeta        `json:"meta"`
	Body               string              `json:"body"`
	Raw                string              `json:"raw"`
	GeneratedAt        string              `json:"generated_at,omitempty"`
	UpdatedAt          string              `json:"updated_at,omitempty"`
	SupportingEpisodes []SupportingEpisode `json:"supporting_episodes,omitempty"`
}

// Recall searches the OKF bundle by keyword query, canonicalized territory, or
// full index dump (showAll).
func Recall(root, query, territory string, showAll bool) (RecallResult, error) {
	if showAll {
		txt := "No Dream index found."
		if r, err := fsutil.OpenRoot(root); err == nil {
			if data, err := r.ReadFile("index.md"); err == nil {
				txt = string(data)
			}
			_ = r.Close()
		}
		atlas, _ := ListDocs(filepath.Join(root, "atlas"))
		insights, _ := ListDocs(filepath.Join(root, "insights"))
		return RecallResult{
			Text: txt,
			Mode: "all",
			Hits: len(atlas) + len(insights),
		}, nil
	}

	if strings.TrimSpace(territory) != "" {
		slug := okf.CanonicalizeTerritory(territory)
		lines := []string{fmt.Sprintf("# Recall: %s", slug)}

		hasAtlas := false
		if r, err := fsutil.OpenRoot(root); err == nil {
			if data, err := r.ReadFile(filepath.Join("atlas", slug+".md")); err == nil {
				if _, body, err := okf.ParseFrontmatter(string(data)); err == nil {
					hasAtlas = true
					lines = append(lines, "", strings.TrimSpace(body))
				}
			}
			_ = r.Close()
		}
		if !hasAtlas {
			lines = append(lines, fmt.Sprintf("\nNo spatial map yet for `%s`.", slug))
		}

		insights, err := ListDocs(filepath.Join(root, "insights"))
		if err != nil {
			return RecallResult{}, err
		}
		var matchedInsights []Doc
		for _, doc := range insights {
			if hasTerritory(doc.Meta.Territories, slug) {
				matchedInsights = append(matchedInsights, doc)
			}
		}
		sort.Slice(matchedInsights, func(i, j int) bool {
			if matchedInsights[i].Meta.Score != matchedInsights[j].Meta.Score {
				return matchedInsights[i].Meta.Score > matchedInsights[j].Meta.Score
			}
			return matchedInsights[i].Slug < matchedInsights[j].Slug
		})
		if len(matchedInsights) > 0 {
			lines = append(lines, "", "## Linked Insights")
			for _, doc := range matchedInsights {
				var tags []string
				if doc.Meta.Origin != "" {
					tags = append(tags, doc.Meta.Origin)
				}
				if doc.Meta.Score > 0 {
					tags = append(tags, fmt.Sprintf("%d pts", doc.Meta.Score))
				}
				if doc.Meta.ProofTier != "" {
					tags = append(tags, doc.Meta.ProofTier)
				}
				tagStr := ""
				if len(tags) > 0 {
					tagStr = ", `" + strings.Join(tags, " · ") + "`"
				}
				lines = append(lines, fmt.Sprintf("- **%s** (`insights/%s`%s): %s", doc.Meta.Title, doc.Name, tagStr, doc.Meta.Description))
			}
		}

		eps, err := ListDocs(filepath.Join(root, "episodes"))
		if err != nil {
			return RecallResult{}, err
		}
		var matchedEps []Doc
		for i := len(eps) - 1; i >= 0; i-- {
			if hasTerritory(eps[i].Meta.Territories, slug) {
				matchedEps = append(matchedEps, eps[i])
			}
		}
		if len(matchedEps) > 0 {
			lines = append(lines, "", "## Episodes")
			limit := min(15, len(matchedEps))
			for _, doc := range matchedEps[:limit] {
				sal := doc.Meta.Salience
				if sal == "" {
					sal = "notable"
				}
				lines = append(lines, fmt.Sprintf("- `%s` [%s]: %s", doc.Name, sal, doc.Meta.Title))
			}
		}

		hits := len(matchedInsights) + len(matchedEps)
		if hasAtlas {
			hits++
		}
		return RecallResult{
			Text:      strings.Join(lines, "\n"),
			Mode:      "territory",
			Territory: slug,
			Hits:      hits,
		}, nil
	}

	fields := strings.Fields(query)
	if len(fields) == 0 {
		return RecallResult{
			Text: "Provide a query, --territory <slug>, or --all.",
			Mode: "empty",
		}, nil
	}
	qClean := strings.Join(fields, " ")
	terms := make([]string, len(fields))
	for i, f := range fields {
		terms[i] = strings.ToLower(f)
	}

	type hit struct {
		score int
		rel   string
		title string
		desc  string
	}
	var hits []hit
	for _, layer := range []string{"atlas", "insights", "episodes", "graveyard"} {
		docs, err := ListDocs(filepath.Join(root, layer))
		if err != nil {
			return RecallResult{}, err
		}
		for _, doc := range docs {
			hay := strings.ToLower(fmt.Sprintf("%s %s %s %s", doc.Slug, doc.Meta.Title, doc.Meta.Description, doc.Body))
			sc := 0
			for _, term := range terms {
				sc += strings.Count(hay, term)
			}
			if sc > 0 {
				title := doc.Meta.Title
				if title == "" {
					title = doc.Slug
				}
				hits = append(hits, hit{
					score: sc,
					rel:   layer + "/" + doc.Name,
					title: title,
					desc:  doc.Meta.Description,
				})
			}
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].rel < hits[j].rel
	})

	if len(hits) == 0 {
		return RecallResult{
			Text:  fmt.Sprintf("No matches found for: %s", query),
			Mode:  "query",
			Query: qClean,
			Hits:  0,
		}, nil
	}

	out := []string{fmt.Sprintf("# Recall Results for `%s` (%d matches)", query, len(hits)), ""}
	limit := min(20, len(hits))
	for _, h := range hits[:limit] {
		out = append(out, fmt.Sprintf("- **%s** (`%s`): %s", h.title, h.rel, h.desc))
	}
	return RecallResult{
		Text:  strings.Join(out, "\n"),
		Mode:  "query",
		Query: qClean,
		Hits:  len(hits),
	}, nil
}

func resolveBrainDir(override ...string) string {
	for _, b := range override {
		if s := strings.TrimSpace(b); s != "" {
			return s
		}
	}
	if env := strings.TrimSpace(os.Getenv("DREAM_BRAIN_DIR")); env != "" {
		return env
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".gemini", "antigravity", "brain")
	}
	return ""
}

// Trace resolves a card target inside root (path-jailed via os.Root) and
// formats its external sources, grounding episodes, and optional raw transcript steps.
// When includeRaw is true, transcript reads are confined to brainDir (or
// DREAM_BRAIN_DIR / ~/.gemini/antigravity/brain when omitted).
func Trace(root, target string, includeRaw bool, brainDir ...string) (string, error) {
	rawTrim := strings.TrimSpace(target)
	if rawTrim == "" || strings.ContainsRune(rawTrim, '\x00') || strings.ContainsAny(rawTrim, `/\`) || strings.Contains(rawTrim, "..") {
		return "", fmt.Errorf("%w: invalid Dream card target %q", os.ErrNotExist, target)
	}
	rawClean := strings.TrimSuffix(rawTrim, ".md")
	if rawClean == "" || rawClean == "." {
		return "", fmt.Errorf("%w: invalid Dream card target %q", os.ErrNotExist, target)
	}

	allowedBrain := resolveBrainDir(brainDir...)

	r, err := fsutil.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()

	layers := []string{"insights", "graveyard", "atlas", "episodes", "promotions"}
	var foundRel string
	var foundData []byte
	for _, layer := range layers {
		rel := filepath.Join(layer, rawClean+".md")
		data, err := r.ReadFile(rel)
		if err == nil {
			foundRel = rel
			foundData = data
			break
		}
	}
	if foundRel == "" {
		return "", fmt.Errorf("%w: no Dream card found matching %q in %s", os.ErrNotExist, target, root)
	}

	meta, _, err := okf.ParseFrontmatter(string(foundData))
	if err != nil {
		return "", fmt.Errorf("parse card %q: %w", foundRel, err)
	}

	title := meta.Title
	if title == "" {
		title = rawClean
	}
	scoreStr := "n/a"
	if meta.Type == "insight" && meta.Score > 0 || meta.Score > 0 {
		scoreStr = fmt.Sprintf("%d", meta.Score)
	}
	lines := []string{
		fmt.Sprintf("# Trace: %s", title),
		fmt.Sprintf("- File: `%s`", filepath.Join(root, foundRel)),
		fmt.Sprintf("- Type: `%s` | Status: `%s` | Score: `%s`", meta.Type, meta.Status, scoreStr),
	}

	var epRels []string
	addEp := func(epRel string) {
		if !slices.Contains(epRels, epRel) {
			if _, err := r.Stat(epRel); err == nil {
				epRels = append(epRels, epRel)
			}
		}
	}

	if meta.Type == "episode" {
		addEp(foundRel)
	} else {
		for _, ev := range meta.EvidenceEvents {
			eid := strings.TrimSuffix(strings.TrimSpace(ev.Episode), ".md")
			if eid != "" && !strings.ContainsAny(eid, `/\`) && !strings.Contains(eid, "..") {
				addEp(filepath.Join("episodes", eid+".md"))
			}
		}
		for _, src := range meta.Sources {
			cleaned := filepath.Clean(filepath.Join(filepath.Dir(foundRel), src))
			if filepath.Dir(cleaned) == "episodes" && strings.HasSuffix(cleaned, ".md") {
				addEp(cleaned)
			}
		}
	}

	if len(meta.ExternalSources) > 0 {
		lines = append(lines, fmt.Sprintf("- External Sources: %d", len(meta.ExternalSources)))
		for _, ext := range meta.ExternalSources {
			if strings.TrimSpace(ext.URL) == "" {
				continue
			}
			tier := ext.Tier
			if tier == "" {
				tier = "T2"
			}
			t := ext.Title
			if t == "" {
				t = ext.URL
			}
			lines = append(lines, fmt.Sprintf("  - `[%s]` %s -> %s", tier, t, ext.URL))
		}
	}

	lines = append(lines, fmt.Sprintf("- Grounding Episodes: %d", len(epRels)))
	for _, epRel := range epRels {
		epData, err := r.ReadFile(epRel)
		if err != nil {
			continue
		}
		epMeta, _, err := okf.ParseFrontmatter(string(epData))
		if err != nil {
			continue
		}
		epSlug := strings.TrimSuffix(filepath.Base(epRel), ".md")
		lines = append(lines, fmt.Sprintf("\n## Episode `%s`: %s", epSlug, epMeta.Title))
		for _, src := range epMeta.EpisodeSources {
			lines = append(lines, fmt.Sprintf("- Session `%s` steps `%s` -> `%s`", src.ID, src.Steps, src.Transcript))
			if includeRaw {
				if err := fsutil.VerifyFileInRoot(allowedBrain, src.Transcript); err != nil {
					lines = append(lines, fmt.Sprintf("  (refused uncontained transcript path: %v)", err))
					continue
				}
				rawLines, err := transcript.ReadRawSteps(src.Transcript, src.Steps, transcript.DefaultRawMaxLines)
				if err != nil {
					lines = append(lines, fmt.Sprintf("  (error reading transcript: %v)", err))
				} else {
					lines = append(lines, rawLines...)
				}
			}
		}
	}

	return strings.Join(lines, "\n"), nil
}

// ListCards returns structured CardSummary entries for the visualizer and MCP
// tools. kind may be "" (all layers) or one of "atlas", "insights",
// "graveyard", "episodes".
func ListCards(root, kind, territory string, limit int) ([]CardSummary, error) {
	allKinds := []string{"atlas", "insights", "graveyard", "episodes"}
	var targetKinds []string
	kClean := strings.ToLower(strings.TrimSpace(kind))
	if kClean == "" {
		targetKinds = allKinds
	} else {
		if !slices.Contains(allKinds, kClean) {
			return nil, fmt.Errorf("unsupported card kind %q", kind)
		}
		targetKinds = []string{kClean}
	}

	canonTerr := ""
	if strings.TrimSpace(territory) != "" {
		canonTerr = okf.CanonicalizeTerritory(territory)
	}

	var (
		epDocsLoaded bool
		epDocs       []Doc
		epIndex      map[string]Doc
	)

	// Load target layer docs first. For episodes with no territory filter and a
	// positive limit, sort filenames descending (newest first) and read only the
	// top `limit` files instead of scanning the entire episodes/ archive.
	layerDocs := make(map[string][]Doc, len(targetKinds))
	for _, k := range targetKinds {
		if k == "episodes" && canonTerr == "" && limit > 0 {
			epDir := filepath.Join(root, "episodes")
			entries, err := os.ReadDir(epDir)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					layerDocs[k] = nil
					continue
				}
				return nil, fmt.Errorf("read layer dir %q: %w", epDir, err)
			}
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if strings.HasSuffix(name, ".md") && name != "index.md" {
					names = append(names, name)
				}
			}
			sort.Slice(names, func(i, j int) bool {
				return strings.TrimSuffix(names[i], ".md") > strings.TrimSuffix(names[j], ".md")
			})
			if len(names) > limit {
				names = names[:limit]
			}
			loaded, err := loadDocsByNames(epDir, names, false)
			if err != nil {
				return nil, err
			}
			layerDocs[k] = loaded
			continue
		}
		loaded, err := ListDocs(filepath.Join(root, k))
		if err != nil {
			return nil, err
		}
		layerDocs[k] = loaded
		if k == "episodes" {
			epDocsLoaded = true
			epDocs = loaded
			epIndex = make(map[string]Doc, len(loaded))
			for _, ep := range loaded {
				epIndex[ep.Slug] = ep
			}
		}
	}

	// For non-episode layers, collect only the episode slugs actually referenced
	// by the matched cards and load just those specific episode files instead of
	// scanning every episode on disk.
	if !epDocsLoaded {
		neededSet := make(map[string]struct{})
		var neededNames []string
		for _, k := range targetKinds {
			if k == "episodes" {
				continue
			}
			for _, doc := range layerDocs[k] {
				if canonTerr != "" {
					if k == "atlas" {
						if okf.CanonicalizeTerritory(doc.Slug) != canonTerr {
							continue
						}
					} else if !hasTerritory(doc.Meta.Territories, canonTerr) {
						continue
					}
				}
				for _, slug := range referencedEpisodeSlugs(doc.Meta) {
					if _, seen := neededSet[slug]; !seen {
						neededSet[slug] = struct{}{}
						neededNames = append(neededNames, slug+".md")
					}
				}
			}
		}
		epIndex = make(map[string]Doc, len(neededNames))
		if len(neededNames) > 0 {
			loaded, err := loadDocsByNames(filepath.Join(root, "episodes"), neededNames, true)
			if err == nil {
				for _, ep := range loaded {
					epIndex[ep.Slug] = ep
				}
			}
		}
	}

	var out []CardSummary
	for _, k := range targetKinds {
		docs := layerDocs[k]
		if k == "episodes" && epDocsLoaded {
			docs = epDocs
		}
		var layerCards []CardSummary
		for _, doc := range docs {
			if canonTerr != "" {
				if k == "atlas" {
					if okf.CanonicalizeTerritory(doc.Slug) != canonTerr {
						continue
					}
				} else if !hasTerritory(doc.Meta.Territories, canonTerr) {
					continue
				}
			}
			title := doc.Meta.Title
			if title == "" {
				title = doc.Slug
			}
			sources := doc.Meta.Sources
			if len(sources) == 0 && len(doc.Meta.EpisodeSources) > 0 {
				sources = make([]string, 0, len(doc.Meta.EpisodeSources))
				for _, es := range doc.Meta.EpisodeSources {
					sources = append(sources, es.ID)
				}
			}
			origin := strings.ToLower(strings.TrimSpace(doc.Meta.Origin))
			if k == "insights" && origin == "" {
				if len(doc.Meta.ExternalSources) > 0 {
					origin = "external"
				} else {
					origin = "internal"
				}
			}
			generatedAt, updatedAt := resolveCardTimestamps(k, doc.Slug, doc.Meta, doc.ModTime)
			var supporting []SupportingEpisode
			if k != "episodes" {
				supporting = resolveSupportingEpisodes(root, doc.Meta, epIndex)
			}
			layerCards = append(layerCards, CardSummary{
				Kind:               k,
				Origin:             origin,
				Slug:               doc.Slug,
				Path:               k + "/" + doc.Name,
				Title:              title,
				Description:        doc.Meta.Description,
				WhenToRead:         doc.Meta.WhenToRead,
				Status:             doc.Meta.Status,
				Score:              doc.Meta.Score,
				Territories:        doc.Meta.Territories,
				Tags:               doc.Meta.Tags,
				Sources:            sources,
				ProofTier:          doc.Meta.ProofTier,
				PromotionEligible:  k == "insights" && doc.Meta.Score >= score.PromotionThreshold,
				PromotionNote:      doc.Meta.Promotion,
				GeneratedAt:        generatedAt,
				UpdatedAt:          updatedAt,
				EpisodeCount:       len(supporting),
				SupportingEpisodes: supporting,
			})
		}
		switch k {
		case "insights":
			sort.Slice(layerCards, func(i, j int) bool {
				if layerCards[i].Score != layerCards[j].Score {
					return layerCards[i].Score > layerCards[j].Score
				}
				return layerCards[i].Slug < layerCards[j].Slug
			})
		case "episodes":
			sort.Slice(layerCards, func(i, j int) bool {
				return layerCards[i].Slug > layerCards[j].Slug
			})
		default:
			sort.Slice(layerCards, func(i, j int) bool {
				return layerCards[i].Slug < layerCards[j].Slug
			})
		}
		out = append(out, layerCards...)
	}

	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ReadCard reads and parses a single OKF Markdown card by its bundle-relative
// path (for example "insights/my-card.md"), strictly path-jailed via os.Root.
func ReadCard(root, relPath string) (CardDetail, error) {
	raw := strings.TrimSpace(relPath)
	if raw == "" || strings.ContainsRune(raw, '\x00') || strings.Contains(raw, "..") || strings.Contains(raw, `\`) || strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) || !strings.HasSuffix(raw, ".md") {
		return CardDetail{}, fmt.Errorf("invalid card path %q", relPath)
	}
	parts := strings.Split(raw, "/")
	if len(parts) > 2 {
		return CardDetail{}, fmt.Errorf("invalid card path %q", relPath)
	}
	for _, p := range parts {
		if p == "" || p == "." {
			return CardDetail{}, fmt.Errorf("invalid card path %q", relPath)
		}
	}
	cleaned := filepath.FromSlash(raw)
	r, err := fsutil.OpenRoot(root)
	if err != nil {
		return CardDetail{}, err
	}
	defer func() { _ = r.Close() }()

	data, err := r.ReadFile(cleaned)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return CardDetail{}, fmt.Errorf("card %q not found: %w", cleaned, err)
		}
		return CardDetail{}, fmt.Errorf("read card %q: %w", cleaned, err)
	}
	meta, body, err := okf.ParseFrontmatter(string(data))
	if err != nil {
		return CardDetail{}, fmt.Errorf("parse card %q: %w", cleaned, err)
	}
	var modTime time.Time
	if info, statErr := r.Stat(cleaned); statErr == nil {
		modTime = info.ModTime().UTC()
	}
	kind := ""
	slug := strings.TrimSuffix(parts[len(parts)-1], ".md")
	if len(parts) == 2 {
		kind = parts[0]
	}
	generatedAt, updatedAt := resolveCardTimestamps(kind, slug, meta, modTime)
	var supporting []SupportingEpisode
	if kind != "episodes" {
		supporting = resolveSupportingEpisodes(root, meta, nil)
	}
	return CardDetail{
		Path:               filepath.ToSlash(cleaned),
		Meta:               meta,
		Body:               body,
		Raw:                string(data),
		GeneratedAt:        generatedAt,
		UpdatedAt:          updatedAt,
		SupportingEpisodes: supporting,
	}, nil
}

func parseCardTimestamp(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

func episodeDateFromSlug(slug string) (time.Time, bool) {
	s1 := time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	s2 := time.Date(1971, 1, 1, 0, 0, 0, 0, time.UTC)
	d1 := okf.EpisodeDateFromID(slug, s1)
	d2 := okf.EpisodeDateFromID(slug, s2)
	if d1.Equal(d2) {
		return d1.UTC(), true
	}
	return time.Time{}, false
}

func resolveCardTimestamps(kind, slug string, meta okf.CardMeta, modTime time.Time) (generatedAt, updatedAt string) {
	var genRaw string
	if meta.Generated != nil {
		genRaw = strings.TrimSpace(meta.Generated.At)
	}
	if genRaw != "" {
		if t, ok := parseCardTimestamp(genRaw); ok {
			generatedAt = t.UTC().Format(time.RFC3339)
		} else {
			generatedAt = genRaw
		}
	} else if kind == "episodes" {
		if d, ok := episodeDateFromSlug(slug); ok {
			generatedAt = d.UTC().Format(time.RFC3339)
		} else if !modTime.IsZero() {
			generatedAt = modTime.UTC().Format(time.RFC3339)
		}
	} else if !modTime.IsZero() {
		generatedAt = modTime.UTC().Format(time.RFC3339)
	}

	var latest time.Time
	consider := func(t time.Time) {
		if !t.IsZero() && (latest.IsZero() || t.After(latest)) {
			latest = t.UTC()
		}
	}
	consider(modTime)
	if genRaw != "" {
		if t, ok := parseCardTimestamp(genRaw); ok {
			consider(t)
		}
	}
	if t, ok := parseCardTimestamp(meta.RevivedAt); ok {
		consider(t)
	}
	if t, ok := parseCardTimestamp(meta.RetiredAt); ok {
		consider(t)
	}
	for _, ev := range meta.EvidenceEvents {
		if t, ok := parseCardTimestamp(ev.Date); ok {
			consider(t)
		}
	}

	if !latest.IsZero() {
		updatedAt = latest.UTC().Format(time.RFC3339)
	} else if generatedAt != "" {
		updatedAt = generatedAt
	}
	return generatedAt, updatedAt
}

func isValidEpisodeSlug(slug string) bool {
	if slug == "" || slug == "." || strings.ContainsRune(slug, '\x00') || strings.ContainsAny(slug, `/\`) || strings.Contains(slug, "..") {
		return false
	}
	return true
}

func episodeSlugFromSource(src string) string {
	s := strings.TrimSpace(src)
	var rem string
	switch {
	case strings.HasPrefix(s, "../episodes/"):
		rem = strings.TrimPrefix(s, "../episodes/")
	case strings.HasPrefix(s, "episodes/"):
		rem = strings.TrimPrefix(s, "episodes/")
	default:
		return ""
	}
	if !strings.HasSuffix(rem, ".md") {
		return ""
	}
	slug := strings.TrimSuffix(rem, ".md")
	if !isValidEpisodeSlug(slug) {
		return ""
	}
	return slug
}

func referencedEpisodeSlugs(meta okf.CardMeta) []string {
	var slugs []string
	seen := make(map[string]struct{})
	add := func(raw string) {
		slug := strings.TrimSuffix(strings.TrimSpace(raw), ".md")
		if !isValidEpisodeSlug(slug) {
			return
		}
		if _, ok := seen[slug]; !ok {
			seen[slug] = struct{}{}
			slugs = append(slugs, slug)
		}
	}
	for _, ev := range meta.EvidenceEvents {
		add(ev.Episode)
	}
	for _, src := range meta.Sources {
		if slug := episodeSlugFromSource(src); slug != "" {
			add(slug)
		}
	}
	for _, es := range meta.EpisodeSources {
		add(es.ID)
	}
	return slugs
}

func resolveSupportingEpisodes(root string, meta okf.CardMeta, epIndex map[string]Doc) []SupportingEpisode {
	type epEntry struct {
		slug     string
		date     string
		evidence string
		takeaway string
	}
	var ordered []epEntry
	pos := make(map[string]int)

	addEntry := func(slug, date, evidence, takeaway string) {
		slug = strings.TrimSuffix(strings.TrimSpace(slug), ".md")
		if !isValidEpisodeSlug(slug) {
			return
		}
		if idx, exists := pos[slug]; exists {
			if ordered[idx].date == "" && date != "" {
				ordered[idx].date = date
			}
			if ordered[idx].evidence == "" && evidence != "" {
				ordered[idx].evidence = evidence
			}
			if ordered[idx].takeaway == "" && takeaway != "" {
				ordered[idx].takeaway = takeaway
			}
			return
		}
		pos[slug] = len(ordered)
		ordered = append(ordered, epEntry{
			slug:     slug,
			date:     strings.TrimSpace(date),
			evidence: strings.TrimSpace(evidence),
			takeaway: strings.TrimSpace(takeaway),
		})
	}

	for _, ev := range meta.EvidenceEvents {
		addEntry(ev.Episode, ev.Date, ev.Evidence, ev.Takeaway)
	}
	for _, src := range meta.Sources {
		if slug := episodeSlugFromSource(src); slug != "" {
			addEntry(slug, "", "", "")
		}
	}
	for _, es := range meta.EpisodeSources {
		addEntry(es.ID, "", "", "")
	}

	if len(ordered) == 0 {
		return nil
	}

	if epIndex == nil && strings.TrimSpace(root) != "" {
		names := make([]string, 0, len(ordered))
		for _, entry := range ordered {
			names = append(names, entry.slug+".md")
		}
		if loaded, err := loadDocsByNames(filepath.Join(root, "episodes"), names, true); err == nil {
			epIndex = make(map[string]Doc, len(loaded))
			for _, ep := range loaded {
				epIndex[ep.Slug] = ep
			}
		}
	}

	out := make([]SupportingEpisode, 0, len(ordered))
	for _, entry := range ordered {
		title := entry.slug
		exists := false
		if epIndex != nil {
			if doc, ok := epIndex[entry.slug]; ok {
				exists = true
				if t := strings.TrimSpace(doc.Meta.Title); t != "" {
					title = t
				}
			}
		}
		date := entry.date
		if date == "" {
			if d, ok := episodeDateFromSlug(entry.slug); ok {
				date = d.Format("2006-01-02")
			}
		}
		out = append(out, SupportingEpisode{
			Slug:     entry.slug,
			RelPath:  "episodes/" + entry.slug + ".md",
			Title:    title,
			Date:     date,
			Evidence: entry.evidence,
			Takeaway: entry.takeaway,
			Exists:   exists,
		})
	}
	return out
}

func hasTerritory(territories []string, canonTarget string) bool {
	for _, t := range territories {
		if okf.CanonicalizeTerritory(t) == canonTarget {
			return true
		}
	}
	return false
}
