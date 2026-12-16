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

package mcpserver

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/score"
	"github.com/danicat/dreams/internal/setup"
	"github.com/danicat/dreams/internal/store"
)

// GraphProject represents a project node (tree / planet) in the Memory Graph.
type GraphProject struct {
	Slug         string `json:"slug"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	RelPath      string `json:"rel_path"`
	ADRCount     int    `json:"adr_count"`
	EpisodeCount int    `json:"episode_count"`
}

// GraphEpisode represents a session episode node (leaf / moon) in the Memory Graph.
type GraphEpisode struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	RelPath     string   `json:"rel_path"`
	Territories []string `json:"territories"`
	Salience    string   `json:"salience"`
	Date        string   `json:"date"`
}

// GraphInsight represents a unified insight node (internal lifeline/constellation,
// external research beacon, or merged insight) in the Memory Graph.
type GraphInsight struct {
	Slug              string   `json:"slug"`
	Title             string   `json:"title"`
	Description       string   `json:"description"`
	RelPath           string   `json:"rel_path"`
	Origin            string   `json:"origin"`
	Score             int      `json:"score,omitempty"`
	ProofTier         string   `json:"proof_tier,omitempty"`
	Territories       []string `json:"territories"`
	EpisodeIDs        []string `json:"episode_ids,omitempty"`
	PromotionEligible bool     `json:"promotion_eligible,omitempty"`
}

// GraphSkill represents a skill fruit / guiding star linked to an insight.
type GraphSkill struct {
	Slug       string `json:"slug"`
	SchemaSlug string `json:"schema_slug"`
	SkillName  string `json:"skill_name"`
	Summary    string `json:"summary"`
	IsDraft    bool   `json:"is_draft"`
}

// GraphGraveyard represents a retired card resting in the graveyard.
type GraphGraveyard struct {
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	RelPath       string `json:"rel_path"`
	OriginalLayer string `json:"original_layer"`
	RetiredReason string `json:"retired_reason"`
}

// MemoryGraphData is the structured graph payload consumed by Garden and Cosmos views.
type MemoryGraphData struct {
	ProjectsDir string           `json:"projects_dir"`
	Projects    []GraphProject   `json:"projects"`
	Episodes    []GraphEpisode   `json:"episodes"`
	Insights    []GraphInsight   `json:"insights"`
	Skills      []GraphSkill     `json:"skills"`
	Graveyard   []GraphGraveyard `json:"graveyard"`
}

func buildMemoryGraph(okfDir string) (MemoryGraphData, error) {
	rc, _ := setup.LoadRuntimeConfig(okfDir)
	data := MemoryGraphData{
		ProjectsDir: rc.ResolvedProjectsDir(),
		Projects:    []GraphProject{},
		Episodes:    []GraphEpisode{},
		Insights:    []GraphInsight{},
		Skills:      []GraphSkill{},
		Graveyard:   []GraphGraveyard{},
	}

	epDocs, err := store.ListDocs(filepath.Join(okfDir, "episodes"))
	if err != nil {
		return data, err
	}
	epCountByTerr := make(map[string]int)
	for _, doc := range epDocs {
		terrs := make([]string, 0, len(doc.Meta.Territories))
		seen := make(map[string]bool)
		for _, t := range doc.Meta.Territories {
			c := okf.CanonicalizeTerritory(t)
			if c != "" && !seen[c] {
				seen[c] = true
				terrs = append(terrs, c)
				epCountByTerr[c]++
			}
		}
		sal := doc.Meta.Salience
		if sal == "" {
			sal = "notable"
		}
		title := doc.Meta.Title
		if title == "" {
			title = doc.Slug
		}
		epDate := okf.EpisodeDateFromID(doc.Slug, time.Time{}).Format("2006-01-02")
		data.Episodes = append(data.Episodes, GraphEpisode{
			ID:          doc.Slug,
			Title:       title,
			RelPath:     "episodes/" + doc.Name,
			Territories: terrs,
			Salience:    sal,
			Date:        epDate,
		})
	}

	atlasDocs, err := store.ListDocs(filepath.Join(okfDir, "atlas"))
	if err != nil {
		return data, err
	}
	for _, doc := range atlasDocs {
		if doc.Meta.Status == "archived" {
			continue
		}
		title := doc.Meta.Title
		if title == "" {
			title = doc.Slug
		}
		canon := okf.CanonicalizeTerritory(doc.Slug)
		data.Projects = append(data.Projects, GraphProject{
			Slug:         doc.Slug,
			Title:        title,
			Description:  doc.Meta.Description,
			RelPath:      "atlas/" + doc.Name,
			ADRCount:     len(doc.Meta.ADRTitles),
			EpisodeCount: epCountByTerr[canon],
		})
	}

	drafts, _ := listSkillDrafts(okfDir)
	draftBySchema := make(map[string]SkillDraft, len(drafts))
	for _, d := range drafts {
		key := d.SchemaSlug
		if key == "" {
			key = d.Slug
		}
		draftBySchema[key] = d
		data.Skills = append(data.Skills, GraphSkill{
			Slug:       d.Slug,
			SchemaSlug: key,
			SkillName:  d.SkillName,
			Summary:    d.Summary,
			IsDraft:    d.Status != "promoted",
		})
	}

	insightDocs, err := store.ListDocs(filepath.Join(okfDir, "insights"))
	if err != nil {
		return data, err
	}
	for _, doc := range insightDocs {
		terrs := make([]string, 0, len(doc.Meta.Territories))
		for _, t := range doc.Meta.Territories {
			if c := okf.CanonicalizeTerritory(t); c != "" {
				terrs = append(terrs, c)
			}
		}
		epIDs := make([]string, 0, len(doc.Meta.EvidenceEvents))
		seenEp := make(map[string]bool)
		for _, ev := range doc.Meta.EvidenceEvents {
			if ev.Episode != "" && !seenEp[ev.Episode] {
				seenEp[ev.Episode] = true
				epIDs = append(epIDs, ev.Episode)
			}
		}
		for _, src := range doc.Meta.Sources {
			if strings.HasPrefix(src, "../episodes/") {
				eid := strings.TrimSuffix(strings.TrimPrefix(src, "../episodes/"), ".md")
				if eid != "" && !seenEp[eid] {
					seenEp[eid] = true
					epIDs = append(epIDs, eid)
				}
			}
		}
		title := doc.Meta.Title
		if title == "" {
			title = doc.Slug
		}
		origin := strings.ToLower(strings.TrimSpace(doc.Meta.Origin))
		if origin == "" {
			if len(doc.Meta.ExternalSources) > 0 {
				origin = "external"
			} else {
				origin = "internal"
			}
		}
		tier := doc.Meta.ProofTier
		if tier == "" && len(doc.Meta.ExternalSources) > 0 {
			tier = "T2"
		}
		promoEligible := doc.Meta.Score >= score.PromotionThreshold
		data.Insights = append(data.Insights, GraphInsight{
			Slug:              doc.Slug,
			Title:             title,
			Description:       doc.Meta.Description,
			RelPath:           "insights/" + doc.Name,
			Origin:            origin,
			Score:             doc.Meta.Score,
			ProofTier:         tier,
			Territories:       terrs,
			EpisodeIDs:        epIDs,
			PromotionEligible: promoEligible,
		})
		if promoEligible {
			if _, hasDraft := draftBySchema[doc.Slug]; !hasDraft {
				data.Skills = append(data.Skills, GraphSkill{
					Slug:       doc.Slug,
					SchemaSlug: doc.Slug,
					SkillName:  title,
					Summary:    doc.Meta.Description,
					IsDraft:    false,
				})
			}
		}
	}

	graveDocs, err := store.ListDocs(filepath.Join(okfDir, "graveyard"))
	if err != nil {
		return data, err
	}
	for _, doc := range graveDocs {
		title := doc.Meta.Title
		if title == "" {
			title = doc.Slug
		}
		orig := doc.Meta.OriginalLayer
		if orig == "" {
			orig = "insights"
		}
		data.Graveyard = append(data.Graveyard, GraphGraveyard{
			Slug:          doc.Slug,
			Title:         title,
			RelPath:       "graveyard/" + doc.Name,
			OriginalLayer: orig,
			RetiredReason: doc.Meta.RetiredReason,
		})
	}

	return data, nil
}
