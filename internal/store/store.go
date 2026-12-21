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

// Package store manages OKF bundle storage, graveyard lifecycle, manifest and
// index rendering, structural validation, recall, trace, and visualizer queries.
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/score"
)

// Doc represents a loaded OKF Markdown document on disk.
type Doc struct {
	Path    string
	Name    string
	Slug    string
	Meta    okf.CardMeta
	Body    string
	ModTime time.Time
}

// EnsureBundle creates root and all canonical OKF layer subdirectories with 0700 permissions.
func EnsureBundle(root string) error {
	return fsutil.EnsureBundleDirs(root, okf.Layers)
}

// ListDocs reads and parses every *.md file in dir (excluding index.md) sorted by filename.
// If dir does not exist, ListDocs returns an empty slice and a nil error.
func ListDocs(dir string) ([]Doc, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read layer dir %q: %w", dir, err)
	}

	r, err := fsutil.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".md") || name == "index.md" {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	docs := make([]Doc, 0, len(names))
	for _, name := range names {
		p := filepath.Join(dir, name)
		data, err := r.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("read doc %q: %w", p, err)
		}
		meta, body, err := okf.ParseFrontmatter(string(data))
		if err != nil {
			return nil, fmt.Errorf("parse doc %q: %w", p, err)
		}
		var modTime time.Time
		if info, statErr := r.Stat(name); statErr == nil {
			modTime = info.ModTime().UTC()
		}
		docs = append(docs, Doc{
			Path:    p,
			Name:    name,
			Slug:    strings.TrimSuffix(name, ".md"),
			Meta:    meta,
			Body:    body,
			ModTime: modTime,
		})
	}
	return docs, nil
}

