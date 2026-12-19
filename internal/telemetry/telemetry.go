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

// Package telemetry records, harvests, and summarizes local Dreams usage
// metrics (SessionStart impressions, card reads, recall searches, and traces).
package telemetry

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/transcript"
)

const (
	// TelemetryFile is the append-only JSONL event log inside the bundle root.
	TelemetryFile = "telemetry.jsonl"
	// StateFile stores incremental transcript harvest watermarks.
	StateFile = ".telemetry_state.json"
	// LockFile is the advisory lock dedicated to telemetry harvesting (separate
	// from .dream.lock so stats never blocks on a running consolidation).
	LockFile = ".telemetry.lock"
	// DreamEngineSentinel marks a transcript as an internal Dream Engine session
	// so future harvests skip it without re-scanning.
	DreamEngineSentinel = -2
)

var hookCardRe = regexp.MustCompile(`\b(atlas/[A-Za-z0-9_.-]+\.md|insights/[A-Za-z0-9_.-]+\.md)\b`)

// Event represents a single JSONL telemetry record (inject, read, recall, or trace).
type Event struct {
	TS              string   `json:"ts"`
	Event           string   `json:"event"`
	SessionID       string   `json:"session_id,omitempty"`
	Source          string   `json:"source,omitempty"`
	Workspace       string   `json:"workspace,omitempty"`
	AtlasOffered    []string `json:"atlas_offered,omitempty"`
	InsightsOffered []string `json:"insights_offered,omitempty"`
	Step               int      `json:"step,omitempty"`
	Actor              string   `json:"actor,omitempty"`
	Layer              string   `json:"layer,omitempty"`
	Target             string   `json:"target,omitempty"`
	Mode               string   `json:"mode,omitempty"`
	Query              string   `json:"query,omitempty"`
	Territory          string   `json:"territory,omitempty"`
	Hits               int      `json:"hits,omitempty"`
	Raw                bool     `json:"raw,omitempty"`
	Found              *bool    `json:"found,omitempty"`
}

type harvestState struct {
	Watermarks map[string]int `json:"watermarks"`
}

// Append writes one JSONL telemetry event to root/telemetry.jsonl (mode 0600)
// unless DREAM_DISABLE_TELEMETRY=1 is set.
func Append(root string, ev Event) error {
	if os.Getenv("DREAM_DISABLE_TELEMETRY") == "1" {
		return nil
	}
	if err := fsutil.EnsureBundleDirs(root, okf.Layers); err != nil {
		return err
	}
	if strings.TrimSpace(ev.TS) == "" {
		ev.TS = time.Now().UTC().Format(time.RFC3339)
	}
	ev.Query = fsutil.RedactSecrets(ev.Query)
	ev.Target = fsutil.RedactSecrets(ev.Target)
	raw, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal telemetry event: %w", err)
	}
	return fsutil.AppendJSONL(filepath.Join(root, TelemetryFile), []string{string(raw)})
}

