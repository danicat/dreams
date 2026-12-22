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

package telemetry_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/store"
	"github.com/danicat/dreams/internal/telemetry"
)

func writeJSONL(t *testing.T, path string, items []map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var lines []string
	for _, it := range items {
		b, err := json.Marshal(it)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		lines = append(lines, string(b))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write jsonl: %v", err)
	}
}

func isolateTelemetryEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DREAM_DISABLE_TELEMETRY", "")
}

func TestHarvestSummarizeAndFormat(t *testing.T) {
	isolateTelemetryEnv(t)
	base := t.TempDir()
	root := filepath.Join(base, "dreams")
	brain := filepath.Join(base, "brain")
	if err := store.EnsureBundle(root); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	// Seed an active external insight and internal insight card.
	discPath := filepath.Join(root, "insights", "os-root.md")
	if err := okf.WriteDoc(root, "insights/os-root.md", okf.CardMeta{
		Type: "insight", Origin: "external", Title: "os.Root", Description: "Jailed FS.", Status: "active", WhenToRead: "Reading paths.",
	}, "# os.Root"); err != nil {
		t.Fatalf("write external insight: %v", err)
	}
	schemaPath := filepath.Join(root, "insights", "unpulled.md")
	if err := okf.WriteDoc(root, "insights/unpulled.md", okf.CardMeta{
		Type: "insight", Origin: "internal", Title: "Unpulled", Description: "Never read.", Status: "active", WhenToRead: "Testing.",
	}, "# Unpulled"); err != nil {
		t.Fatalf("write internal insight: %v", err)
	}

	// Hold .dream.lock in the background to prove Harvest uses .telemetry.lock and never blocks on .dream.lock.
	unlockDream, err := fsutil.Lock(filepath.Join(root, ".dream.lock"))
	if err != nil {
		t.Fatalf("lock .dream.lock: %v", err)
	}
	defer func() { _ = unlockDream() }()

	// Session 1: root human session with SessionStart backfill + discovery read.
	s1 := filepath.Join(brain, "sess-root", ".system_generated", "logs", "transcript.jsonl")
	writeJSONL(t, s1, []map[string]any{
		{
			"step_index": 0,
			"source":     "USER_EXPLICIT",
			"type":       "USER_INPUT",
			"created_at": "2026-12-01T10:00:00Z",
			"content":    "SessionStart hook from " + root + ": offered insights/os-root.md and insights/unpulled.md",
		},
		{
			"step_index": 1,
			"source":     "MODEL",
			"type":       "PLANNER_RESPONSE",
			"created_at": "2026-12-01T10:01:00Z",
			"tool_calls": []map[string]any{
				{"name": "read_file", "args": map[string]any{"Path": discPath}},
			},
		},
	})

	// Session 2: Dream Engine session that must be skipped and stamped with sentinel -2.
	s2 := filepath.Join(brain, "sess-dream", ".system_generated", "logs", "transcript.jsonl")
	writeJSONL(t, s2, []map[string]any{
		{
			"step_index": 0,
			"source":     "USER_EXPLICIT",
			"type":       "USER_INPUT",
			"created_at": "2026-12-01T11:00:00Z",
			"content":    "[DREAM_ENGINE_SESSION] consolidate",
		},
		{
			"step_index": 1,
			"source":     "MODEL",
			"type":       "PLANNER_RESPONSE",
			"tool_calls": []map[string]any{
				{"name": "read_file", "args": map[string]any{"Path": schemaPath}},
			},
		},
	})

	n, err := telemetry.Harvest(root, brain)
	if err != nil {
		t.Fatalf("Harvest: %v", err)
	}
	if n != 2 {
		t.Fatalf("Harvest count = %d, want 2 (1 inject backfill + 1 discovery read)", n)
	}

	// Verify DreamEngine sentinel -2 persisted in .telemetry_state.json.
	stateRaw, err := os.ReadFile(filepath.Join(root, telemetry.StateFile))
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var st struct {
		Watermarks map[string]int `json:"watermarks"`
	}
	if err := json.Unmarshal(stateRaw, &st); err != nil {
		t.Fatalf("unmarshal state: %v", err)
	}
	if st.Watermarks["sess-dream"] != telemetry.DreamEngineSentinel {
		t.Errorf("sess-dream watermark = %d, want %d", st.Watermarks["sess-dream"], telemetry.DreamEngineSentinel)
	}

	// Second harvest is idempotent (0 new events).
	n2, err := telemetry.Harvest(root, brain)
	if err != nil || n2 != 0 {
		t.Fatalf("second Harvest = (%d, %v), want (0, nil)", n2, err)
	}

	// Append an extra inject for insights/unpulled.md + a zero-hit recall + a trace.
	if err := telemetry.Append(root, telemetry.Event{
		Event:           "inject",
		SessionID:       "sess-2",
		InsightsOffered: []string{"insights/unpulled.md"},
	}); err != nil {
		t.Fatalf("Append inject: %v", err)
	}
	if err := telemetry.Append(root, telemetry.Event{
		Event: "recall",
		Mode:  "query",
		Query: "missing-term",
		Hits:  0,
	}); err != nil {
		t.Fatalf("Append recall: %v", err)
	}

	sum, err := telemetry.Summarize(root, 0)
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if sum.Reads.Total != 1 || sum.Impressions.Total != 2 {
		t.Errorf("unexpected summary totals: reads=%+v imps=%+v", sum.Reads, sum.Impressions)
	}
	if len(sum.UnpulledCards) != 1 || sum.UnpulledCards[0].Card != "insights/unpulled.md" {
		t.Errorf("UnpulledCards = %+v, want insights/unpulled.md", sum.UnpulledCards)
	}
	if len(sum.Recall.ZeroHitQueries) != 1 || sum.Recall.ZeroHitQueries[0].Name != "missing-term" {
		t.Errorf("ZeroHitQueries = %+v", sum.Recall.ZeroHitQueries)
	}

	report := telemetry.FormatReport(sum)
	if !strings.Contains(report, "insights/os-root.md") || !strings.Contains(report, "missing-term") {
		t.Errorf("FormatReport missing expected content:\n%s", report)
	}
}