// MoveToGraveyard retires an active/draft insight card from insights/ into graveyard/
// using a path-jailed os.Root. Returns (false, nil) if the insight does not exist.
func MoveToGraveyard(root, slug, reason, asOfISO string) (bool, error) {
	if err := EnsureBundle(root); err != nil {
		return false, err
	}
	r, err := fsutil.OpenRoot(root)
	if err != nil {
		return false, err
	}
	defer func() { _ = r.Close() }()

	rawSlug := strings.TrimSuffix(strings.TrimSpace(slug), ".md")
	if rawSlug == "" || rawSlug == "." || strings.ContainsRune(rawSlug, '\x00') || strings.ContainsAny(rawSlug, `/\`) || strings.Contains(rawSlug, "..") {
		return false, fmt.Errorf("invalid insight slug %q", slug)
	}
	safeSlug := okf.Slugify(rawSlug, 64)
	srcRel := filepath.Join("insights", safeSlug+".md")
	data, err := r.ReadFile(srcRel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read insight %q: %w", srcRel, err)
	}

	meta, body, err := okf.ParseFrontmatter(string(data))
	if err != nil {
		return false, fmt.Errorf("parse insight %q: %w", srcRel, err)
	}
	meta.OriginalLayer = "insights"
	meta.Status = "graveyard"
	meta.Score = 0
	meta.RetiredAt = asOfISO
	meta.RetiredReason = okf.SanitizeProse(reason)

	if err := okf.WriteDoc(root, "graveyard/"+safeSlug+".md", meta, body); err != nil {
		return false, err
	}
	if err := r.Remove(srcRel); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("remove retired insight %q: %w", srcRel, err)
	}
	return true, nil
}

// ReviveFromGraveyard restores a retired card from graveyard/ back to its
// original layer (defaulting to schemas/ when original_layer is unset).
// For schemas, appends a direct manual-revive evidence event and guarantees
// score >= ActiveThreshold (50). boostDate defaults to today UTC when nil or zero.
func ReviveFromGraveyard(root, slug, asOfISO string, boostDate *time.Time) (string, error) {
	if err := EnsureBundle(root); err != nil {
		return "", err
	}
	r, err := fsutil.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()

	rawTrim := strings.TrimSpace(slug)
	if rawTrim == "" || strings.ContainsRune(rawTrim, '\x00') || strings.ContainsAny(rawTrim, `/\`) || strings.Contains(rawTrim, "..") {
		return "", fmt.Errorf("invalid graveyard slug %q", slug)
	}
	rawSlug := strings.TrimSuffix(rawTrim, ".md")
	if rawSlug == "" || rawSlug == "." {
		return "", fmt.Errorf("invalid graveyard slug %q", slug)
	}
	srcRel := filepath.Join("graveyard", rawSlug+".md")
	data, err := r.ReadFile(srcRel)
	if err != nil {
		return "", fmt.Errorf("read graveyard card %q: %w", srcRel, err)
	}

	meta, body, err := okf.ParseFrontmatter(string(data))
	if err != nil {
		return "", fmt.Errorf("parse graveyard card %q: %w", srcRel, err)
	}
	if asOfISO == "" {
		asOfISO = utcNowISO()
	}

	origLayer := strings.ToLower(strings.TrimSpace(meta.OriginalLayer))
	if origLayer == "atlas" || origLayer == "episodes" {
		restoredSlug := strings.TrimPrefix(rawSlug, origLayer+"--")
		if restoredSlug == "" {
			restoredSlug = rawSlug
		}
		meta.Status = "active"
		meta.RetiredAt = ""
		meta.RetiredReason = ""
		meta.OriginalLayer = ""
		meta.RevivedAt = asOfISO

		dstPath := filepath.Join(root, origLayer, restoredSlug+".md")
		if err := okf.WriteDoc(root, origLayer+"/"+restoredSlug+".md", meta, body); err != nil {
			return "", err
		}
		if err := r.Remove(srcRel); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("remove graveyard card %q: %w", srcRel, err)
		}
		return dstPath, nil
	}

	effDate := utcToday()
	if boostDate != nil && !boostDate.IsZero() {
		u := boostDate.UTC()
		effDate = time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
	}

	if strings.ToLower(strings.TrimSpace(meta.Origin)) != "external" || len(meta.EvidenceEvents) > 0 {
		terr := "general"
		if len(meta.Territories) > 0 && strings.TrimSpace(meta.Territories[0]) != "" {
			terr = strings.TrimSpace(meta.Territories[0])
		}

		events := score.EventsFromOKF(meta.EvidenceEvents, effDate)
		events = append(events, score.Event{
			EpisodeID:    effDate.Format("20060102") + "_manual_revive",
			ObservedDate: effDate,
			Evidence:     "direct",
			Territory:    terr,
			Takeaway:     "Manually revived from graveyard.",
		})
		meta.EvidenceEvents = score.ToOKFEvents(events)
		scored := score.Compute(events, effDate)
		meta.Score = max(score.ActiveThreshold, scored.Score)
	}
	meta.Status = "active"
	meta.RetiredAt = ""
	meta.RetiredReason = ""
	meta.OriginalLayer = ""
	meta.RevivedAt = asOfISO

	restoredSlug := strings.TrimPrefix(rawSlug, "insights--")
	if restoredSlug == "" {
		restoredSlug = rawSlug
	}
	dstPath := filepath.Join(root, "insights", restoredSlug+".md")
	if err := okf.WriteDoc(root, "insights/"+restoredSlug+".md", meta, body); err != nil {
		return "", err
	}
	if err := r.Remove(srcRel); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("remove graveyard card %q: %w", srcRel, err)
	}
	return dstPath, nil
}

// DeleteCard moves an active card (atlas, schemas, discoveries, episodes) into
// graveyard/ or permanently unlinks a card already in graveyard/. Path-jailed
// via os.Root. Rebuilds bundle views after completion.
func DeleteCard(root, relPath, asOfISO string) (permanent bool, err error) {
	permanent, err = deleteCardNoRender(root, relPath, asOfISO)
	if err != nil {
		return false, err
	}
	if _, err := RenderBundleViews(root, true); err != nil {
		return permanent, err
	}
	return permanent, nil
}

func deleteCardNoRender(root, relPath, asOfISO string) (permanent bool, err error) {
	if err := EnsureBundle(root); err != nil {
		return false, err
	}
	raw := strings.TrimSpace(relPath)
	if raw == "" || strings.ContainsRune(raw, '\x00') || strings.Contains(raw, "..") || strings.Contains(raw, `\`) || strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) || !strings.HasSuffix(raw, ".md") {
		return false, fmt.Errorf("invalid card path %q", relPath)
	}
	parts := strings.Split(raw, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || parts[1] == ".md" || parts[1] == "index.md" {
		return false, fmt.Errorf("invalid card path %q", relPath)
	}
	layer, name := parts[0], parts[1]
	cleaned := layer + "/" + name
	slug := strings.TrimSuffix(name, ".md")

	r, err := fsutil.OpenRoot(root)
	if err != nil {
		return false, err
	}
	defer func() { _ = r.Close() }()

	if layer == "graveyard" {
		if err := r.Remove(filepath.FromSlash(cleaned)); err != nil {
			return false, fmt.Errorf("permanently delete %q: %w", cleaned, err)
		}
		return true, nil
	}

	if layer != "atlas" && layer != "insights" && layer != "episodes" {
		return false, fmt.Errorf("unsupported delete layer %q", layer)
	}

	data, err := r.ReadFile(filepath.FromSlash(cleaned))
	if err != nil {
		return false, fmt.Errorf("read card %q: %w", cleaned, err)
	}
	meta, body, err := okf.ParseFrontmatter(string(data))
	if err != nil {
		return false, fmt.Errorf("parse card %q: %w", cleaned, err)
	}
	if asOfISO == "" {
		asOfISO = utcNowISO()
	}
	meta.OriginalLayer = layer
	meta.Status = "graveyard"
	if layer == "insights" {
		meta.Score = 0
	}
	meta.RetiredAt = asOfISO
	meta.RetiredReason = "deleted by user"

	graveName := slug + ".md"
	if layer != "insights" {
		graveName = layer + "--" + slug + ".md"
	}
	if err := okf.WriteDoc(root, "graveyard/"+graveName, meta, body); err != nil {
		return false, err
	}
	if err := r.Remove(filepath.FromSlash(cleaned)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("remove deleted card %q: %w", cleaned, err)
	}
	return false, nil
}

// DeleteAllInLayer moves all cards in kind (atlas, insights, episodes,
// or "all" for all three active layers) into graveyard/, or permanently
// deletes all cards in graveyard/ when kind == "graveyard". Rebuilds views once.
func DeleteAllInLayer(root, kind, asOfISO string) (count int, permanent bool, err error) {
	if err := EnsureBundle(root); err != nil {
		return 0, false, err
	}
	k := strings.ToLower(strings.TrimSpace(kind))
	var layers []string
	switch k {
	case "graveyard":
		layers = []string{"graveyard"}
		permanent = true
	case "all":
		layers = []string{"atlas", "insights", "episodes"}
	case "atlas", "insights", "episodes":
		layers = []string{k}
	default:
		return 0, false, fmt.Errorf("unsupported delete-all kind %q", kind)
	}

	for _, layer := range layers {
		docs, err := ListDocs(filepath.Join(root, layer))
		if err != nil {
			return count, permanent, err
		}
		for _, doc := range docs {
			if _, err := deleteCardNoRender(root, layer+"/"+doc.Name, asOfISO); err != nil {
				return count, permanent, err
			}
			count++
		}
	}
	if _, err := RenderBundleViews(root, true); err != nil {
		return count, permanent, err
	}
	return count, permanent, nil
}

func utcNowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func utcToday() time.Time {
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}
