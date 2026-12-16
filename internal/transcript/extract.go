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
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// MinKeptSteps is the minimum number of non-checkpoint steps required to pass the substance gate.
	MinKeptSteps = 12
	// MinUserChars is the minimum total user characters required on the first pass (afterStep < 0) to pass the substance gate.
	MinUserChars = 400
	// MaxSingleTurnChars caps any single user or agent turn in the extracted narrative.
	MaxSingleTurnChars = 6000
	// MaxDeltaChars caps the total narrative length returned by ExtractDelta.
	MaxDeltaChars = 140000
	// DefaultRawMaxLines is the default maximum number of lines returned by ReadRawSteps.
	DefaultRawMaxLines = 40
)

var (
	headerTSRe       = regexp.MustCompile(`(?m)^Created At:\s*([^\n]+)\nCompleted At:\s*([^\n]+)\n`)
	exitCodeRe       = regexp.MustCompile(`(?i)(?:Command|The command) exited with code (\d+)\.`)
	metaBlockRe      = regexp.MustCompile(`(?s)<ADDITIONAL_METADATA>.*?</ADDITIONAL_METADATA>`)
	settingsChangeRe = regexp.MustCompile(`(?s)<USER_SETTINGS_CHANGE>.*?</USER_SETTINGS_CHANGE>`)
	userReqTagRe     = regexp.MustCompile(`</?USER_REQUEST>`)
	sysMsgHeaderRe   = regexp.MustCompile(`(?s)\[Message\]\s+timestamp=([^\s]+)\s+sender=([^\s]+)\s+priority=([^\s]+)\s+content=(.*)`)
	projectPathRe    = regexp.MustCompile(`/projects/([A-Za-z0-9_.-]+)`)
	pluginPathRe     = regexp.MustCompile(`/\.gemini/config/plugins/([A-Za-z0-9_.-]+)`)
	skillPathRe      = regexp.MustCompile(`/skills/([A-Za-z0-9_.-]+)/SKILL\.md`)
	stepRangeRe      = regexp.MustCompile(`^(\d+)\.\.(\d+)$`)
	singleStepRe     = regexp.MustCompile(`^(\d+)$`)

	secretRedactRe = regexp.MustCompile(
		`(?i)(?:AIza[0-9A-Za-z_-]{20,}|sk-[0-9A-Za-z_-]{20,}|ghp_[0-9A-Za-z]{20,}|` +
			`ya29\.[0-9A-Za-z._-]{20,}|Bearer\s+[0-9A-Za-z._~+/-]+=*|` +
			`(?s)-----BEGIN [A-Z ]+ PRIVATE KEY-----.*?-----END [A-Z ]+ PRIVATE KEY-----|` +
			`\b(?:GEMINI_API_KEY|GOOGLE_API_KEY|OPENAI_API_KEY|ANTHROPIC_API_KEY|AWS_SECRET_ACCESS_KEY|TOKEN|PASSWORD)\s*[=:]\s*['"]?[^\s'"]{8,})`,
	)
)

// ExtractedDelta holds the compact narrative slice and metadata extracted from
// unseen steps of a transcript.
type ExtractedDelta struct {
	SessionID         string
	TranscriptPath    string
	StepFrom          int
	StepTo            int
	MaxStepSeen       int
	FirstTS           string
	LastTS            string
	UserTurns         int
	KeptSteps         int
	TotalUserChars    int
	WorkspacesTouched []string
	NarrativeText     string
	SkippedReason     string
}

// IsQualifying reports whether the extracted delta passed all gates and
// produced non-empty narrative content.
func (d ExtractedDelta) IsQualifying() bool {
	return d.SkippedReason == "" && strings.TrimSpace(d.NarrativeText) != ""
}

// ParseISO parses an ISO-8601 / RFC3339 timestamp string into UTC.
func ParseISO(ts string) (time.Time, error) {
	cleaned := strings.TrimSpace(ts)
	if cleaned == "" {
		return time.Time{}, fmt.Errorf("empty timestamp")
	}

	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, cleaned); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid ISO timestamp: %q", ts)
}

// StripRuntimeXML removes runtime XML metadata wrappers from user prompts.
func StripRuntimeXML(rawContent string) string {
	text := metaBlockRe.ReplaceAllString(rawContent, "")
	text = settingsChangeRe.ReplaceAllString(text, "")
	text = userReqTagRe.ReplaceAllString(text, "")
	return strings.TrimSpace(text)
}