// Load reads all valid JSONL events from root/telemetry.jsonl. If the file does
// not exist, Load returns (nil, nil).
func Load(root string) ([]Event, error) {
	tpath := filepath.Join(root, TelemetryFile)
	f, err := os.Open(tpath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("open telemetry %q: %w", tpath, err)
	}
	defer func() { _ = f.Close() }()

	reader := bufio.NewReaderSize(f, 64*1024)
	var out []Event
	for {
		line, readErr := reader.ReadBytes('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return out, fmt.Errorf("read telemetry %q: %w", tpath, readErr)
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var ev Event
			if err := json.Unmarshal(trimmed, &ev); err == nil && ev.Event != "" {
				out = append(out, ev)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
	}
	return out, nil
}

type readKey struct {
	sid    string
	step   int
	target string
}

// Harvest incrementally scans Antigravity transcripts under brainDir for
// read_file/view_file opens of Dreams cards (including atlas/, schemas/, and
// discoveries/) and missing SessionStart injection backfills. It locks only
// .telemetry.lock and never advances watermarks if appending to telemetry.jsonl fails.
func Harvest(root, brainDir string) (int, error) {
	if os.Getenv("DREAM_DISABLE_TELEMETRY") == "1" {
		return 0, nil
	}
	st, err := os.Stat(brainDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("stat brain dir %q: %w", brainDir, err)
	}
	if !st.IsDir() {
		return 0, nil
	}

	if err := fsutil.EnsureBundleDirs(root, okf.Layers); err != nil {
		return 0, err
	}

	unlock, err := fsutil.Lock(filepath.Join(root, LockFile))
	if err != nil {
		return 0, err
	}
	defer func() { _ = unlock() }()

	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return 0, fmt.Errorf("resolve bundle root %q: %w", root, err)
	}

	statePath := filepath.Join(root, StateFile)
	watermarks := loadWatermarks(statePath)

	existing, err := Load(root)
	if err != nil {
		return 0, err
	}
	seenReads := make(map[readKey]struct{})
	injectedSessions := make(map[string]struct{})
	for _, ev := range existing {
		switch ev.Event {
		case "read":
			if ev.SessionID != "" {
				seenReads[readKey{sid: ev.SessionID, step: ev.Step, target: ev.Target}] = struct{}{}
			}
		case "inject":
			if ev.SessionID != "" {
				injectedSessions[ev.SessionID] = struct{}{}
			}
		}
	}

	convEntries, err := os.ReadDir(brainDir)
	if err != nil {
		return 0, fmt.Errorf("read brain dir %q: %w", brainDir, err)
	}
	sort.Slice(convEntries, func(i, j int) bool {
		return convEntries[i].Name() < convEntries[j].Name()
	})

	var newEvents []Event
	dirtyState := false

	for _, entry := range convEntries {
		if !entry.IsDir() {
			continue
		}
		sid := entry.Name()
		afterStep, ok := watermarks[sid]
		if !ok {
			afterStep = -1
		}
		if afterStep == DreamEngineSentinel {
			continue
		}

		logsDir := filepath.Join(brainDir, sid, ".system_generated", "logs")
		tf := filepath.Join(logsDir, "transcript.jsonl")
		if info, err := os.Stat(tf); err != nil || info.IsDir() {
			tf = filepath.Join(logsDir, "transcript_full.jsonl")
			if info2, err2 := os.Stat(tf); err2 != nil || info2.IsDir() {
				continue
			}
		}

		kind, err := transcript.ClassifySession(tf)
		if err != nil {
			continue
		}
		if kind == transcript.DreamEngine {
			watermarks[sid] = DreamEngineSentinel
			dirtyState = true
			continue
		}
		actor := "subagent"
		if kind == transcript.RootHuman {
			actor = "root"
		}

		maxStep, err := transcript.Scan(tf, afterStep, transcript.VisitorFunc(func(step transcript.Step) bool {
			ts := strings.TrimSpace(step.CreatedAt)
			if ts == "" {
				ts = time.Now().UTC().Format(time.RFC3339)
			}

			if actor == "root" {
				if _, already := injectedSessions[sid]; !already && (step.Type == "SYSTEM_MESSAGE" || step.Type == "USER_INPUT") {
					if strings.Contains(step.Content, "SessionStart hook") &&
						(strings.Contains(step.Content, root) || strings.Contains(step.Content, rootResolved) || strings.Contains(step.Content, ".agents/dreams")) {
						cards := uniqueSorted(hookCardRe.FindAllString(step.Content, -1))
						var atlasOff, insightsOff []string
						for _, c := range cards {
							switch {
							case strings.HasPrefix(c, "atlas/"):
								atlasOff = append(atlasOff, c)
							case strings.HasPrefix(c, "insights/"):
								insightsOff = append(insightsOff, c)
							}
						}
						newEvents = append(newEvents, Event{
							TS:              ts,
							Event:           "inject",
							SessionID:       sid,
							Source:          "backfill",
							AtlasOffered:    atlasOff,
							InsightsOffered: insightsOff,
						})
						injectedSessions[sid] = struct{}{}
					}
				}
			}

			if step.Type != "PLANNER_RESPONSE" {
				return true
			}
			for _, tc := range step.ToolCalls {
				if tc.Name != "read_file" && tc.Name != "view_file" {
					continue
				}
				rawP := extractStringArg(tc.Args, "Path", "AbsolutePath")
				if rawP == "" {
					continue
				}
				resolvedP := expandAndResolvePath(rawP)
				if resolvedP == "" {
					continue
				}
				rel, err := filepath.Rel(rootResolved, resolvedP)
				if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
					continue
				}
				rel = filepath.ToSlash(rel)
				layer := classifyRelPath(rel)
				if layer == "" {
					continue
				}
				key := readKey{sid: sid, step: step.StepIndex, target: rel}
				if _, dup := seenReads[key]; dup {
					continue
				}
				seenReads[key] = struct{}{}
				newEvents = append(newEvents, Event{
					TS:        ts,
					Event:     "read",
					SessionID: sid,
					Step:      step.StepIndex,
					Actor:     actor,
					Layer:     layer,
					Target:    rel,
				})
			}
			return true
		}))
		if err != nil {
			continue
		}

		if maxStep > afterStep {
			watermarks[sid] = maxStep
			dirtyState = true
		}
	}

	if len(newEvents) > 0 {
		lines := make([]string, 0, len(newEvents))
		for _, ev := range newEvents {
			b, err := json.Marshal(ev)
			if err != nil {
				return 0, fmt.Errorf("marshal harvested event: %w", err)
			}
			lines = append(lines, string(b))
		}
		// Must succeed BEFORE advancing watermarks so no events are lost on failure.
		if err := fsutil.AppendJSONL(filepath.Join(root, TelemetryFile), lines); err != nil {
			return 0, fmt.Errorf("append harvested telemetry: %w", err)
		}
	}

	if dirtyState {
		raw, err := json.MarshalIndent(harvestState{Watermarks: watermarks}, "", "  ")
		if err != nil {
			return len(newEvents), fmt.Errorf("marshal telemetry state: %w", err)
		}
		raw = append(raw, '\n')
		if err := fsutil.AtomicWrite(statePath, raw, 0o600); err != nil {
			return len(newEvents), fmt.Errorf("write telemetry state: %w", err)
		}
	}

	return len(newEvents), nil
}

