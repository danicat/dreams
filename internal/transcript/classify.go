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
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SessionKind identifies the origin of a transcript session.
type SessionKind int

const (
	// Unknown indicates a transcript that is empty, malformed, or has an unrecognized opening step.
	Unknown SessionKind = iota
	// RootHuman indicates a primary user-initiated conversation session.
	RootHuman
	// Subagent indicates a system-spawned subagent or swarm worker session.
	Subagent
	// DreamEngine indicates a session created by the Dream Engine itself.
	DreamEngine
)

// String returns a readable name for the SessionKind.
func (k SessionKind) String() string {
	switch k {
	case RootHuman:
		return "root_human"
	case Subagent:
		return "subagent"
	case DreamEngine:
		return "dream_engine"
	default:
		return "unknown"
	}
}

// ClassifySession inspects the first 1-5 non-empty JSONL lines of path to
// classify the session kind. Leading SYSTEM_MESSAGE and CHECKPOINT entries
// (up to 4) are skipped; any opening step containing "[DREAM_ENGINE_SESSION]"
// is classified as DreamEngine.
func ClassifySession(path string) (SessionKind, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Unknown, err
	}
	if info.IsDir() {
		return Unknown, fmt.Errorf("transcript path is a directory: %s", path)
	}

	f, err := os.Open(path)
	if err != nil {
		return Unknown, err
	}
	defer f.Close()

	reader := bufio.NewReaderSize(f, scannerBufSize)
	checked := 0
	lineNo := 0
	var firstStep *Step

	for {
		rawLine, readErr := reader.ReadBytes('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return Unknown, readErr
		}

		if len(rawLine) > 0 {
			trimmed := bytes.TrimSpace(rawLine)
			if len(trimmed) > 0 {
				checked++
				step, ok := parseStepLine(trimmed, lineNo)
				if !ok {
					return Unknown, nil
				}
				if (step.Type == "SYSTEM_MESSAGE" || step.Type == "CHECKPOINT") && checked < 5 {
					lineNo++
					if errors.Is(readErr, io.EOF) {
						break
					}
					continue
				}
				firstStep = &step
				break
			}
			lineNo++
		}

		if errors.Is(readErr, io.EOF) {
			break
		}
	}

	if firstStep == nil {
		return Unknown, nil
	}

	if strings.Contains(firstStep.Content, "[DREAM_ENGINE_SESSION]") {
		return DreamEngine, nil
	}
	if firstStep.Source == "USER_EXPLICIT" && firstStep.Type == "USER_INPUT" {
		return RootHuman, nil
	}
	if firstStep.Source == "SYSTEM" {
		return Subagent, nil
	}
	return Unknown, nil
}

// IsRootHumanSession returns true if path exists and classifies as RootHuman.
func IsRootHumanSession(path string) bool {
	kind, err := ClassifySession(path)
	return err == nil && kind == RootHuman
}

// DiscoverRootTranscripts finds root human session transcripts under brainDir.
//
// When sessions is non-empty, each specified session ID (not present in exclude)
// must exist and classify as RootHuman or an error is returned. When sessions is
// empty, all matching transcripts under brainDir/*/.system_generated/logs/transcript_full.jsonl
// are scanned in sorted path order and filtered to RootHuman sessions not in exclude.
func DiscoverRootTranscripts(brainDir string, exclude map[string]bool, sessions []string) ([]string, error) {
	info, err := os.Stat(brainDir)
	if err != nil {
		return nil, fmt.Errorf("brain directory does not exist: %s: %w", brainDir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("brain path is not a directory: %s", brainDir)
	}

	var results []string

	if len(sessions) > 0 {
		for _, sid := range sessions {
			if exclude[sid] {
				continue
			}
			tf := filepath.Join(brainDir, sid, ".system_generated", "logs", "transcript_full.jsonl")
			st, err := os.Stat(tf)
			if err != nil || st.IsDir() {
				return nil, fmt.Errorf("transcript not found: %s", tf)
			}
			kind, err := ClassifySession(tf)
			if err != nil {
				return nil, fmt.Errorf("classify session %s: %w", sid, err)
			}
			if kind != RootHuman {
				return nil, fmt.Errorf("session %s is not a root human session (kind=%s)", sid, kind)
			}
			results = append(results, tf)
		}
		return results, nil
	}

	pattern := filepath.Join(brainDir, "*", ".system_generated", "logs", "transcript_full.jsonl")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("glob transcripts under %s: %w", brainDir, err)
	}
	sort.Strings(matches)

	for _, tf := range matches {
		sid := sessionIDFromPath(tf)
		if exclude[sid] {
			continue
		}
		kind, err := ClassifySession(tf)
		if err == nil && kind == RootHuman {
			results = append(results, tf)
		}
	}

	return results, nil
}

func sessionIDFromPath(transcriptPath string) string {
	// <brainDir>/<sessionID>/.system_generated/logs/transcript_full.jsonl
	return filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(transcriptPath))))
}