func TestHarvestDoesNotAdvanceWatermarksOnAppendFailure(t *testing.T) {
	isolateTelemetryEnv(t)
	base := t.TempDir()
	root := filepath.Join(base, "dreams")
	brain := filepath.Join(base, "brain")
	if err := store.EnsureBundle(root); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	cardPath := filepath.Join(root, "atlas", "dreams.md")
	if err := okf.WriteDoc(root, "atlas/dreams.md", okf.CardMeta{Type: "territory", Title: "Dreams", Description: "d", Status: "active"}, "# D"); err != nil {
		t.Fatalf("write card: %v", err)
	}

	s1 := filepath.Join(brain, "sess-1", ".system_generated", "logs", "transcript.jsonl")
	writeJSONL(t, s1, []map[string]any{
		{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "content": "hi"},
		{
			"step_index": 1,
			"source":     "MODEL",
			"type":       "PLANNER_RESPONSE",
			"tool_calls": []map[string]any{{"name": "read_file", "args": map[string]any{"Path": cardPath}}},
		},
	})

	// Force AppendJSONL to fail by making telemetry.jsonl a directory.
	if err := os.MkdirAll(filepath.Join(root, telemetry.TelemetryFile), 0o700); err != nil {
		t.Fatalf("mkdir telemetry.jsonl: %v", err)
	}

	if _, err := telemetry.Harvest(root, brain); err == nil {
		t.Fatal("expected Harvest to fail when telemetry.jsonl is a directory")
	}
	if _, err := os.Stat(filepath.Join(root, telemetry.StateFile)); !os.IsNotExist(err) {
		t.Fatal("watermarks state file must NOT be written when append fails")
	}
}

func TestSummarizeDeduplicatesPerSessionAndScopesToActiveLayers(t *testing.T) {
	isolateTelemetryEnv(t)
	root := filepath.Join(t.TempDir(), "dreams")
	if err := store.EnsureBundle(root); err != nil {
		t.Fatalf("EnsureBundle: %v", err)
	}

	// Same card read 3 times in sess-1 -> must count as 1 unique pull.
	for step := 1; step <= 3; step++ {
		if err := telemetry.Append(root, telemetry.Event{
			Event:     "read",
			SessionID: "sess-1",
			Step:      step,
			Actor:     "root",
			Layer:     "insights",
			Target:    "insights/atomic.md",
		}); err != nil {
			t.Fatalf("append duplicate read: %v", err)
		}
	}
	// Non-active layers (episodes, graveyard, index, promotions, legacy) must be excluded from headline reads.
	for _, ev := range []telemetry.Event{
		{Event: "read", SessionID: "sess-1", Step: 4, Actor: "root", Layer: "episodes", Target: "episodes/20261201_s1.md"},
		{Event: "read", SessionID: "sess-1", Step: 5, Actor: "root", Layer: "graveyard", Target: "graveyard/old.md"},
		{Event: "read", SessionID: "sess-1", Step: 6, Actor: "root", Layer: "index", Target: "index.md"},
		{Event: "read", SessionID: "sess-1", Step: 7, Actor: "subagent", Layer: "promotions", Target: "promotions/p1.md"},
		{Event: "read", SessionID: "sess-1", Step: 8, Actor: "subagent", Layer: "legacy", Target: "notes.md"},
	} {
		if err := telemetry.Append(root, ev); err != nil {
			t.Fatalf("append excluded read: %v", err)
		}
	}
	// Distinct session reading the same schema counts as a second unique pull.
	if err := telemetry.Append(root, telemetry.Event{
		Event:     "read",
		SessionID: "sess-2",
		Step:      1,
		Actor:     "subagent",
		Layer:     "insights",
		Target:    "insights/atomic.md",
	}); err != nil {
		t.Fatalf("append sess-2 read: %v", err)
	}

	sum, err := telemetry.Summarize(root, 0)
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if sum.Reads.Total != 2 || sum.Reads.Root != 1 || sum.Reads.Subagent != 1 {
		t.Fatalf("reads = %+v, want total=2 root=1 subagent=1", sum.Reads)
	}
	if len(sum.Cards) != 1 || sum.Cards[0].Card != "insights/atomic.md" || sum.Cards[0].Reads != 2 {
		t.Fatalf("cards = %+v, want single insights/atomic.md with reads=2", sum.Cards)
	}
}