func loadWatermarks(statePath string) map[string]int {
	data, err := os.ReadFile(statePath)
	if err != nil {
		return make(map[string]int)
	}
	var st harvestState
	if err := json.Unmarshal(data, &st); err != nil || st.Watermarks == nil {
		return make(map[string]int)
	}
	return st.Watermarks
}

func classifyRelPath(rel string) string {
	clean := strings.Trim(rel, "/")
	if clean == "" || strings.HasPrefix(clean, ".") || !strings.HasSuffix(clean, ".md") {
		return ""
	}
	if clean == "index.md" {
		return "index"
	}
	if strings.HasPrefix(clean, "promotions/") {
		return "promotions"
	}
	for _, layer := range []string{"atlas", "insights", "episodes", "graveyard"} {
		if strings.HasPrefix(clean, layer+"/") {
			return layer
		}
	}
	return "legacy"
}

func extractStringArg(args map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := args[k]; ok {
			if s, ok := v.(string); ok {
				s = strings.Trim(strings.TrimSpace(s), `"'`)
				if s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func expandAndResolvePath(raw string) string {
	p := raw
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	// If the target file itself was deleted, try resolving its parent directory.
	parent := filepath.Dir(abs)
	if resolvedParent, err := filepath.EvalSymlinks(parent); err == nil {
		return filepath.Join(resolvedParent, filepath.Base(abs))
	}
	return abs
}

func uniqueSorted(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		if _, ok := seen[it]; !ok {
			seen[it] = struct{}{}
			out = append(out, it)
		}
	}
	sort.Strings(out)
	return out
}
