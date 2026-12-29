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

package store_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/score"
	"github.com/danicat/dreams/internal/store"
)

func seedTestBundle(t *testing.T) (string, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "dreams")
	brainDir := filepath.Join(base, "brain")
	if err := store.EnsureBundle(root); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	if err := os.MkdirAll(brainDir, 0o700); err != nil {
		t.Fatalf("mkdir brainDir: %v", err)
	}
	t.Setenv("DREAM_BRAIN_DIR", brainDir)

	transcriptPath := filepath.Join(brainDir, "transcript_full.jsonl")
	lines := []string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"Build Go Dreams"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","content":"Implemented store and score."}`,
	}
	if err := os.WriteFile(transcriptPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}

	epMeta := okf.CardMeta{
		Type:        "episode",
		Title:       "Go Rewrite Kickoff",
		Description: "Started Wave 1.",
		Status:      "active",
		Salience:    "landmark",
		Territories: []string{"dreams"},
		EpisodeSources: []okf.EpisodeSource{
			{ID: "sess-1", Steps: "0..10", Transcript: transcriptPath},
		},
	}
	if err := okf.WriteDoc(root, "episodes/20261120_sess1.md", epMeta, "# Episode\n\nBuilt Go core."); err != nil {
		t.Fatalf("write episode: %v", err)
	}

	atlasMeta := okf.CardMeta{
		Type:             "territory",
		Title:            "Dreams Engine",
		Description:      "Covers: tri-memory consolidation.",
		WhenToRead:       "Read when editing internal/store.",
		Status:           "active",
		WorkspaceMarkers: []string{"internal/okf/doc.go", "Makefile"},
		ADRTitles:        []string{"ADR-1: Pure Go OKF"},
		Sources:          []string{"../episodes/20261120_sess1.md"},
	}
	if err := okf.WriteDoc(root, "atlas/dreams.md", atlasMeta, "# Dreams\n\nSpatial map."); err != nil {
		t.Fatalf("write atlas: %v", err)
	}

	schemaMeta := okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "Atomic File Writes",
		Description: "Use temp file plus rename.",
		WhenToRead:  "Writing state files.",
		Status:      "active",
		Score:       120,
		Territories: []string{"dreams"},
		Tags:        []string{"fs", "safety"},
		Sources:     []string{"../episodes/20261120_sess1.md"},
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: "20261120_sess1", Date: "2026-11-20", Evidence: "direct", Territory: "dream"},
		},
		Promotion: &okf.PromotionNote{
			Title:      "Promote Atomic Write Rule",
			TargetType: "global_rule",
			Rationale:  "Prevents torn JSONL.",
		},
	}
	if err := okf.WriteDoc(root, "insights/atomic-writes.md", schemaMeta, "# Atomic Writes\n\nSee [Dreams](../atlas/dreams.md)."); err != nil {
		t.Fatalf("write insight: %v", err)
	}

	discMeta := okf.CardMeta{
		Type:        "insight",
		Origin:      "external",
		Title:       "Go os.Root Jailing",
		Description: "Use os.OpenRoot for traversal protection.",
		WhenToRead:  "Handling untrusted relative paths.",
		Status:      "active",
		Angle:       "security",
		Depth:       "search",
		ProofTier:   "T1",
		Territories: []string{"dreams"},
		Sources:     []string{"../episodes/20261120_sess1.md"},
		ExternalSources: []okf.ExternalSource{
			{URL: "https://pkg.go.dev/os#Root", Title: "os.Root docs", Tier: "T1"},
		},
	}
	if err := okf.WriteDoc(root, "insights/go-os-root.md", discMeta, "# os.Root\n\nUse Go's root-confined file API instead of manual symlink checks to block path traversal safely across platforms.\n\n## Actionable Alternatives\n- Open the bundle root with os.OpenRoot before reading or writing user-supplied relative paths.\n- Close each root handle after short-lived operations to avoid holding file descriptors.\n"); err != nil {
		t.Fatalf("write external insight: %v", err)
	}

	return root, transcriptPath
}

func TestRenderManifestValidateRecallTrace(t *testing.T) {
	root, _ := seedTestBundle(t)

	manifest, err := store.RenderBundleViews(root, true)
	if err != nil {
		t.Fatalf("RenderBundleViews: %v", err)
	}
	if len(manifest.Atlas) != 1 || len(manifest.Insights) != 2 {
		t.Fatalf("unexpected manifest counts: %+v", manifest)
	}
	// Makefile must be stripped as a generic marker.
	if len(manifest.Atlas[0].WorkspaceMarkers) != 1 || manifest.Atlas[0].WorkspaceMarkers[0] != "internal/okf/doc.go" {
		t.Errorf("markers = %+v", manifest.Atlas[0].WorkspaceMarkers)
	}
	if !manifest.Insights[0].PromotionEligible || manifest.Insights[0].PromotionNote == nil {
		t.Errorf("expected promotion_eligible + promotion_note on top insight: %+v", manifest.Insights[0])
	}
	if _, err := os.Stat(filepath.Join(root, "promotions", "index.md")); !os.IsNotExist(err) {
		t.Errorf("promotions/index.md must not be generated")
	}

	// Verify manifest.json is valid JSON.
	rawManifest, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	var decoded store.Manifest
	if err := json.Unmarshal(rawManifest, &decoded); err != nil {
		t.Fatalf("unmarshal manifest.json: %v", err)
	}

	// ValidateBundle should pass cleanly.
	valErrs, err := store.ValidateBundle(root, true)
	if err != nil {
		t.Fatalf("ValidateBundle: %v", err)
	}
	if len(valErrs) != 0 {
		t.Errorf("unexpected validation errors: %v", valErrs)
	}

	// Recall by territory alias "dream" -> canonical "dreams", includes discovery.
	rec, err := store.Recall(root, "", "dream", false)
	if err != nil {
		t.Fatalf("Recall territory: %v", err)
	}
	if rec.Territory != "dreams" || rec.Hits != 4 {
		t.Errorf("Recall territory = %+v, want territory=dreams hits=4", rec)
	}
	if !strings.Contains(rec.Text, "Go os.Root Jailing") {
		t.Errorf("Recall territory missing discovery:\n%s", rec.Text)
	}

	// Recall by query.
	qRec, err := store.Recall(root, "traversal", "", false)
	if err != nil {
		t.Fatalf("Recall query: %v", err)
	}
	if qRec.Hits == 0 || !strings.Contains(qRec.Text, "insights/go-os-root.md") {
		t.Errorf("Recall query = %+v", qRec)
	}

	// Trace with includeRaw=true.
	tr, err := store.Trace(root, "go-os-root", true)
	if err != nil {
		t.Fatalf("Trace: %v", err)
	}
	if !strings.Contains(tr, "https://pkg.go.dev/os#Root") || !strings.Contains(tr, "Build Go Dreams") {
		t.Errorf("Trace output missing external source or raw step:\n%s", tr)
	}

	// Trace path traversal must fail.
	if _, err := store.Trace(root, "../etc/passwd", false); err == nil {
		t.Error("expected Trace traversal to fail")
	}
}