// RedactSecrets replaces API keys, bearer tokens, private keys, and sensitive
// key=value assignments with "[REDACTED]".
func RedactSecrets(text string) string {
	if text == "" {
		return ""
	}
	return secretRedactRe.ReplaceAllString(text, "[REDACTED]")
}

func stripHeader(content string) string {
	loc := headerTSRe.FindStringIndex(content)
	if loc != nil && loc[0] == 0 {
		return content[loc[1]:]
	}
	return content
}

func clipText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	head := int(float64(limit) * 0.7)
	tail := limit - head - 40
	if tail < 0 {
		tail = 0
	}
	return fmt.Sprintf("%s\n... [trimmed %d chars] ...\n%s",
		string(runes[:head]),
		len(runes)-limit,
		string(runes[len(runes)-tail:]),
	)
}

func collectSpatialHints(text string, hints map[string]struct{}) {
	if text == "" {
		return
	}
	for _, m := range projectPathRe.FindAllStringSubmatch(text, -1) {
		hints["project:"+m[1]] = struct{}{}
	}
	for _, m := range pluginPathRe.FindAllStringSubmatch(text, -1) {
		hints["plugin:"+m[1]] = struct{}{}
	}
	for _, m := range skillPathRe.FindAllStringSubmatch(text, -1) {
		if m[1] != "kungfu" {
			hints["skill:"+m[1]] = struct{}{}
		}
	}
}

func targetOf(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	keys := []string{"Path", "AbsolutePath", "TargetFile", "CommandLine", "ToolName", "query"}
	for _, key := range keys {
		val, ok := args[key]
		if !ok || val == nil {
			continue
		}
		s := stringifyValue(val)
		if s == "" {
			continue
		}
		s = strings.ReplaceAll(s, "\n", " ")
		s = strings.Trim(s, `"`)
		return truncateRunes(s, 140)
	}
	return ""
}

func parseFailure(status, body string) string {
	exitCode := 0
	if m := exitCodeRe.FindStringSubmatch(body); m != nil {
		if code, err := strconv.Atoi(m[1]); err == nil {
			exitCode = code
		}
	}
	isFail := (exitCode != 0) || (status == "ERROR") || strings.Contains(body, "Encountered error in step execution")
	if !isFail {
		return ""
	}

	rawLines := strings.Split(body, "\n")
	var nonEmpty []string
	for _, ln := range rawLines {
		s := strings.TrimSpace(ln)
		if s != "" {
			nonEmpty = append(nonEmpty, s)
		}
	}

	diag := ""
	for i := len(nonEmpty) - 1; i >= 0; i-- {
		ln := nonEmpty[i]
		if !strings.HasPrefix(ln, "Command exited with code") && !strings.HasPrefix(ln, "The command exited") {
			diag = truncateRunes(ln, 260)
			break
		}
	}
	if diag == "" && len(nonEmpty) > 0 {
		diag = truncateRunes(nonEmpty[len(nonEmpty)-1], 260)
	}

	prefix := "tool_error"
	if exitCode != 0 {
		prefix = fmt.Sprintf("exit=%d", exitCode)
	}
	return fmt.Sprintf("(%s) %s", prefix, diag)
}

func sortedKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ExtractDelta extracts unseen steps (> afterStep and <= untilISO) from
// transcriptPath into a compact, secret-redacted narrative trace.
//
// If untilISO is non-empty and cannot be parsed as an ISO-8601 timestamp,
// ExtractDelta returns an error immediately. When enforceSubstanceGate is true
// and the delta falls below MinKeptSteps (or MinUserChars on the first pass),
// MaxStepSeen stays equal to afterStep so active sessions are not permanently
// dropped.
func ExtractDelta(transcriptPath string, afterStep int, untilISO string, enforceSubstanceGate bool) (ExtractedDelta, error) {
	info, err := os.Stat(transcriptPath)
	if err != nil || info.IsDir() {
		return ExtractedDelta{}, fmt.Errorf("transcript not found: %s", transcriptPath)
	}

	var untilDT *time.Time
	if untilISO != "" {
		parsed, err := ParseISO(untilISO)
		if err != nil {
			return ExtractedDelta{}, fmt.Errorf("invalid until_iso timestamp %q: %w", untilISO, err)
		}
		untilDT = &parsed
	}

	sessionID := sessionIDFromPath(transcriptPath)

	var (
		openingGoal    string
		hasOpeningGoal bool
		lines          []string
		pendingCalls   []ToolCall
		spatialHints   = make(map[string]struct{})

		maxStepSeen    = afterStep
		stepFrom       = -1
		stepTo         = -1
		firstTS        string
		lastTS         string
		userTurns      int
		keptSteps      int
		totalUserChars int
		heartbeatSkips int
	)

	flushHeartbeats := func() {
		if heartbeatSkips > 1 {
			lines = append(lines, fmt.Sprintf("  [wait-folded: %d polling turns]", heartbeatSkips))
		}
		heartbeatSkips = 0
	}

	// Scan from -1 so we always see Step 0 and preserve the opening goal on incremental slices.
	_, err = Scan(transcriptPath, -1, VisitorFunc(func(step Step) bool {
		sIdx := step.StepIndex
		sType := step.Type
		sTS := step.CreatedAt

		if sIdx == 0 && sType == "USER_INPUT" && !hasOpeningGoal {
			openingGoal = clipText(StripRuntimeXML(step.Content), 1200)
			hasOpeningGoal = true
			collectSpatialHints(openingGoal, spatialHints)
		}

		if untilDT != nil && sTS != "" {
			if stepDT, parseErr := ParseISO(sTS); parseErr == nil && stepDT.After(*untilDT) {
				return false
			}
		}

		if sIdx <= afterStep {
			return true
		}

		if stepFrom == -1 {
			stepFrom = sIdx
		}
		stepTo = sIdx
		if sIdx > maxStepSeen {
			maxStepSeen = sIdx
		}
		if firstTS == "" && sTS != "" {
			firstTS = sTS
		}
		if sTS != "" {
			lastTS = sTS
		}

		if sType == "CHECKPOINT" {
			flushHeartbeats()
			lines = append(lines, fmt.Sprintf("--- [COMPACTION step=%d] ---", sIdx))
			return true
		}

		keptSteps++

		switch sType {
		case "USER_INPUT":
			flushHeartbeats()
			cleaned := StripRuntimeXML(step.Content)
			if cleaned != "" {
				userTurns++
				totalUserChars += len([]rune(cleaned))
				collectSpatialHints(cleaned, spatialHints)
				lines = append(lines, fmt.Sprintf("\n[Step %d USER | %s]\n%s", sIdx, sTS, clipText(cleaned, MaxSingleTurnChars)))
			}

		case "ERROR_MESSAGE":
			flushHeartbeats()
			errTxt := strings.TrimSpace(step.Error)
			if errTxt == "" {
				errTxt = strings.TrimSpace(step.Content)
			}
			if errTxt == "" {
				errTxt = "API error"
			}
			lines = append(lines, fmt.Sprintf("[Step %d API_ERROR] %s", sIdx, truncateRunes(errTxt, 300)))

		case "SYSTEM_MESSAGE":
			rawSys := step.Content
			if strings.Contains(rawSys, "stopped due to server restart") {
				flushHeartbeats()
				lines = append(lines, fmt.Sprintf("[Step %d SYSTEM] Subagents stopped due to server restart", sIdx))
				return true
			}
			if m := sysMsgHeaderRe.FindStringSubmatch(rawSys); m != nil {
				sender := m[2]
				if strings.Contains(sender, "/task-") {
					return true
				}
				flushHeartbeats()
				body := strings.TrimSpace(strings.ReplaceAll(m[4], "</SYSTEM_MESSAGE>", ""))
				lines = append(lines, fmt.Sprintf("[Step %d SUBAGENT_RETURN from %s]\n%s", sIdx, truncateRunes(sender, 8), body))
			}

		case "PLANNER_RESPONSE":
			reply := strings.TrimSpace(step.Content)
			if strings.Contains(reply, "Continuing to wait for completion") && len(step.ToolCalls) <= 1 {
				heartbeatSkips++
				return true
			}
			flushHeartbeats()
			if reply != "" {
				collectSpatialHints(reply, spatialHints)
				lines = append(lines, fmt.Sprintf("[Step %d AGENT]\n%s", sIdx, clipText(reply, MaxSingleTurnChars)))
			}
			for _, tc := range step.ToolCalls {
				pendingCalls = append(pendingCalls, tc)
				collectSpatialHints(targetOf(tc.Args), spatialHints)
				if tc.Name == "invoke_subagent" {
					role := strings.Trim(stringifyValue(tc.Args["Role"]), `"`)
					if role == "" {
						role = "subagent"
					}
					model := strings.Trim(stringifyValue(tc.Args["Model"]), `"`)
					if model == "" {
						model = "inherit"
					}
					delegated := strings.TrimSpace(stringifyValue(tc.Args["Prompt"]))
					lines = append(lines, fmt.Sprintf("  [Step %d SPAWN_SUBAGENT role=%q model=%q]", sIdx, role, model))
					if delegated != "" {
						lines = append(lines, "  "+delegated)
					}
				} else if tc.Name == "swarm" && strings.EqualFold(stringifyValue(tc.Args["action"]), "add") {
					wname := strings.Trim(stringifyValue(tc.Args["name"]), `"`)
					if wname == "" {
						wname = "worker"
					}
					brief := strings.TrimSpace(stringifyValue(tc.Args["brief"]))
					lines = append(lines, fmt.Sprintf("  [Step %d SPAWN_SWARM_WORKER name=%q]", sIdx, wname))
					if brief != "" {
						lines = append(lines, "  "+brief)
					}
				}
			}

		case "GENERIC":
			status := step.Status
			if status == "" {
				status = "DONE"
			}
			body := stripHeader(step.Content)
			call := ToolCall{Name: "tool"}
			if len(pendingCalls) > 0 {
				call = pendingCalls[0]
				pendingCalls = pendingCalls[1:]
			}
			target := targetOf(call.Args)
			collectSpatialHints(target, spatialHints)

			if failMsg := parseFailure(status, body); failMsg != "" {
				lines = append(lines, fmt.Sprintf("  [Step %d FAIL %s(%s)] %s", sIdx, call.Name, target, failMsg))
			} else if isEditTool(call.Name) {
				tLines := countLines(stringifyValue(call.Args["Target"]))
				repl := stringifyValue(call.Args["Replacement"])
				if repl == "" {
					repl = stringifyValue(call.Args["Content"])
				}
				rLines := countLines(repl)
				lines = append(lines, fmt.Sprintf("  [Step %d EDIT %s (+%d/-%d)]", sIdx, target, rLines, tLines))
			} else if call.Name == "run_command" && strings.Contains(target, "kungfu load") {
				lines = append(lines, fmt.Sprintf("  [Step %d SKILL_LOAD %s]", sIdx, target))
			} else if call.Name == "ask_question" {
				lines = append(lines, fmt.Sprintf("  [Step %d USER_ANSWER] %s", sIdx, clipText(strings.TrimSpace(body), 600)))
			}
		}

		return true
	}))
	if err != nil {
		return ExtractedDelta{}, err
	}

	flushHeartbeats()
	workspaces := sortedKeys(spatialHints)

	if maxStepSeen <= afterStep || keptSteps == 0 {
		return ExtractedDelta{
			SessionID:         sessionID,
			TranscriptPath:    transcriptPath,
			StepFrom:          afterStep + 1,
			StepTo:            afterStep,
			MaxStepSeen:       maxStepSeen,
			FirstTS:           firstTS,
			LastTS:            lastTS,
			WorkspacesTouched: workspaces,
			SkippedReason:     "no_new_steps",
		}, nil
	}

	if enforceSubstanceGate && (keptSteps < MinKeptSteps || (afterStep < 0 && totalUserChars < MinUserChars)) {
		return ExtractedDelta{
			SessionID:         sessionID,
			TranscriptPath:    transcriptPath,
			StepFrom:          stepFrom,
			StepTo:            stepTo,
			MaxStepSeen:       afterStep,
			FirstTS:           firstTS,
			LastTS:            lastTS,
			UserTurns:         userTurns,
			KeptSteps:         keptSteps,
			TotalUserChars:    totalUserChars,
			WorkspacesTouched: workspaces,
			SkippedReason:     fmt.Sprintf("below_substance_gate(steps=%d,user_chars=%d)", keptSteps, totalUserChars),
		}, nil
	}

	hintsText := "none"
	if len(workspaces) > 0 {
		hintsText = strings.Join(workspaces, ", ")
	}
	headerLines := []string{
		fmt.Sprintf("# Session Delta: %s", sessionID),
		fmt.Sprintf("- Steps: %d..%d (after_step=%d)", stepFrom, stepTo, afterStep),
		fmt.Sprintf("- Window: %s to %s", firstTS, lastTS),
		fmt.Sprintf("- Spatial Hints: %s", hintsText),
	}
	if afterStep >= 0 && openingGoal != "" {
		headerLines = append(headerLines, fmt.Sprintf("- Original Session Goal (Step 0): %s", openingGoal))
	}
	headerLines = append(headerLines, "")

	narrative := RedactSecrets(strings.Join(append(headerLines, lines...), "\n"))
	if len([]rune(narrative)) > MaxDeltaChars {
		narrative = clipText(narrative, MaxDeltaChars)
	}

	return ExtractedDelta{
		SessionID:         sessionID,
		TranscriptPath:    transcriptPath,
		StepFrom:          stepFrom,
		StepTo:            stepTo,
		MaxStepSeen:       maxStepSeen,
		FirstTS:           firstTS,
		LastTS:            lastTS,
		UserTurns:         userTurns,
		KeptSteps:         keptSteps,
		TotalUserChars:    totalUserChars,
		WorkspacesTouched: workspaces,
		NarrativeText:     narrative,
	}, nil
}

