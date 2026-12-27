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
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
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

const (
	docReadWorkers   = 8
	maxCachedDocDirs = 64
)

type cachedDocEntry struct {
	size        int64
	modTimeNano int64
	doc         Doc
}

var (
	docCacheMu sync.RWMutex
	docCache   = make(map[string]map[string]cachedDocEntry)
)

func cloneDoc(d Doc) Doc {
	m := d.Meta
	if m.Territories != nil {
		m.Territories = slices.Clone(m.Territories)
	}
	if m.Tags != nil {
		m.Tags = slices.Clone(m.Tags)
	}
	if m.Motifs != nil {
		m.Motifs = slices.Clone(m.Motifs)
	}
	if m.WorkspaceMarkers != nil {
		m.WorkspaceMarkers = slices.Clone(m.WorkspaceMarkers)
	}
	if m.ADRTitles != nil {
		m.ADRTitles = slices.Clone(m.ADRTitles)
	}
	if m.Sources != nil {
		m.Sources = slices.Clone(m.Sources)
	}
	if m.EpisodeSources != nil {
		m.EpisodeSources = slices.Clone(m.EpisodeSources)
	}
	if m.EvidenceEvents != nil {
		m.EvidenceEvents = slices.Clone(m.EvidenceEvents)
	}
	if m.ExternalSources != nil {
		m.ExternalSources = slices.Clone(m.ExternalSources)
	}
	if m.Promotion != nil {
		cp := *m.Promotion
		m.Promotion = &cp
	}
	if m.Generated != nil {
		cp := *m.Generated
		m.Generated = &cp
	}
	d.Meta = m
	return d
}

// ListDocs reads and parses every *.md file in dir (excluding index.md) sorted by filename.
// If dir does not exist, ListDocs returns an empty slice and a nil error.
// Parsed documents are validated per-file against live (size, modTime) metadata
// so unchanged files return immediately without re-opening on disk, while any
// added, edited, deleted, or symlinked file is re-read via *os.Root.
func ListDocs(dir string) ([]Doc, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read layer dir %q: %w", dir, err)
	}

	type fileCandidate struct {
		name  string
		entry os.DirEntry
	}
	candidates := make([]fileCandidate, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".md") || name == "index.md" {
			continue
		}
		candidates = append(candidates, fileCandidate{name: name, entry: e})
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].name < candidates[j].name
	})

	if len(candidates) == 0 {
		return []Doc{}, nil
	}

	cacheKey, err := filepath.Abs(dir)
	if err != nil {
		cacheKey = filepath.Clean(dir)
	}

	docs := make([]Doc, len(candidates))
	type missJob struct {
		idx  int
		name string
	}
	var misses []missJob
	seenNames := make(map[string]struct{}, len(candidates))

	docCacheMu.RLock()
	dirEntries := docCache[cacheKey]
	for i, c := range candidates {
		seenNames[c.name] = struct{}{}
		// Always route symlinks through os.Root to enforce confinement.
		if c.entry.Type()&os.ModeSymlink != 0 {
			misses = append(misses, missJob{idx: i, name: c.name})
			continue
		}
		info, infoErr := c.entry.Info()
		if infoErr != nil || info.Mode()&os.ModeSymlink != 0 {
			misses = append(misses, missJob{idx: i, name: c.name})
			continue
		}
		if dirEntries != nil {
			if cached, ok := dirEntries[c.name]; ok && cached.size == info.Size() && cached.modTimeNano == info.ModTime().UnixNano() {
				docs[i] = cloneDoc(cached.doc)
				continue
			}
		}
		misses = append(misses, missJob{idx: i, name: c.name})
	}
	docCacheMu.RUnlock()

	if len(misses) == 0 {
		return docs, nil
	}

	r, err := fsutil.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()

	type loadedMiss struct {
		idx         int
		name        string
		size        int64
		modTimeNano int64
		doc         Doc
		err         error
	}
	results := make([]loadedMiss, len(misses))
	workers := min(docReadWorkers, len(misses))
	if workers <= 1 {
		for i, job := range misses {
			doc, sz, mt, readErr := readDocInRoot(r, dir, job.name)
			results[i] = loadedMiss{idx: job.idx, name: job.name, size: sz, modTimeNano: mt, doc: doc, err: readErr}
		}
	} else {
		jobsCh := make(chan int, len(misses))
		for i := range misses {
			jobsCh <- i
		}
		close(jobsCh)
		var wg sync.WaitGroup
		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobsCh {
					job := misses[i]
					doc, sz, mt, readErr := readDocInRoot(r, dir, job.name)
					results[i] = loadedMiss{idx: job.idx, name: job.name, size: sz, modTimeNano: mt, doc: doc, err: readErr}
				}
			}()
		}
		wg.Wait()
	}

	for _, res := range results {
		if res.err != nil {
			return nil, res.err
		}
		docs[res.idx] = cloneDoc(res.doc)
	}

	docCacheMu.Lock()
	if len(docCache) >= maxCachedDocDirs {
		if _, exists := docCache[cacheKey]; !exists {
			docCache = make(map[string]map[string]cachedDocEntry)
		}
	}
	bucket := docCache[cacheKey]
	if bucket == nil {
		bucket = make(map[string]cachedDocEntry, len(candidates))
		docCache[cacheKey] = bucket
	}
	for k := range bucket {
		if _, stillPresent := seenNames[k]; !stillPresent {
			delete(bucket, k)
		}
	}
	for _, res := range results {
		bucket[res.name] = cachedDocEntry{
			size:        res.size,
			modTimeNano: res.modTimeNano,
			doc:         res.doc,
		}
	}
	docCacheMu.Unlock()

	return docs, nil
}

