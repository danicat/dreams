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

// Package transcript provides streaming JSONL scanning, session classification,
// root transcript discovery, incremental delta extraction, and raw step reading
// for Antigravity conversation transcripts.
package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const scannerBufSize = 64 * 1024

// ToolCall represents a single tool invocation recorded on a PLANNER_RESPONSE step.
type ToolCall struct {
	Name string
	Args map[string]any
}

// Step represents a single parsed JSONL record from a transcript file.
type Step struct {
	StepIndex int
	LineNo    int
	Type      string
	Source    string
	Status    string
	CreatedAt string
	Content   string
	Error     string
	ToolCalls []ToolCall
}

// Visitor receives parsed steps during a streaming Scan. Returning false stops
// scanning immediately.
type Visitor interface {
	OnStep(step Step) bool
}

// VisitorFunc adapts a plain function to the Visitor interface.
type VisitorFunc func(step Step) bool

// OnStep implements Visitor.
func (f VisitorFunc) OnStep(step Step) bool {
	return f(step)
}

type rawToolCall struct {
	Name json.RawMessage `json:"name"`
	Args json.RawMessage `json:"args"`
}

type rawStep struct {
	StepIndex json.RawMessage `json:"step_index"`
	Type      json.RawMessage `json:"type"`
	Source    json.RawMessage `json:"source"`
	Status    json.RawMessage `json:"status"`
	CreatedAt json.RawMessage `json:"created_at"`
	Content   json.RawMessage `json:"content"`
	Error     json.RawMessage `json:"error"`
	ToolCalls json.RawMessage `json:"tool_calls"`
}

// Scan streams a JSONL transcript file line by line using bufio.Reader.ReadBytes('\n')
// so lines of arbitrary length (>1MB) are handled without scanner token limits.
//
// Only steps with StepIndex > afterStep are delivered to visitor. Partial or
// malformed JSON lines (such as a mid-write trailing line) and non-object JSON
// values are skipped cleanly. Scan returns the highest StepIndex observed above
// afterStep (or afterStep if none were seen).
func Scan(path string, afterStep int, visitor Visitor) (maxStep int, err error) {
	maxStep = afterStep

	info, err := os.Stat(path)
	if err != nil {
		return maxStep, err
	}
	if info.IsDir() {
		return maxStep, fmt.Errorf("transcript path is a directory: %s", path)
	}

	f, err := os.Open(path)
	if err != nil {
		return maxStep, err
	}
	defer f.Close()

	reader := bufio.NewReaderSize(f, scannerBufSize)
	lineNo := 0

	for {
		rawLine, readErr := reader.ReadBytes('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return maxStep, readErr
		}

		if len(rawLine) > 0 {
			trimmed := bytes.TrimSpace(rawLine)
			if len(trimmed) > 0 {
				if step, ok := parseStepLine(trimmed, lineNo); ok {
					if step.StepIndex > afterStep {
						if step.StepIndex > maxStep {
							maxStep = step.StepIndex
						}
						if visitor != nil && !visitor.OnStep(step) {
							break
						}
					}
				}
			}
			lineNo++
		}

		if errors.Is(readErr, io.EOF) {
			break
		}
	}

	return maxStep, nil
}

// parseStepLine decodes a single trimmed JSONL line into a Step. It returns
// ok=false if the line is not a valid JSON object.
func parseStepLine(trimmed []byte, lineNo int) (Step, bool) {
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return Step{}, false
	}

	var raw rawStep
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return Step{}, false
	}

	stepIdx := lineNo
	if idx, ok := parseStepIndex(raw.StepIndex); ok {
		stepIdx = idx
	}

	step := Step{
		StepIndex: stepIdx,
		LineNo:    lineNo,
		Type:      rawToString(raw.Type),
		Source:    rawToString(raw.Source),
		Status:    rawToString(raw.Status),
		CreatedAt: rawToString(raw.CreatedAt),
		Content:   rawToString(raw.Content),
		Error:     rawToString(raw.Error),
		ToolCalls: parseToolCalls(raw.ToolCalls),
	}
	return step, true
}

func parseStepIndex(raw json.RawMessage) (int, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, false
	}
	var idx int
	if err := json.Unmarshal(trimmed, &idx); err != nil {
		return 0, false
	}
	return idx, true
}

func rawToString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return s
	}
	return string(trimmed)
}

func parseToolCalls(raw json.RawMessage) []ToolCall {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '[' {
		return nil
	}
	var rawCalls []rawToolCall
	if err := json.Unmarshal(trimmed, &rawCalls); err != nil {
		return nil
	}
	if len(rawCalls) == 0 {
		return nil
	}

	calls := make([]ToolCall, 0, len(rawCalls))
	for _, rc := range rawCalls {
		name := rawToString(rc.Name)
		if name == "" {
			name = "unknown"
		}
		var args map[string]any
		argsTrimmed := bytes.TrimSpace(rc.Args)
		if len(argsTrimmed) > 0 && argsTrimmed[0] == '{' {
			_ = json.Unmarshal(argsTrimmed, &args)
		}
		calls = append(calls, ToolCall{
			Name: name,
			Args: args,
		})
	}
	return calls
}

func stringifyValue(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	default:
		return fmt.Sprint(val)
	}
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	// Match Python str.splitlines(): trailing newline does not add an extra line.
	s = strings.TrimSuffix(s, "\r\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return 1
	}
	return strings.Count(s, "\n") + 1
}