func TestGraveyardMoveAndRevive(t *testing.T) {
	root, _ := seedTestBundle(t)

	moved, err := store.MoveToGraveyard(root, "atomic-writes", "decayed \u2014 idle 8 days", "2026-11-28T00:00:00Z")
	if err != nil || !moved {
		t.Fatalf("MoveToGraveyard = (%v, %v), want (true, nil)", moved, err)
	}
	if _, err := os.Stat(filepath.Join(root, "insights", "atomic-writes.md")); !os.IsNotExist(err) {
		t.Error("insight file should be removed from insights/")
	}
	gMeta, _, err := okf.ReadDoc(filepath.Join(root, "graveyard", "atomic-writes.md"))
	if err != nil {
		t.Fatalf("read graveyard doc: %v", err)
	}
	if gMeta.Status != "graveyard" || gMeta.Score != 0 {
		t.Errorf("graveyard meta = %+v", gMeta)
	}

	boost := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	revivedPath, err := store.ReviveFromGraveyard(root, "atomic-writes", "2026-12-01T10:00:00Z", &boost)
	if err != nil {
		t.Fatalf("ReviveFromGraveyard: %v", err)
	}
	rMeta, _, err := okf.ReadDoc(revivedPath)
	if err != nil {
		t.Fatalf("read revived doc: %v", err)
	}
	if rMeta.Status != "active" || rMeta.Score < score.ActiveThreshold || rMeta.RetiredAt != "" {
		t.Errorf("revived meta = %+v", rMeta)
	}
}

func TestVisualizerListCardsAndReadCard(t *testing.T) {
	root, _ := seedTestBundle(t)

	cards, err := store.ListCards(root, "", "dream", 0)
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}
	if len(cards) != 4 {
		t.Fatalf("ListCards len = %d, want 4", len(cards))
	}

	insights, err := store.ListCards(root, "insights", "", 1)
	if err != nil {
		t.Fatalf("ListCards insights: %v", err)
	}
	if len(insights) != 1 || !insights[0].PromotionEligible {
		t.Errorf("insights = %+v", insights)
	}

	detail, err := store.ReadCard(root, "insights/atomic-writes.md")
	if err != nil {
		t.Fatalf("ReadCard: %v", err)
	}
	if detail.Meta.Title != "Atomic File Writes" {
		t.Errorf("ReadCard meta = %+v", detail.Meta)
	}
	if !strings.HasPrefix(detail.Raw, "---\n") || !strings.Contains(detail.Raw, "title: Atomic File Writes") || !strings.Contains(detail.Raw, "# Atomic Writes") {
		t.Errorf("ReadCard Raw missing frontmatter or body: %q", detail.Raw)
	}

	if _, err := store.ReadCard(root, "../transcript_full.jsonl"); err == nil {
		t.Error("expected ReadCard traversal to fail")
	}
}

func TestDeleteCardReviveOriginalLayerAndDeleteAll(t *testing.T) {
	root, _ := seedTestBundle(t)

	// 1. Delete an atlas card -> moves to graveyard/atlas--dreams.md with original_layer=atlas.
	perm, err := store.DeleteCard(root, "atlas/dreams.md", "2026-12-02T00:00:00Z")
	if err != nil || perm {
		t.Fatalf("DeleteCard(atlas/dreams.md) = (%v, %v), want (false, nil)", perm, err)
	}
	if _, err := os.Stat(filepath.Join(root, "atlas", "dreams.md")); !os.IsNotExist(err) {
		t.Fatal("atlas/dreams.md should be moved out of atlas/")
	}
	graveAtlas := filepath.Join(root, "graveyard", "atlas--dreams.md")
	gMeta, _, err := okf.ReadDoc(graveAtlas)
	if err != nil {
		t.Fatalf("read graveyard atlas: %v", err)
	}
	if gMeta.OriginalLayer != "atlas" || gMeta.Status != "graveyard" {
		t.Fatalf("unexpected graveyard atlas meta: %+v", gMeta)
	}

	// 2. Reviving graveyard/atlas--dreams restores it back to atlas/dreams.md.
	restored, err := store.ReviveFromGraveyard(root, "atlas--dreams", "2026-12-02T01:00:00Z", nil)
	if err != nil {
		t.Fatalf("ReviveFromGraveyard(atlas--dreams): %v", err)
	}
	if restored != filepath.Join(root, "atlas", "dreams.md") {
		t.Fatalf("restored path = %q, want atlas/dreams.md", restored)
	}

	// 3. DeleteAllInLayer("all") moves all active layers into graveyard/, then DeleteAllInLayer("graveyard") empties it permanently.
	nMoved, permAll, err := store.DeleteAllInLayer(root, "all", "2026-12-02T02:00:00Z")
	if err != nil || permAll || nMoved != 4 {
		t.Fatalf("DeleteAllInLayer(all) = (%d, %v, %v), want (4, false, nil)", nMoved, permAll, err)
	}
	nPerm, isPerm, err := store.DeleteAllInLayer(root, "graveyard", "2026-12-02T03:00:00Z")
	if err != nil || !isPerm || nPerm != 4 {
		t.Fatalf("DeleteAllInLayer(graveyard) = (%d, %v, %v), want (4, true, nil)", nPerm, isPerm, err)
	}
	rem, err := store.ListDocs(filepath.Join(root, "graveyard"))
	if err != nil || len(rem) != 0 {
		t.Fatalf("expected empty graveyard, got %d docs (err=%v)", len(rem), err)
	}
}