// loadDocsByNames reads and parses only the specified *.md filenames inside dir,
// leveraging the per-file (size, modTime) validated doc cache and bounded
// parallel *os.Root reads. Missing files are skipped cleanly when ignoreMissing
// is true.
func loadDocsByNames(dir string, names []string, ignoreMissing bool) ([]Doc, error) {
	if len(names) == 0 {
		return nil, nil
	}
	cacheKey, err := filepath.Abs(dir)
	if err != nil {
		cacheKey = filepath.Clean(dir)
	}

	type slot struct {
		name string
		hit  bool
		doc  Doc
	}
	slots := make([]slot, len(names))
	type missJob struct {
		idx  int
		name string
	}
	var misses []missJob

	docCacheMu.RLock()
	dirEntries := docCache[cacheKey]
	for i, name := range names {
		slots[i].name = name
		full := filepath.Join(dir, name)
		info, statErr := os.Lstat(full)
		if statErr != nil {
			if ignoreMissing && errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			misses = append(misses, missJob{idx: i, name: name})
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			misses = append(misses, missJob{idx: i, name: name})
			continue
		}
		if dirEntries != nil {
			if cached, ok := dirEntries[name]; ok && cached.size == info.Size() && cached.modTimeNano == info.ModTime().UnixNano() {
				slots[i].hit = true
				slots[i].doc = cloneDoc(cached.doc)
				continue
			}
		}
		misses = append(misses, missJob{idx: i, name: name})
	}
	docCacheMu.RUnlock()

	if len(misses) > 0 {
		r, err := fsutil.OpenRoot(dir)
		if err != nil {
			if ignoreMissing && errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			return nil, err
		}
		defer func() { _ = r.Close() }()

		type loadedMiss struct {
			idx         int
			name        string
			size        int64
			modTimeNano int64
			doc         Doc
			missing     bool
			err         error
		}
		results := make([]loadedMiss, len(misses))
		workers := min(docReadWorkers, len(misses))
		if workers <= 1 {
			for i, job := range misses {
				doc, sz, mt, readErr := readDocInRoot(r, dir, job.name)
				if readErr != nil && ignoreMissing && errors.Is(readErr, os.ErrNotExist) {
					results[i] = loadedMiss{idx: job.idx, name: job.name, missing: true}
					continue
				}
				results[i] = loadedMiss{idx: job.idx, name: job.name, size: sz, modTimeNano: mt, doc: doc, err: readErr}
			}
		} else {
			jobsCh := make(chan int, len(misses))
			for i := range misses {
				jobsCh <- i
			}
			close(jobsCh)
			var wg sync.WaitGroup
			for range workers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := range jobsCh {
						job := misses[i]
						doc, sz, mt, readErr := readDocInRoot(r, dir, job.name)
						if readErr != nil && ignoreMissing && errors.Is(readErr, os.ErrNotExist) {
							results[i] = loadedMiss{idx: job.idx, name: job.name, missing: true}
							continue
						}
						results[i] = loadedMiss{idx: job.idx, name: job.name, size: sz, modTimeNano: mt, doc: doc, err: readErr}
					}
				}()
			}
			wg.Wait()
		}

		for _, res := range results {
			if res.err != nil {
				return nil, res.err
			}
			if !res.missing {
				slots[res.idx].hit = true
				slots[res.idx].doc = cloneDoc(res.doc)
			}
		}

		docCacheMu.Lock()
		if len(docCache) >= maxCachedDocDirs {
			if _, exists := docCache[cacheKey]; !exists {
				docCache = make(map[string]map[string]cachedDocEntry)
			}
		}
		bucket := docCache[cacheKey]
		if bucket == nil {
			bucket = make(map[string]cachedDocEntry, len(results))
			docCache[cacheKey] = bucket
		}
		for _, res := range results {
			if !res.missing {
				bucket[res.name] = cachedDocEntry{
					size:        res.size,
					modTimeNano: res.modTimeNano,
					doc:         res.doc,
				}
			}
		}
		docCacheMu.Unlock()
	}

	out := make([]Doc, 0, len(slots))
	for _, s := range slots {
		if s.hit {
			out = append(out, s.doc)
		}
	}
	return out, nil
}

func readDocInRoot(r *os.Root, dir, name string) (Doc, int64, int64, error) {
	p := filepath.Join(dir, name)
	f, err := r.Open(name)
	if err != nil {
		return Doc{}, 0, 0, fmt.Errorf("read doc %q: %w", p, err)
	}
	info, statErr := f.Stat()
	data, readErr := io.ReadAll(f)
	_ = f.Close()
	if readErr != nil {
		return Doc{}, 0, 0, fmt.Errorf("read doc %q: %w", p, readErr)
	}
	meta, body, err := okf.ParseFrontmatter(string(data))
	if err != nil {
		return Doc{}, 0, 0, fmt.Errorf("parse doc %q: %w", p, err)
	}
	var modTime time.Time
	var size int64 = int64(len(data))
	var modTimeNano int64
	if statErr == nil && info != nil {
		modTime = info.ModTime().UTC()
		size = info.Size()
		modTimeNano = info.ModTime().UnixNano()
	}
	return Doc{
		Path:    p,
		Name:    name,
		Slug:    strings.TrimSuffix(name, ".md"),
		Meta:    meta,
		Body:    body,
		ModTime: modTime,
	}, size, modTimeNano, nil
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
		for _, rawTerr := range meta.Territories {
			if canon := okf.CanonicalizeTerritory(rawTerr); canon != "" {
				terr = canon
				break
			}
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
