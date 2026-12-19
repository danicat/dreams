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

package transcript

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/danicat/dreams/internal/fsutil"
)

func writeJSONL(t *testing.T, path string, items []any, trailingRaw ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	var sb strings.Builder
	for _, item := range items {
		b, err := json.Marshal(item)
		if err != nil {
			t.Fatalf("marshal item: %v", err)
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	for _, raw := range trailingRaw {
		sb.WriteString(raw)
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func makeTranscriptPath(brainDir, sessionID string) string {
	return filepath.Join(brainDir, sessionID, ".system_generated", "logs", "transcript_full.jsonl")
}

func TestScanLargeLineMalformedTrailingAndMissingStepIndex(t *testing.T) {
	dir := t.TempDir()
	tf := filepath.Join(dir, "transcript_full.jsonl")

	// 1.5MB line to verify we exceed bufio.Scanner's default 64KB token limit cleanly.
	hugePayload := strings.Repeat("x", 1500*1024)

	writeJSONL(t, tf, []any{
		map[string]any{"step_index": 0, "type": "USER_INPUT", "content": "start"},
		map[string]any{"step_index": nil, "type": "PLANNER_RESPONSE", "content": hugePayload},
		map[string]any{"type": "USER_INPUT", "content": "no step_index field"},
		[]string{"not", "an", "object"},
		map[string]any{"step_index": 5, "type": "PLANNER_RESPONSE", "content": "step five"},
	}, `{"step_index": 6, "type": "USER_INPUT", "content": "partial mid-write`)

	var seen []Step
	maxStep, err := Scan(tf, -1, VisitorFunc(func(s Step) bool {
		seen = append(seen, s)
		return true
	}))
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}
	if maxStep != 5 {
		t.Fatalf("maxStep = %d, want 5", maxStep)
	}
	if len(seen) != 4 {
		t.Fatalf("len(seen) = %d, want 4", len(seen))
	}
	if seen[0].StepIndex != 0 || seen[1].StepIndex != 1 || seen[2].StepIndex != 2 || seen[3].StepIndex != 5 {
		t.Fatalf("unexpected step indices: %d, %d, %d, %d",
			seen[0].StepIndex, seen[1].StepIndex, seen[2].StepIndex, seen[3].StepIndex)
	}
	if len(seen[1].Content) != len(hugePayload) {
		t.Fatalf("huge line len = %d, want %d", len(seen[1].Content), len(hugePayload))
	}

	// Verify afterStep filtering and early stop.
	var filtered []int
	maxAfter, err := Scan(tf, 1, VisitorFunc(func(s Step) bool {
		filtered = append(filtered, s.StepIndex)
		return false // stop after first matching step
	}))
	if err != nil {
		t.Fatalf("Scan(afterStep=1) failed: %v", err)
	}
	if len(filtered) != 1 || filtered[0] != 2 {
		t.Fatalf("filtered = %v, want [2]", filtered)
	}
	if maxAfter != 2 {
		t.Fatalf("maxAfter = %d, want 2", maxAfter)
	}
}

func TestClassifySession(t *testing.T) {
	dir := t.TempDir()

	rootPath := filepath.Join(dir, "root.jsonl")
	writeJSONL(t, rootPath, []any{
		map[string]any{"type": "SYSTEM_MESSAGE", "content": "boot"},
		map[string]any{"type": "CHECKPOINT", "content": "cp"},
		map[string]any{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "content": "Build Dreams in Go"},
	})

	subPath := filepath.Join(dir, "sub.jsonl")
	writeJSONL(t, subPath, []any{
		map[string]any{"step_index": 0, "source": "SYSTEM", "type": "USER_INPUT", "content": "Subagent task"},
	})

	dreamPath := filepath.Join(dir, "dream.jsonl")
	writeJSONL(t, dreamPath, []any{
		map[string]any{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "content": "[DREAM_ENGINE_SESSION] Run nightly reduce"},
	})

	unknownPath := filepath.Join(dir, "unknown.jsonl")
	writeJSONL(t, unknownPath, []any{
		map[string]any{"type": "CHECKPOINT"},
		map[string]any{"type": "CHECKPOINT"},
		map[string]any{"type": "CHECKPOINT"},
		map[string]any{"type": "CHECKPOINT"},
		map[string]any{"type": "CHECKPOINT"},
		map[string]any{"source": "USER_EXPLICIT", "type": "USER_INPUT", "content": "too late"},
	})

	corruptPath := filepath.Join(dir, "corrupt.jsonl")
	if err := os.WriteFile(corruptPath, []byte("{bad json\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		path string
		want SessionKind
	}{
		{"root_after_system_and_checkpoint", rootPath, RootHuman},
		{"subagent", subPath, Subagent},
		{"dream_engine", dreamPath, DreamEngine},
		{"five_checkpoints_unknown", unknownPath, Unknown},
		{"corrupt_unknown", corruptPath, Unknown},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ClassifySession(tc.path)
			if err != nil {
				t.Fatalf("ClassifySession(%s) error: %v", tc.path, err)
			}
			if got != tc.want {
				t.Fatalf("ClassifySession(%s) = %v (%s), want %v (%s)", tc.path, got, got, tc.want, tc.want)
			}
		})
	}

	if _, err := ClassifySession(filepath.Join(dir, "missing.jsonl")); err == nil {
		t.Fatalf("expected error for missing file")
	}
}

func TestDiscoverRootTranscripts(t *testing.T) {
	brain := t.TempDir()

	s1 := makeTranscriptPath(brain, "sess-b")
	s2 := makeTranscriptPath(brain, "sess-a")
	sub := makeTranscriptPath(brain, "sess-sub")
	dream := makeTranscriptPath(brain, "sess-dream")

	writeJSONL(t, s1, []any{
		map[string]any{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "content": "Session B"},
	})
	writeJSONL(t, s2, []any{
		map[string]any{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "content": "Session A"},
	})
	writeJSONL(t, sub, []any{
		map[string]any{"step_index": 0, "source": "SYSTEM", "type": "USER_INPUT", "content": "Subagent"},
	})
	writeJSONL(t, dream, []any{
		map[string]any{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "content": "[DREAM_ENGINE_SESSION]"},
	})

	found, err := DiscoverRootTranscripts(brain, map[string]bool{"sess-b": true}, nil)
	if err != nil {
		t.Fatalf("DiscoverRootTranscripts error: %v", err)
	}
	if len(found) != 1 || found[0] != s2 {
		t.Fatalf("found = %v, want [%s]", found, s2)
	}

	// Explicit session list succeeds for valid root sessions.
	explicit, err := DiscoverRootTranscripts(brain, nil, []string{"sess-b", "sess-a"})
	if err != nil {
		t.Fatalf("explicit DiscoverRootTranscripts error: %v", err)
	}
	if len(explicit) != 2 || explicit[0] != s1 || explicit[1] != s2 {
		t.Fatalf("explicit = %v, want [%s %s]", explicit, s1, s2)
	}

	// Explicit non-root session must fail fast.
	if _, err := DiscoverRootTranscripts(brain, nil, []string{"sess-sub"}); err == nil {
		t.Fatalf("expected error when explicit session is a subagent")
	}
	if _, err := DiscoverRootTranscripts(brain, nil, []string{"sess-missing"}); err == nil {
		t.Fatalf("expected error when explicit session is missing")
	}
	if _, err := DiscoverRootTranscripts(filepath.Join(brain, "nope"), nil, nil); err == nil {
		t.Fatalf("expected error for missing brainDir")
	}
}

func TestExtractDeltaRichNarrativeAndFeatures(t *testing.T) {
	brain := t.TempDir()
	tf := makeTranscriptPath(brain, "sess-rich")

	longUserPrompt := strings.Repeat("Investigate the Dreams Go rewrite architecture in /Users/dev/projects/dreams. ", 8) +
		"<ADDITIONAL_METADATA>secret_meta</ADDITIONAL_METADATA><USER_REQUEST>Check /Users/dev/.gemini/config/plugins/dreams-go and /skills/godoctor/SKILL.md and /skills/kungfu/SKILL.md</USER_REQUEST>"

	steps := []any{
		map[string]any{
			"step_index": 0,
			"source":     "USER_EXPLICIT",
			"type":       "USER_INPUT",
			"created_at": "2026-11-01T10:00:00Z",
			"content":    longUserPrompt,
		},
		map[string]any{
			"step_index": 1,
			"type":       "PLANNER_RESPONSE",
			"created_at": "2026-11-01T10:00:10Z",
			"content":    "Spawning helper and swarm worker. Token: AIzaSyDummySecretKeyValue1234567890",
			"tool_calls": []any{
				map[string]any{
					"name": "invoke_subagent",
					"args": map[string]any{"Role": "auditor", "Model": "gemini-3.8-flash", "Prompt": "Audit pipeline"},
				},
				map[string]any{
					"name": "swarm",
					"args": map[string]any{"action": "add", "name": "go-transcript", "brief": "Implement scanner"},
				},
			},
		},
		map[string]any{
			"step_index": 2,
			"type":       "GENERIC",
			"status":     "DONE",
			"created_at": "2026-11-01T10:00:12Z",
			"content":    "Created At: 2026-11-01T10:00:11Z\nCompleted At: 2026-11-01T10:00:12Z\nsubagent started",
		},
		map[string]any{
			"step_index": 3,
			"type":       "GENERIC",
			"status":     "DONE",
			"created_at": "2026-11-01T10:00:13Z",
			"content":    "worker added",
		},
		// Heartbeat polling turns (should fold into 1 line).
		map[string]any{
			"step_index": 4,
			"type":       "PLANNER_RESPONSE",
			"created_at": "2026-11-01T10:00:20Z",
			"content":    "Continuing to wait for completion...",
		},
		map[string]any{
			"step_index": 5,
			"type":       "PLANNER_RESPONSE",
			"created_at": "2026-11-01T10:00:30Z",
			"content":    "Continuing to wait for completion...",
		},
		map[string]any{
			"step_index": 6,
			"type":       "PLANNER_RESPONSE",
			"created_at": "2026-11-01T10:00:40Z",
			"content":    "Continuing to wait for completion...",
		},
		// Subagent return + ignored /task- sender.
		map[string]any{
			"step_index": 7,
			"type":       "SYSTEM_MESSAGE",
			"created_at": "2026-11-01T10:00:45Z",
			"content":    "[Message] timestamp=2026-11-01T10:00:45Z sender=sub/task-123 priority=NORMAL content=ignored task noise</SYSTEM_MESSAGE>",
		},
		map[string]any{
			"step_index": 8,
			"type":       "SYSTEM_MESSAGE",
			"created_at": "2026-11-01T10:00:50Z",
			"content":    "[Message] timestamp=2026-11-01T10:00:50Z sender=auditor123456 priority=HIGH content=Found 3 bottlenecks.</SYSTEM_MESSAGE>",
		},
		// Tool failure, edit, skill load, ask_question.
		map[string]any{
			"step_index": 9,
			"type":       "PLANNER_RESPONSE",
			"created_at": "2026-11-01T10:01:00Z",
			"content":    "Running tests and editing file.",
			"tool_calls": []any{
				map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": "go test ./..."}},
				map[string]any{"name": "edit_file", "args": map[string]any{"Path": "/Users/dev/projects/dreams/main.go", "Target": "old1\nold2", "Replacement": "new1\nnew2\nnew3"}},
				map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": "kungfu load godoctor"}},
				map[string]any{"name": "ask_question", "args": map[string]any{"question": "Proceed?"}},
			},
		},
		map[string]any{
			"step_index": 10,
			"type":       "GENERIC",
			"status":     "DONE",
			"created_at": "2026-11-01T10:01:05Z",
			"content":    "Created At: 2026-11-01T10:01:01Z\nCompleted At: 2026-11-01T10:01:05Z\nFAIL: TestScanner\nCommand exited with code 1.\n",
		},
		map[string]any{
			"step_index": 11,
			"type":       "GENERIC",
			"status":     "DONE",
			"created_at": "2026-11-01T10:01:06Z",
			"content":    "edited",
		},
		map[string]any{
			"step_index": 12,
			"type":       "GENERIC",
			"status":     "DONE",
			"created_at": "2026-11-01T10:01:07Z",
			"content":    "loaded",
		},
		map[string]any{
			"step_index": 13,
			"type":       "GENERIC",
			"status":     "DONE",
			"created_at": "2026-11-01T10:01:08Z",
			"content":    "Yes, ship it!",
		},
		map[string]any{
			"step_index": 14,
			"type":       "CHECKPOINT",
			"created_at": "2026-11-01T10:01:10Z",
		},
		map[string]any{
			"step_index": 15,
			"type":       "ERROR_MESSAGE",
			"created_at": "2026-11-01T10:01:15Z",
			"error":      "rate limit exceeded with Bearer secret_token_abc123",
		},
	}
	writeJSONL(t, tf, steps)

	delta, err := ExtractDelta(tf, -1, "", true)
	if err != nil {
		t.Fatalf("ExtractDelta error: %v", err)
	}
	if !delta.IsQualifying() {
		t.Fatalf("expected qualifying delta, skipped=%q", delta.SkippedReason)
	}
	if delta.SessionID != "sess-rich" {
		t.Fatalf("SessionID = %q, want sess-rich", delta.SessionID)
	}
	if delta.StepFrom != 0 || delta.StepTo != 15 || delta.MaxStepSeen != 15 {
		t.Fatalf("step bounds = %d..%d (max=%d), want 0..15 (max=15)", delta.StepFrom, delta.StepTo, delta.MaxStepSeen)
	}

	mustContain := []string{
		"SPAWN_SUBAGENT role=\"auditor\" model=\"gemini-3.8-flash\"",
		"Audit pipeline",
		"SPAWN_SWARM_WORKER name=\"go-transcript\"",
		"Implement scanner",
		"[wait-folded: 3 polling turns]",
		"[Step 8 SUBAGENT_RETURN from auditor1]",
		"Found 3 bottlenecks.",
		"[Step 10 FAIL run_command(go test ./...)] (exit=1) FAIL: TestScanner",
		"[Step 11 EDIT /Users/dev/projects/dreams/main.go (+3/-2)]",
		"[Step 12 SKILL_LOAD kungfu load godoctor]",
		"[Step 13 USER_ANSWER] Yes, ship it!",
		"--- [COMPACTION step=14] ---",
		"[Step 15 API_ERROR] rate limit exceeded with [REDACTED]",
		"Spawning helper and swarm worker. [REDACTED]",
	}
	for _, sub := range mustContain {
		if !strings.Contains(delta.NarrativeText, sub) {
			t.Errorf("narrative missing expected substring %q\n---\n%s", sub, delta.NarrativeText)
		}
	}

	mustNotContain := []string{
		"AIzaSyDummySecretKeyValue1234567890",
		"secret_token_abc123",
		"secret_meta",
		"ignored task noise",
		"skill:kungfu",
	}
	for _, sub := range mustNotContain {
		if strings.Contains(delta.NarrativeText, sub) {
			t.Errorf("narrative should not contain %q", sub)
		}
	}

	hints := strings.Join(delta.WorkspacesTouched, ",")
	for _, wantHint := range []string{"project:dreams", "plugin:dreams-go", "skill:godoctor"} {
		if !strings.Contains(hints, wantHint) {
			t.Errorf("WorkspacesTouched = %v, missing %q", delta.WorkspacesTouched, wantHint)
		}
	}

	// Incremental slice (afterStep=5) must retain Step 0 Original Session Goal.
	inc, err := ExtractDelta(tf, 5, "", false)
	if err != nil {
		t.Fatalf("incremental ExtractDelta error: %v", err)
	}
	if !strings.Contains(inc.NarrativeText, "- Original Session Goal (Step 0): Investigate the Dreams Go rewrite") {
		t.Errorf("incremental slice missing Step 0 opening goal:\n%s", inc.NarrativeText)
	}
}

func TestExtractDeltaSubstanceGateAndUntilISO(t *testing.T) {
	brain := t.TempDir()
	tf := makeTranscriptPath(brain, "sess-gate")

	// 15 steps, but short user input (< 400 chars).
	steps := []any{
		map[string]any{
			"step_index": 0,
			"source":     "USER_EXPLICIT",
			"type":       "USER_INPUT",
			"created_at": "2026-11-01T10:00:00Z",
			"content":    "Short prompt under 400 chars.",
		},
	}
	for i := 1; i <= 14; i++ {
		steps = append(steps, map[string]any{
			"step_index": i,
			"type":       "PLANNER_RESPONSE",
			"created_at": fmt.Sprintf("2026-11-01T10:00:%02dZ", i),
			"content":    fmt.Sprintf("Working step %d", i),
		})
	}
	writeJSONL(t, tf, steps)

	// First pass (afterStep=-1): gated by MinUserChars=400, MaxStepSeen MUST remain -1.
	gated, err := ExtractDelta(tf, -1, "", true)
	if err != nil {
		t.Fatalf("ExtractDelta error: %v", err)
	}
	if gated.IsQualifying() {
		t.Fatalf("expected delta to be gated on first pass with <400 user chars")
	}
	if gated.MaxStepSeen != -1 {
		t.Fatalf("gated MaxStepSeen = %d, want -1 (must stay equal to afterStep)", gated.MaxStepSeen)
	}
	if !strings.HasPrefix(gated.SkippedReason, "below_substance_gate") {
		t.Fatalf("SkippedReason = %q, want below_substance_gate(...)", gated.SkippedReason)
	}

	// Incremental pass (afterStep=1) with 13 kept steps (>=12): passes even with 0 new user chars.
	incPass, err := ExtractDelta(tf, 1, "", true)
	if err != nil {
		t.Fatalf("incremental ExtractDelta error: %v", err)
	}
	if !incPass.IsQualifying() {
		t.Fatalf("expected incremental pass with 13 steps to qualify, skipped=%q", incPass.SkippedReason)
	}
	if incPass.MaxStepSeen != 14 {
		t.Fatalf("incPass.MaxStepSeen = %d, want 14", incPass.MaxStepSeen)
	}

	// Incremental pass with too few steps (<12): gated and MaxStepSeen stays at afterStep (5).
	tooFew, err := ExtractDelta(tf, 5, "", true)
	if err != nil {
		t.Fatalf("tooFew ExtractDelta error: %v", err)
	}
	if tooFew.IsQualifying() {
		t.Fatalf("expected <12 steps to be gated")
	}
	if tooFew.MaxStepSeen != 5 {
		t.Fatalf("tooFew.MaxStepSeen = %d, want 5", tooFew.MaxStepSeen)
	}

	// untilISO cuts off steps after 10:00:05Z.
	cut, err := ExtractDelta(tf, -1, "2026-11-01T10:00:05Z", false)
	if err != nil {
		t.Fatalf("ExtractDelta with untilISO error: %v", err)
	}
	if cut.StepTo != 5 || cut.MaxStepSeen != 5 {
		t.Fatalf("untilISO cut StepTo=%d MaxStepSeen=%d, want 5", cut.StepTo, cut.MaxStepSeen)
	}

	// Explicit invalid untilISO must return error (fail-fast).
	if _, err := ExtractDelta(tf, -1, "not-a-timestamp", true); err == nil {
		t.Fatalf("expected error for invalid untilISO")
	}
}

func TestExtractDeltaClipsAt140K(t *testing.T) {
	brain := t.TempDir()
	tf := makeTranscriptPath(brain, "sess-huge")

	// 40 turns x 5000 chars = ~200k chars -> must clip to <= MaxDeltaChars (140000).
	var steps []any
	for i := 0; i < 40; i++ {
		steps = append(steps, map[string]any{
			"step_index": i,
			"source":     "USER_EXPLICIT",
			"type":       "USER_INPUT",
			"created_at": fmt.Sprintf("2026-11-01T10:%02d:00Z", i),
			"content":    strings.Repeat("a", 5000),
		})
	}
	writeJSONL(t, tf, steps)

	delta, err := ExtractDelta(tf, -1, "", true)
	if err != nil {
		t.Fatalf("ExtractDelta error: %v", err)
	}
	if !delta.IsQualifying() {
		t.Fatalf("expected qualifying delta, skipped=%q", delta.SkippedReason)
	}
	if n := len([]rune(delta.NarrativeText)); n > MaxDeltaChars {
		t.Fatalf("narrative length = %d runes, want <= %d", n, MaxDeltaChars)
	}
	if !strings.Contains(delta.NarrativeText, "... [trimmed ") {
		t.Fatalf("expected trimmed marker in clipped narrative")
	}
}

func TestReadRawSteps(t *testing.T) {
	dir := t.TempDir()
	tf := filepath.Join(dir, "transcript_full.jsonl")

	writeJSONL(t, tf, []any{
		map[string]any{"step_index": 0, "type": "USER_INPUT", "content": "line 0\nsecond line"},
		map[string]any{"step_index": 1, "type": "GENERIC", "content": "ignored generic"},
		map[string]any{"step_index": 2, "type": "PLANNER_RESPONSE", "content": "response 2"},
		map[string]any{"step_index": 3, "type": "ERROR_MESSAGE", "error": "boom 3"},
		map[string]any{"step_index": 4, "type": "USER_INPUT", "content": "line 4"},
	}, `{"step_index": 5, "type": "USER_INPUT", "content": "partial`)

	got, err := ReadRawSteps(tf, "0..3", 40)
	if err != nil {
		t.Fatalf("ReadRawSteps error: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len(got) = %d, want 3: %v", len(got), got)
	}
	if !strings.Contains(got[0], "[Step 0 USER_INPUT] line 0 second line") {
		t.Errorf("got[0] = %q", got[0])
	}
	if !strings.Contains(got[1], "[Step 2 PLANNER_RESPONSE] response 2") {
		t.Errorf("got[1] = %q", got[1])
	}
	if !strings.Contains(got[2], "[Step 3 ERROR_MESSAGE] boom 3") {
		t.Errorf("got[2] = %q", got[2])
	}

	// Verify maxLines truncation.
	truncated, err := ReadRawSteps(tf, "", 2)
	if err != nil {
		t.Fatalf("ReadRawSteps(maxLines=2) error: %v", err)
	}
	if len(truncated) != 3 || !strings.Contains(truncated[2], "truncated at 2 steps") {
		t.Fatalf("unexpected truncated output: %v", truncated)
	}

	// Invalid step ranges fail fast.
	if _, err := ReadRawSteps(tf, "bad-range", 10); err == nil {
		t.Fatalf("expected error for invalid step range")
	}
	if _, err := ReadRawSteps(tf, "10..5", 10); err == nil {
		t.Fatalf("expected error for reversed step range")
	}
}

func TestRedactSecrets(t *testing.T) {
	samples := []string{
		"AIzaSyDummyKeyValue1234567890abcd",
		"sk-proj-1234567890abcdefghij1234",
		"ghp_1234567890abcdefghij1234567890",
		"ya29.a0AfH6SMB1234567890abcdefghij",
		"Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAn\n-----END RSA PRIVATE KEY-----",
		"GEMINI_API_KEY=supersecretvalue123",
	}
	for _, s := range samples {
		out := fsutil.RedactSecrets("prefix " + s + " suffix")
		if out != "prefix [REDACTED] suffix" {
			t.Errorf("RedactSecrets(%q) = %q, want %q", s, out, "prefix [REDACTED] suffix")
		}
	}
}