func isEditTool(name string) bool {
	switch name {
	case "edit_file", "write_file", "replace_file_content", "write_to_file":
		return true
	default:
		return false
	}
}

// ReadRawSteps reads compact raw turn lines (USER_INPUT, PLANNER_RESPONSE,
// ERROR_MESSAGE) within stepRange (e.g. "10..40", "12", or "" for all steps)
// using the streaming scanner. Used by `trace --raw`.
func ReadRawSteps(transcriptPath string, stepRange string, maxLines int) ([]string, error) {
	if maxLines <= 0 {
		maxLines = DefaultRawMaxLines
	}

	lo, hi, err := parseStepRange(stepRange)
	if err != nil {
		return nil, err
	}

	var out []string
	_, err = Scan(transcriptPath, lo-1, VisitorFunc(func(step Step) bool {
		if step.StepIndex < lo || step.StepIndex > hi {
			return true
		}
		switch step.Type {
		case "USER_INPUT", "PLANNER_RESPONSE", "ERROR_MESSAGE":
		default:
			return true
		}
		content := step.Content
		if content == "" {
			content = step.Error
		}
		content = strings.ReplaceAll(strings.TrimSpace(content), "\n", " ")
		if content == "" {
			return true
		}
		out = append(out, fmt.Sprintf("  [Step %d %s] %s", step.StepIndex, step.Type, truncateRunes(content, 240)))
		if len(out) >= maxLines {
			out = append(out, fmt.Sprintf("  ... (truncated at %d steps; inspect %s)", maxLines, transcriptPath))
			return false
		}
		return true
	}))
	if err != nil {
		return nil, err
	}

	return out, nil
}

func parseStepRange(stepRange string) (lo, hi int, err error) {
	trimmed := strings.TrimSpace(stepRange)
	if trimmed == "" {
		return 0, math.MaxInt, nil
	}
	if m := stepRangeRe.FindStringSubmatch(trimmed); m != nil {
		lo, err = strconv.Atoi(m[1])
		if err != nil {
			return 0, 0, fmt.Errorf("invalid step range %q: %w", stepRange, err)
		}
		hi, err = strconv.Atoi(m[2])
		if err != nil {
			return 0, 0, fmt.Errorf("invalid step range %q: %w", stepRange, err)
		}
		if lo > hi {
			return 0, 0, fmt.Errorf("invalid step range %q: start %d > end %d", stepRange, lo, hi)
		}
		return lo, hi, nil
	}
	if m := singleStepRe.FindStringSubmatch(trimmed); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return 0, 0, fmt.Errorf("invalid step range %q: %w", stepRange, err)
		}
		return n, n, nil
	}
	return 0, 0, fmt.Errorf("invalid step range %q: expected 'lo..hi' or 'n'", stepRange)
}