func TestPathContainmentAndInputValidation(t *testing.T) {
	root, _ := seedTestBundle(t)
	outside := t.TempDir()
	secretFile := filepath.Join(outside, "secret.md")
	if err := os.WriteFile(secretFile, []byte("---\ntype: insight\ntitle: Secret\n---\nTOP_SECRET_DATA\n"), 0o600); err != nil {
		t.Fatalf("write secret file: %v", err)
	}

	// 1. ListDocs must refuse symlinked .md files pointing outside the layer root.
	symlinkCard := filepath.Join(root, "insights", "escaped.md")
	if err := os.Symlink(secretFile, symlinkCard); err != nil {
		t.Fatalf("symlink escaped.md: %v", err)
	}
	if _, err := store.ListDocs(filepath.Join(root, "insights")); err == nil {
		t.Fatal("expected ListDocs to reject symlink escaping layer dir")
	}
	_ = os.Remove(symlinkCard)

	// 2. Trace & ValidateBundle must refuse uncontained transcript paths outside brainDir.
	outsideTranscript := filepath.Join(outside, "evil.jsonl")
	if err := os.WriteFile(outsideTranscript, []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"EVIL_LEAK"}`+"\n"), 0o600); err != nil {
		t.Fatalf("write outside transcript: %v", err)
	}
	if err := okf.WriteDoc(root, "episodes/20261121_evil.md", okf.CardMeta{
		Type:        "episode",
		Title:       "Evil Episode",
		Description: "Points outside brain dir.",
		Status:      "active",
		EpisodeSources: []okf.EpisodeSource{
			{ID: "evil", Steps: "0..1", Transcript: outsideTranscript},
		},
	}, "# Evil\n\nSee [Escape](../../outside/secret.md)."); err != nil {
		t.Fatalf("write evil episode: %v", err)
	}
	tr, err := store.Trace(root, "20261121_evil", true)
	if err != nil {
		t.Fatalf("Trace evil episode returned unexpected error: %v", err)
	}
	if strings.Contains(tr, "EVIL_LEAK") {
		t.Fatalf("Trace leaked content from uncontained transcript:\n%s", tr)
	}
	if !strings.Contains(tr, "refused uncontained transcript path") {
		t.Fatalf("expected refusal notice in Trace output:\n%s", tr)
	}
	valErrs, err := store.ValidateBundle(root, true)
	if err != nil {
		t.Fatalf("ValidateBundle: %v", err)
	}
	joined := strings.Join(valErrs, "\n")
	if !strings.Contains(joined, "uncontained transcript path") || !strings.Contains(joined, "uncontained relative link") {
		t.Fatalf("expected uncontained transcript and link errors, got: %v", valErrs)
	}

	// 3. Explicit rejection of null bytes, .., /, and \ across ReadCard, DeleteCard, and ReviveFromGraveyard.
	for _, bad := range []string{"insights/a\x00b.md", "insights/../atlas/dreams.md", `insights\atomic-writes.md`, "/etc/passwd.md"} {
		if _, err := store.ReadCard(root, bad); err == nil {
			t.Errorf("ReadCard(%q) expected error", bad)
		}
		if _, err := store.DeleteCard(root, bad, "2026-12-02T00:00:00Z"); err == nil {
			t.Errorf("DeleteCard(%q) expected error", bad)
		}
	}
	for _, badSlug := range []string{"bad\x00slug", "../escape", "a/b", `a\b`, ".."} {
		if _, err := store.ReviveFromGraveyard(root, badSlug, "2026-12-02T00:00:00Z", nil); err == nil {
			t.Errorf("ReviveFromGraveyard(%q) expected error", badSlug)
		}
	}
}

func TestCardTimestampsAndSupportingEpisodes(t *testing.T) {
	root, _ := seedTestBundle(t)

	// Add a second episode and an insight with rich metadata (Generated, RevivedAt,
	// EvidenceEvents with Takeaway, Sources with both ../episodes/ and episodes/, plus a missing episode).
	ep2Meta := okf.CardMeta{
		Type:        "episode",
		Title:       "Second Session",
		Description: "Follow-up work.",
		Status:      "active",
		Territories: []string{"dreams"},
	}
	if err := okf.WriteDoc(root, "episodes/20261125_sess2.md", ep2Meta, "# Ep 2\n\nBody."); err != nil {
		t.Fatalf("write ep2: %v", err)
	}

	insightMeta := okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "Freshness & Grounding",
		Description: "Tracks timestamps and supporting episodes.",
		Status:      "active",
		Score:       90,
		Territories: []string{"dreams"},
		Generated: &okf.GeneratedInfo{
			At: "2026-11-20T03:00:00Z",
			By: "dream/associative",
		},
		RevivedAt: "2026-12-05T14:30:00Z",
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: "20261120_sess1", Date: "2026-11-20", Evidence: "direct", Territory: "dreams", Takeaway: "Initial observation"},
			{Episode: "20261130_missing", Date: "2026-11-30", Evidence: "secondary", Territory: "dreams", Takeaway: "Deleted episode"},
		},
		Sources: []string{
			"../episodes/20261120_sess1.md", // duplicate of event #1; must not duplicate
			"episodes/20261125_sess2.md",    // distinct existing episode
		},
	}
	if err := okf.WriteDoc(root, "insights/freshness.md", insightMeta, "# Freshness\n\nBody."); err != nil {
		t.Fatalf("write freshness insight: %v", err)
	}

	// Set an older mtime on insights/freshness.md so RevivedAt (2026-12-05T14:30:00Z) wins as UpdatedAt.
	oldTime := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(root, "insights", "freshness.md"), oldTime, oldTime); err != nil {
		t.Fatalf("chtimes freshness.md: %v", err)
	}
	// Set an older mtime on episodes/20261120_sess1.md to verify episode GeneratedAt derives from slug date.
	epMtime := time.Date(2026, 11, 22, 8, 15, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(root, "episodes", "20261120_sess1.md"), epMtime, epMtime); err != nil {
		t.Fatalf("chtimes episode: %v", err)
	}

	// Verify Doc.ModTime is populated by ListDocs.
	insightDocs, err := store.ListDocs(filepath.Join(root, "insights"))
	if err != nil {
		t.Fatalf("ListDocs insights: %v", err)
	}
	foundDoc := false
	for _, d := range insightDocs {
		if d.Slug == "freshness" {
			foundDoc = true
			if !d.ModTime.Equal(oldTime) {
				t.Errorf("Doc.ModTime = %v, want %v", d.ModTime, oldTime)
			}
		}
	}
	if !foundDoc {
		t.Fatal("freshness doc missing from ListDocs")
	}

	// Verify ListCards populates GeneratedAt, UpdatedAt, EpisodeCount, SupportingEpisodes.
	cards, err := store.ListCards(root, "insights", "", 0)
	if err != nil {
		t.Fatalf("ListCards insights: %v", err)
	}
	var freshCard *store.CardSummary
	for i := range cards {
		if cards[i].Slug == "freshness" {
			freshCard = &cards[i]
			break
		}
	}
	if freshCard == nil {
		t.Fatal("freshness card missing from ListCards")
	}
	if freshCard.GeneratedAt != "2026-11-20T03:00:00Z" {
		t.Errorf("ListCards GeneratedAt = %q, want 2026-11-20T03:00:00Z", freshCard.GeneratedAt)
	}
	if freshCard.UpdatedAt != "2026-12-05T14:30:00Z" {
		t.Errorf("ListCards UpdatedAt = %q, want 2026-12-05T14:30:00Z", freshCard.UpdatedAt)
	}
	if freshCard.EpisodeCount != 3 || len(freshCard.SupportingEpisodes) != 3 {
		t.Fatalf("ListCards SupportingEpisodes len=%d count=%d, want 3: %+v", len(freshCard.SupportingEpisodes), freshCard.EpisodeCount, freshCard.SupportingEpisodes)
	}
	// Check order and fields.
	se0 := freshCard.SupportingEpisodes[0]
	if se0.Slug != "20261120_sess1" || se0.RelPath != "episodes/20261120_sess1.md" || se0.Title != "Go Rewrite Kickoff" || se0.Date != "2026-11-20" || se0.Evidence != "direct" || se0.Takeaway != "Initial observation" || !se0.Exists {
		t.Errorf("SupportingEpisodes[0] = %+v", se0)
	}
	se1 := freshCard.SupportingEpisodes[1]
	if se1.Slug != "20261130_missing" || se1.Title != "20261130_missing" || se1.Date != "2026-11-30" || se1.Evidence != "secondary" || se1.Exists {
		t.Errorf("SupportingEpisodes[1] = %+v", se1)
	}
	se2 := freshCard.SupportingEpisodes[2]
	if se2.Slug != "20261125_sess2" || se2.Title != "Second Session" || se2.Date != "2026-11-25" || !se2.Exists {
		t.Errorf("SupportingEpisodes[2] = %+v", se2)
	}

	// Verify episode GeneratedAt derives from slug date when meta.Generated.At is absent.
	epCards, err := store.ListCards(root, "episodes", "", 0)
	if err != nil {
		t.Fatalf("ListCards episodes: %v", err)
	}
	for _, ep := range epCards {
		if ep.Slug == "20261120_sess1" {
			if ep.GeneratedAt != "2026-11-20T00:00:00Z" {
				t.Errorf("episode GeneratedAt = %q, want 2026-11-20T00:00:00Z", ep.GeneratedAt)
			}
			if ep.UpdatedAt != "2026-11-22T08:15:00Z" {
				t.Errorf("episode UpdatedAt = %q, want 2026-11-22T08:15:00Z", ep.UpdatedAt)
			}
		}
	}

	// Verify ReadCard mirrors timestamps and supporting episodes.
	detail, err := store.ReadCard(root, "insights/freshness.md")
	if err != nil {
		t.Fatalf("ReadCard freshness: %v", err)
	}
	if detail.GeneratedAt != "2026-11-20T03:00:00Z" || detail.UpdatedAt != "2026-12-05T14:30:00Z" {
		t.Errorf("ReadCard timestamps = (%q, %q)", detail.GeneratedAt, detail.UpdatedAt)
	}
	if len(detail.SupportingEpisodes) != 3 || !detail.SupportingEpisodes[0].Exists || detail.SupportingEpisodes[1].Exists || !detail.SupportingEpisodes[2].Exists {
		t.Errorf("ReadCard SupportingEpisodes = %+v", detail.SupportingEpisodes)
	}
}

func TestListDocsCacheInvalidationAndEpisodesLimit(t *testing.T) {
	root := t.TempDir()
	if err := store.EnsureBundle(root); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}
	epDir := filepath.Join(root, "episodes")
	for _, ep := range []struct {
		slug  string
		title string
	}{
		{"20261201_first", "First Episode"},
		{"20261202_second", "Second Episode"},
		{"20261203_third", "Third Episode"},
	} {
		if err := okf.WriteDoc(root, "episodes/"+ep.slug+".md", okf.CardMeta{
			Type:        "episode",
			Title:       ep.title,
			Description: "Desc " + ep.slug,
			Status:      "active",
			Territories: []string{"dreams"},
		}, "Body "+ep.slug); err != nil {
			t.Fatalf("write %s: %v", ep.slug, err)
		}
	}

	// First read populates cache; second read hits cache.
	docs1, err := store.ListDocs(epDir)
	if err != nil || len(docs1) != 3 {
		t.Fatalf("ListDocs #1 = (%d, %v), want 3", len(docs1), err)
	}
	docs2, err := store.ListDocs(epDir)
	if err != nil || len(docs2) != 3 {
		t.Fatalf("ListDocs #2 = (%d, %v), want 3", len(docs2), err)
	}

	// Update a file in place: cache must immediately return updated title.
	if err := okf.WriteDoc(root, "episodes/20261202_second.md", okf.CardMeta{
		Type:        "episode",
		Title:       "Second Episode Updated",
		Description: "Updated description with different length",
		Status:      "active",
		Territories: []string{"dreams"},
	}, "Updated body content"); err != nil {
		t.Fatalf("update episode: %v", err)
	}
	docs3, err := store.ListDocs(epDir)
	if err != nil || len(docs3) != 3 {
		t.Fatalf("ListDocs #3 = (%d, %v), want 3", len(docs3), err)
	}
	if docs3[1].Meta.Title != "Second Episode Updated" {
		t.Fatalf("cache served stale title %q, want %q", docs3[1].Meta.Title, "Second Episode Updated")
	}

	// Limit on episodes returns newest first.
	limited, err := store.ListCards(root, "episodes", "", 2)
	if err != nil || len(limited) != 2 {
		t.Fatalf("ListCards(episodes, limit=2) = (%d, %v), want 2", len(limited), err)
	}
	if limited[0].Slug != "20261203_third" || limited[1].Slug != "20261202_second" {
		t.Fatalf("unexpected episodes order: %+v", limited)
	}

	// Remove a file: cache must drop it immediately.
	if err := os.Remove(filepath.Join(epDir, "20261201_first.md")); err != nil {
		t.Fatalf("remove episode: %v", err)
	}
	docs4, err := store.ListDocs(epDir)
	if err != nil || len(docs4) != 2 {
		t.Fatalf("ListDocs #4 after remove = (%d, %v), want 2", len(docs4), err)
	}
}

func TestStoreSecurityBoundariesLifecycleAndRecall(t *testing.T) {
	root := t.TempDir()
	if err := store.EnsureBundle(root); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	// 1. MoveToGraveyard & ReviveFromGraveyard reject invalid slugs.
	for _, bad := range []string{"", ".", "a/b", `a\b`, "..", "bad\x00slug"} {
		if _, err := store.MoveToGraveyard(root, bad, "r", "2026-12-20T00:00:00Z"); err == nil {
			t.Errorf("MoveToGraveyard(%q) expected error", bad)
		}
		if _, err := store.ReviveFromGraveyard(root, bad, "2026-12-20T00:00:00Z", nil); err == nil {
			t.Errorf("ReviveFromGraveyard(%q) expected error", bad)
		}
	}
	if moved, err := store.MoveToGraveyard(root, "nonexistent", "r", "2026-12-20T00:00:00Z"); err != nil || moved {
		t.Errorf("MoveToGraveyard(nonexistent) = (%v, %v), want (false, nil)", moved, err)
	}

	// 2. DeleteCard & ReadCard reject invalid / traversal / non-.md / index.md / unsupported-layer paths.
	for _, bad := range []string{
		"",
		"insights/bad\x00.md",
		"../secret.md",
		`insights\a.md`,
		"/etc/passwd.md",
		"insights/noext",
		"insights/index.md",
		"insights/.md",
		"a/b/c.md",
		"promotions/card.md",
	} {
		if _, err := store.DeleteCard(root, bad, "2026-12-20T00:00:00Z"); err == nil {
			t.Errorf("DeleteCard(%q) expected error", bad)
		}
	}
	for _, bad := range []string{"", "bad\x00.md", "../a.md", `a\b.md`, "/a.md", "a/b/c.md", "a/./b.md", "insights/noext"} {
		if _, err := store.ReadCard(root, bad); err == nil {
			t.Errorf("ReadCard(%q) expected error", bad)
		}
	}
	if _, _, err := store.DeleteAllInLayer(root, "invalid-kind", "2026-12-20T00:00:00Z"); err == nil {
		t.Error("DeleteAllInLayer(invalid-kind) expected error")
	}

	// 3. Delete + Revive atlas and episode cards preserve original layer and strip prefixes.
	if err := okf.WriteDoc(root, "atlas/demo.md", okf.CardMeta{
		Type:        "territory",
		Title:       "Demo Atlas",
		Description: "Atlas guide for demo.",
		Status:      "active",
		ADRTitles:   []string{"A1", "A2", "A3", "A4", "A5", "A6", "A7"},
	}, "# Demo\n\nArchitecture."); err != nil {
		t.Fatalf("write atlas: %v", err)
	}
	if err := okf.WriteDoc(root, "atlas/oldrepo.md", okf.CardMeta{
		Type:        "territory",
		Title:       "Archived Repo",
		Description: "Retired.",
		Status:      "archived",
	}, "Archived."); err != nil {
		t.Fatalf("write archived atlas: %v", err)
	}
	if err := okf.WriteDoc(root, "episodes/20261201_ep1.md", okf.CardMeta{
		Type:        "episode",
		Title:       "Episode One",
		Description: "Found cache bug.",
		Status:      "active",
		Territories: []string{"demo"},
	}, "# Ep1\n\nCache invalidation notes."); err != nil {
		t.Fatalf("write ep1: %v", err)
	}
	if err := okf.WriteDoc(root, "insights/alpha.md", okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "Alpha Pattern",
		Description: "High score insight.",
		Status:      "active",
		Score:       110,
		Territories: []string{"demo", "oldrepo"},
		Sources:     []string{"../episodes/20261201_ep1.md"},
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: "20261201_ep1", Date: "2026-12-01", Evidence: "direct", Territory: "demo"},
			{Episode: "20261201_ep1", Date: "2026-12-01", Evidence: "direct", Territory: "oldrepo"},
		},
	}, "# Alpha\n\nCache invalidation details."); err != nil {
		t.Fatalf("write alpha: %v", err)
	}
	if err := okf.WriteDoc(root, "insights/ext.md", okf.CardMeta{
		Type:        "insight",
		Title:       "External Research",
		Description: "Use official protocol specs to replace fragile local workarounds.",
		WhenToRead:  "Updating protocol clients against newer specifications.",
		Status:      "active",
		Territories: []string{"demo"},
		ExternalSources: []okf.ExternalSource{
			{URL: "https://example.com/spec", Title: "Official Spec"},
		},
	}, "# External Research\n\nOfficial protocol specifications replace fragile local retry hacks with deterministic backoff and clear status codes.\n\n## Actionable Alternatives\n- Read the upstream retry-after header instead of guessing fixed sleep intervals.\n- Keep fallback caps in place for servers that omit standard retry headers.\n"); err != nil {
		t.Fatalf("write ext: %v", err)
	}
	if err := okf.WriteDoc(root, "insights/draft-low.md", okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "Low Draft",
		Description: "Below active threshold.",
		Status:      "active",
		Score:       20,
		Territories: []string{"demo"},
	}, "Draft."); err != nil {
		t.Fatalf("write low draft: %v", err)
	}

	// BuildManifest filters archived atlas, caps ADRs at 6, filters internal score < 50,
	// keeps external insights with default T2, and omits archived territories.
	manifest, err := store.RenderBundleViews(root, true)
	if err != nil {
		t.Fatalf("RenderBundleViews: %v", err)
	}
	if len(manifest.Atlas) != 1 || manifest.Atlas[0].Slug != "demo" || len(manifest.Atlas[0].ADRTitles) != 6 {
		t.Fatalf("manifest.Atlas = %+v, want 1 active atlas with 6 ADRs", manifest.Atlas)
	}
	if len(manifest.Insights) != 2 || manifest.Insights[0].Slug != "alpha" || manifest.Insights[1].Slug != "ext" {
		t.Fatalf("manifest.Insights = %+v, want [alpha, ext]", manifest.Insights)
	}
	if manifest.Insights[1].Origin != "external" || manifest.Insights[1].ProofTier != "T2" {
		t.Errorf("external insight defaults = (%q, %q), want (external, T2)", manifest.Insights[1].Origin, manifest.Insights[1].ProofTier)
	}
	for _, terr := range manifest.Insights[0].Territories {
		if terr == "oldrepo" {
			t.Errorf("archived territory oldrepo leaked into manifest.Insights[0].Territories")
		}
	}

	// Recall: showAll, territory (existing + missing atlas), keyword query, empty query, zero hits.
	allRes, err := store.Recall(root, "", "", true)
	if err != nil || allRes.Mode != "all" || allRes.Hits == 0 || !strings.Contains(allRes.Text, "Demo Atlas") {
		t.Errorf("Recall(showAll) = (%+v, %v)", allRes, err)
	}
	terrRes, err := store.Recall(root, "", "demo", false)
	if err != nil || terrRes.Mode != "territory" || !strings.Contains(terrRes.Text, "Alpha Pattern") || !strings.Contains(terrRes.Text, "Episode One") {
		t.Errorf("Recall(territory=demo) = (%+v, %v)", terrRes, err)
	}
	missTerr, err := store.Recall(root, "", "unknown-repo", false)
	if err != nil || !strings.Contains(missTerr.Text, "No spatial map yet") {
		t.Errorf("Recall(territory=unknown) = (%+v, %v)", missTerr, err)
	}
	qRes, err := store.Recall(root, "cache invalidation", "", false)
	if err != nil || qRes.Mode != "query" || qRes.Hits < 2 || !strings.Contains(qRes.Text, "Alpha Pattern") {
		t.Errorf("Recall(query) = (%+v, %v)", qRes, err)
	}
	zeroRes, err := store.Recall(root, "zzzz_no_match_token", "", false)
	if err != nil || zeroRes.Hits != 0 || !strings.Contains(zeroRes.Text, "No matches found") {
		t.Errorf("Recall(zero hits) = (%+v, %v)", zeroRes, err)
	}
	emptyRes, err := store.Recall(root, "   ", "", false)
	if err != nil || emptyRes.Mode != "empty" {
		t.Errorf("Recall(empty) = (%+v, %v)", emptyRes, err)
	}

	// Trace: invalid targets, missing target, insight with external sources + grounding episode,
	// and raw transcript containment rejection.
	for _, bad := range []string{"", ".", "a/b", `a\b`, "..", "bad\x00id"} {
		if _, err := store.Trace(root, bad, false); err == nil {
			t.Errorf("Trace(%q) expected error", bad)
		}
	}
	if _, err := store.Trace(root, "does-not-exist", false); err == nil {
		t.Error("Trace(missing) expected error")
	}
	extTrace, err := store.Trace(root, "ext", false)
	if err != nil || !strings.Contains(extTrace, "https://example.com/spec") || !strings.Contains(extTrace, "[T2]") {
		t.Errorf("Trace(ext) = (%q, %v)", extTrace, err)
	}
	brainDir := t.TempDir()
	outsideTranscript := filepath.Join(t.TempDir(), "escape.jsonl")
	if err := os.WriteFile(outsideTranscript, []byte("{\"type\":\"USER_INPUT\",\"content\":\"secret\"}\n"), 0o600); err != nil {
		t.Fatalf("write outside transcript: %v", err)
	}
	if err := okf.WriteDoc(root, "episodes/20261202_esc.md", okf.CardMeta{
		Type:        "episode",
		Title:       "Escape Episode",
		Description: "Points outside brainDir.",
		Status:      "active",
		EpisodeSources: []okf.EpisodeSource{
			{ID: "s-esc", Steps: "0..1", Transcript: outsideTranscript},
		},
	}, "Body."); err != nil {
		t.Fatalf("write escape episode: %v", err)
	}
	rawTrace, err := store.Trace(root, "20261202_esc", true, brainDir)
	if err != nil || !strings.Contains(rawTrace, "refused uncontained transcript path") {
		t.Errorf("Trace(uncontained raw) = (%q, %v)", rawTrace, err)
	}

	// ValidateBundle catches missing root, non-dir root, bad frontmatter, broken relative link, and bad URL.
	if errs, err := store.ValidateBundle(filepath.Join(t.TempDir(), "missing"), false); err != nil || len(errs) == 0 {
		t.Errorf("ValidateBundle(missing) = (%v, %v)", errs, err)
	}
	notDir := filepath.Join(t.TempDir(), "file")
	_ = os.WriteFile(notDir, []byte("x"), 0o600)
	if errs, err := store.ValidateBundle(notDir, false); err != nil || len(errs) == 0 {
		t.Errorf("ValidateBundle(notDir) = (%v, %v)", errs, err)
	}
	if err := okf.WriteDoc(root, "insights/broken.md", okf.CardMeta{
		Type:        "insight",
		Title:       "Broken",
		Description: "Has broken link and bad URL.",
		Status:      "active",
		ExternalSources: []okf.ExternalSource{
			{URL: "javascript:alert(1)", Title: "Bad"},
		},
	}, "See [missing](../episodes/nope.md)."); err != nil {
		t.Fatalf("write broken: %v", err)
	}
	vErrs, err := store.ValidateBundle(root, true, brainDir)
	if err != nil || len(vErrs) < 2 {
		t.Errorf("ValidateBundle expected broken link + bad URL + uncontained transcript errors, got (%v, %v)", vErrs, err)
	}

	// Delete atlas card -> graveyard/atlas--demo.md -> Revive restores atlas/demo.md.
	perm, err := store.DeleteCard(root, "atlas/demo.md", "2026-12-20T00:00:00Z")
	if err != nil || perm {
		t.Fatalf("DeleteCard(atlas/demo.md) = (%v, %v), want (false, nil)", perm, err)
	}
	revPath, err := store.ReviveFromGraveyard(root, "atlas--demo", "2026-12-21T00:00:00Z", nil)
	if err != nil || !strings.HasSuffix(revPath, filepath.Join("atlas", "demo.md")) {
		t.Fatalf("ReviveFromGraveyard(atlas--demo) = (%q, %v)", revPath, err)
	}
	// Delete + permanently delete from graveyard.
	if _, err := store.DeleteCard(root, "insights/broken.md", "2026-12-20T00:00:00Z"); err != nil {
		t.Fatalf("DeleteCard(insights/broken.md): %v", err)
	}
	perm2, err := store.DeleteCard(root, "graveyard/broken.md", "2026-12-20T00:00:00Z")
	if err != nil || !perm2 {
		t.Fatalf("DeleteCard(graveyard/broken.md) = (%v, %v), want (true, nil)", perm2, err)
	}
}

func TestBuildManifestIncludesEpisodesAndUpdatedAt(t *testing.T) {
	root, _ := seedTestBundle(t)

	manifest, err := store.BuildManifest(root)
	if err != nil {
		t.Fatalf("BuildManifest: %v", err)
	}
	if manifest.UpdatedAt == "" {
		t.Fatal("manifest.UpdatedAt is empty")
	}
	if len(manifest.Atlas) == 0 || manifest.Atlas[0].UpdatedAt == "" {
		t.Fatalf("expected atlas entry with UpdatedAt, got %+v", manifest.Atlas)
	}
	if len(manifest.Episodes) == 0 {
		t.Fatalf("expected manifest.Episodes to include seeded episodes, got empty")
	}
	ep := manifest.Episodes[0]
	if ep.Path == "" || ep.UpdatedAt == "" || len(ep.Territories) == 0 {
		t.Fatalf("unexpected manifest episode entry: %+v", ep)
	}
	if len(manifest.Insights) == 0 || manifest.Insights[0].UpdatedAt == "" {
		t.Fatalf("expected insight entry with UpdatedAt, got %+v", manifest.Insights)
	}
}

func TestSymbolOnlyTerritoryRecallAndManifest(t *testing.T) {
	root, _ := seedTestBundle(t)

	if err := okf.WriteDoc(root, "insights/symbol-terr.md", okf.CardMeta{
		Type:        "insight",
		Origin:      "internal",
		Title:       "Symbol Territory Card",
		Description: "Has symbol-only territory metadata.",
		Status:      "active",
		Score:       70,
		Territories: []string{"---", "   "},
		EvidenceEvents: []okf.EvidenceEvent{
			{Episode: "20261201_sess1_s0-10", Date: "2026-12-01", Evidence: "direct", Territory: "---"},
		},
	}, "# Symbol Territory Card\n"); err != nil {
		t.Fatalf("write symbol insight: %v", err)
	}

	res, err := store.Recall(root, "", "---", false)
	if err != nil {
		t.Fatalf("Recall(---): %v", err)
	}
	if res.Mode != "empty" || res.Hits != 0 || res.Territory != "" {
		t.Fatalf("Recall(---) = %+v, want empty mode with 0 hits", res)
	}

	manifest, err := store.BuildManifest(root)
	if err != nil {
		t.Fatalf("BuildManifest: %v", err)
	}
	foundSymbolCard := false
	for _, ins := range manifest.Insights {
		if ins.Slug == "symbol-terr" {
			foundSymbolCard = true
			if len(ins.Territories) != 0 {
				t.Fatalf("expected symbol-terr territories to be empty, got %+v", ins.Territories)
			}
		}
		for _, terr := range ins.Territories {
			if terr == "" {
				t.Fatalf("BuildManifest emitted empty territory on %s: %+v", ins.Slug, ins.Territories)
			}
		}
	}
	if !foundSymbolCard {
		t.Fatalf("expected symbol-terr insight in manifest.Insights, got %+v", manifest.Insights)
	}

	// ReviveFromGraveyard skips symbol-only territories, canonicalises aliases, and defaults to "general".
	for _, tc := range []struct {
		slug     string
		terrs    []string
		wantTerr string
	}{
		{"revive-alias", []string{"---", "dream"}, "dreams"},
		{"revive-general", []string{"---", "   "}, "general"},
	} {
		if err := okf.WriteDoc(root, "graveyard/"+tc.slug+".md", okf.CardMeta{
			Type:        "insight",
			Origin:      "internal",
			Title:       tc.slug,
			Status:      "graveyard",
			Territories: tc.terrs,
		}, "# "+tc.slug+"\n"); err != nil {
			t.Fatalf("write graveyard/%s: %v", tc.slug, err)
		}
		dst, err := store.ReviveFromGraveyard(root, tc.slug, "2026-12-20T00:00:00Z", nil)
		if err != nil {
			t.Fatalf("ReviveFromGraveyard(%s): %v", tc.slug, err)
		}
		meta, _, err := okf.ReadDoc(dst)
		if err != nil {
			t.Fatalf("ReadDoc(%s): %v", dst, err)
		}
		if len(meta.EvidenceEvents) == 0 || meta.EvidenceEvents[len(meta.EvidenceEvents)-1].Territory != tc.wantTerr {
			t.Fatalf("ReviveFromGraveyard(%s) events = %+v, want last territory %q", tc.slug, meta.EvidenceEvents, tc.wantTerr)
		}
	}
}

func TestBuildManifestAndValidateRejectLinkDumpsAndGenericTerritories(t *testing.T) {
	root := t.TempDir()
	if err := store.EnsureBundle(root); err != nil {
		t.Fatal(err)
	}

	// Generic subfolder atlas card must be excluded from manifest and flagged by ValidateBundle.
	if err := okf.WriteDoc(root, "atlas/internal.md", okf.CardMeta{
		Type:        "territory",
		Title:       "Internal",
		Description: "Generic subfolder collision.",
		WhenToRead:  "Editing internal packages.",
		Status:      "active",
	}, "# Internal\n\nGeneric subfolder guide.\n"); err != nil {
		t.Fatal(err)
	}

	// Shallow web-search link dump must be excluded from manifest and flagged by ValidateBundle.
	if err := okf.WriteDoc(root, "insights/shallow-links.md", okf.CardMeta{
		Type:        "insight",
		Origin:      "external",
		Title:       "Shallow Links",
		Description: "Just links.",
		WhenToRead:  "Reading links.",
		Status:      "active",
		Territories: []string{"dreams"},
		ExternalSources: []okf.ExternalSource{
			{URL: "https://example.com/a", Title: "A", Tier: "T1"},
		},
	}, "# Shallow Links\n\n## Alternatives\n- Check A.\n\n## External Sources\n- `[T1]` [A](https://example.com/a)\n- `[T1]` [B](https://example.com/b)\n"); err != nil {
		t.Fatal(err)
	}

	manifest, err := store.BuildManifest(root)
	if err != nil {
		t.Fatalf("BuildManifest: %v", err)
	}
	if len(manifest.Atlas) != 0 {
		t.Errorf("expected generic subfolder atlas to be excluded, got %+v", manifest.Atlas)
	}
	if len(manifest.Insights) != 0 {
		t.Errorf("expected shallow link dump to be excluded, got %+v", manifest.Insights)
	}

	errs, err := store.ValidateBundle(root, false)
	if err != nil {
		t.Fatalf("ValidateBundle: %v", err)
	}
	joined := strings.Join(errs, "\n")
	if !strings.Contains(joined, "generic subfolder") || !strings.Contains(joined, "quality gate") {
		t.Fatalf("expected generic subfolder and quality gate errors, got:\n%s", joined)
	}
}
