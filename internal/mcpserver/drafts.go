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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/okf"
)

const skillDraftsDir = "skill_drafts"

// SkillDraft is a persisted Agent Skill preview or promoted skill record generated from a Dreams insight.
type SkillDraft struct {
	Slug          string `json:"slug"`
	SchemaSlug    string `json:"schema_slug"`
	SkillName     string `json:"skill_name"`
	Summary       string `json:"summary"`
	SkillMarkdown string `json:"skill_markdown"`
	Status        string `json:"status,omitempty"`
	PromotedAt    string `json:"promoted_at,omitempty"`
	InstalledPath string `json:"installed_path,omitempty"`
	UpdatedAt     string `json:"updated_at"`
}

// SkillCandidate is a promotion-ready schema that does not yet have a saved draft.
type SkillCandidate struct {
	Slug          string             `json:"slug"`
	Path          string             `json:"path"`
	RelPath       string             `json:"rel_path"`
	Title         string             `json:"title"`
	Description   string             `json:"description"`
	Score         int                `json:"score"`
	Territories   []string           `json:"territories,omitempty"`
	PromotionNote *okf.PromotionNote `json:"promotion_note,omitempty"`
}

func validateSlugInput(slug string) (string, error) {
	raw := strings.TrimSpace(slug)
	if raw == "" || strings.ContainsRune(raw, '\x00') || strings.ContainsAny(raw, `/\`) || strings.Contains(raw, "..") {
		return "", fmt.Errorf("invalid slug %q", slug)
	}
	safe := okf.Slugify(raw, 64)
	if safe == "" || safe == "untitled" {
		return "", fmt.Errorf("invalid slug %q", slug)
	}
	return safe, nil
}

func saveSkillDraft(okfDir string, draft SkillDraft) error {
	safeSlug, err := validateSlugInput(draft.Slug)
	if err != nil {
		return fmt.Errorf("invalid skill draft slug %q: %w", draft.Slug, err)
	}
	draft.Slug = safeSlug
	if draft.SchemaSlug == "" {
		draft.SchemaSlug = safeSlug
	}
	if strings.TrimSpace(draft.Status) == "" {
		draft.Status = "draft"
	}
	raw, err := json.MarshalIndent(draft, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal skill draft: %w", err)
	}
	raw = append(raw, '\n')
	return fsutil.AtomicWriteInRoot(okfDir, skillDraftsDir+"/"+safeSlug+".json", raw, 0o600)
}

func listSkillDrafts(okfDir string) ([]SkillDraft, error) {
	dir := filepath.Join(okfDir, skillDraftsDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []SkillDraft{}, nil
		}
		return nil, fmt.Errorf("read skill_drafts dir: %w", err)
	}
	r, err := fsutil.OpenRoot(okfDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()

	drafts := make([]SkillDraft, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := r.ReadFile(filepath.Join(skillDraftsDir, entry.Name()))
		if err != nil {
			continue
		}
		var d SkillDraft
		if err := json.Unmarshal(raw, &d); err != nil {
			continue
		}
		if d.Slug == "" {
			d.Slug = strings.TrimSuffix(entry.Name(), ".json")
		}
		if d.SchemaSlug == "" {
			d.SchemaSlug = d.Slug
		}
		if strings.TrimSpace(d.Status) == "" {
			d.Status = "draft"
		}
		drafts = append(drafts, d)
	}

	sort.Slice(drafts, func(i, j int) bool {
		if drafts[i].UpdatedAt != drafts[j].UpdatedAt {
			return drafts[i].UpdatedAt > drafts[j].UpdatedAt
		}
		return drafts[i].Slug < drafts[j].Slug
	})
	return drafts, nil
}

func discardSkillDraft(okfDir, slug string) (bool, error) {
	safeSlug, err := validateSlugInput(slug)
	if err != nil {
		return false, err
	}
	r, err := fsutil.OpenRoot(okfDir)
	if err != nil {
		return false, err
	}
	defer func() { _ = r.Close() }()

	rel := filepath.Join(skillDraftsDir, safeSlug+".json")
	if err := r.Remove(rel); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("remove skill draft %q: %w", safeSlug, err)
	}
	return true, nil
}

func markSkillPromoted(okfDir, slug, installedPath string) (SkillDraft, error) {
	safeSlug, err := validateSlugInput(slug)
	if err != nil {
		return SkillDraft{}, err
	}
	r, err := fsutil.OpenRoot(okfDir)
	if err != nil {
		return SkillDraft{}, err
	}
	defer func() { _ = r.Close() }()

	rel := filepath.Join(skillDraftsDir, safeSlug+".json")
	raw, err := r.ReadFile(rel)
	if err != nil {
		return SkillDraft{}, fmt.Errorf("read skill draft %q: %w", safeSlug, err)
	}
	var d SkillDraft
	if err := json.Unmarshal(raw, &d); err != nil {
		return SkillDraft{}, fmt.Errorf("parse skill draft %q: %w", safeSlug, err)
	}
	nowISO := time.Now().UTC().Format(time.RFC3339)
	d.Slug = safeSlug
	if d.SchemaSlug == "" {
		d.SchemaSlug = safeSlug
	}
	d.Status = "promoted"
	if d.PromotedAt == "" {
		d.PromotedAt = nowISO
	}
	if p := strings.TrimSpace(installedPath); p != "" {
		d.InstalledPath = p
	}
	d.UpdatedAt = nowISO
	if err := saveSkillDraft(okfDir, d); err != nil {
		return SkillDraft{}, err
	}

	// Best-effort: stamp graduated_as on the source insight card if it exists.
	if schemaSlug, err := validateSlugInput(d.SchemaSlug); err == nil {
		insightRel := filepath.Join("insights", schemaSlug+".md")
		if rawInsight, err := r.ReadFile(insightRel); err == nil {
			if meta, body, err := okf.ParseFrontmatter(string(rawInsight)); err == nil {
				if meta.Promotion == nil {
					meta.Promotion = &okf.PromotionNote{}
				}
				meta.Promotion.GraduatedAs = d.SkillName
				if meta.Promotion.NotedAt == "" {
					meta.Promotion.NotedAt = nowISO
				}
				_ = okf.WriteDoc(okfDir, "insights/"+schemaSlug+".md", meta, body)
			}
		}
	}
	return d, nil
}
