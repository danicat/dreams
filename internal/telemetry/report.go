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

package telemetry

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/store"
)

// NamedCount pairs a label with its frequency.
type NamedCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// LayerReadRow summarizes reads and unique sessions for a single OKF layer.
type LayerReadRow struct {
	Layer          string `json:"layer"`
	Reads          int    `json:"reads"`
	UniqueSessions int    `json:"unique_sessions"`
}

// CardUsageRow summarizes impressions, reads, and pull rate for a card.
type CardUsageRow struct {
	Card              string   `json:"card"`
	Title             string   `json:"title"`
	Active            bool     `json:"active"`
	Impressions       int      `json:"impressions"`
	PulledImpressions int      `json:"pulled_impressions"`
	Reads             int      `json:"reads"`
	UniqueSessions    int      `json:"unique_sessions"`
	PullRatePct       *float64 `json:"pull_rate_pct"`
}

// ImpressionsSummary aggregates SessionStart hook injections.
type ImpressionsSummary struct {
	Total              int          `json:"total"`
	WithCards          int          `json:"with_cards"`
	TrackedSessions    int          `json:"tracked_sessions"`
	EngagedSessions    int          `json:"engaged_sessions"`
	SessionPullRatePct *float64     `json:"session_pull_rate_pct"`
	TopWorkspaces      []NamedCount `json:"top_workspaces"`
}

// ReadsSummary aggregates read_file / view_file card opens.
type ReadsSummary struct {
	Total          int            `json:"total"`
	Root           int            `json:"root"`
	Subagent       int            `json:"subagent"`
	UniqueSessions int            `json:"unique_sessions"`
	ByLayer        []LayerReadRow `json:"by_layer"`
}

// RecallSummary aggregates CLI/MCP recall queries.
type RecallSummary struct {
	Total          int            `json:"total"`
	Modes          map[string]int `json:"modes"`
	TopQueries     []NamedCount   `json:"top_queries"`
	ZeroHitQueries []NamedCount   `json:"zero_hit_queries"`
	TopTerritories []NamedCount   `json:"top_territories"`
}

// TraceSummary aggregates CLI/MCP trace lookups.
type TraceSummary struct {
	Total          int          `json:"total"`
	RawCount       int          `json:"raw_count"`
	TopTargets     []NamedCount `json:"top_targets"`
	MissingTargets []NamedCount `json:"missing_targets"`
}

// Summary holds the complete aggregated telemetry report.
type Summary struct {
	WindowDays    int                `json:"window_days"`
	TotalEvents   int                `json:"total_events"`
	Impressions   ImpressionsSummary `json:"impressions"`
	Reads         ReadsSummary       `json:"reads"`
	Cards         []CardUsageRow     `json:"cards"`
	UnpulledCards []CardUsageRow     `json:"unpulled_cards"`
	Recall        RecallSummary      `json:"recall"`
	Trace         TraceSummary       `json:"trace"`
}

// Summarize aggregates telemetry.jsonl events within the last `days` days
// (or all history when days <= 0), including atlas/, schemas/, and discoveries/.
func Summarize(root string, days int) (Summary, error) {
	events, err := Load(root)
	if err != nil {
		return Summary{}, err
	}
	if days > 0 {
		cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
		filtered := make([]Event, 0, len(events))
		for _, ev := range events {
			if ts, ok := parseEventTS(ev.TS); !ok || !ts.Before(cutoff) {
				filtered = append(filtered, ev)
			}
		}
		events = filtered
	}

	var (
		injections          int
		scopedInjections    int
		injectedSIDs        = make(map[string]struct{})
		cardImpressions     = make(map[string]int)
		cardInjectedSIDs    = make(map[string]map[string]struct{})
		workspaceImps       = make(map[string]int)
		totalReads          int
		rootReads           int
		subagentReads       int
		readingSIDs         = make(map[string]struct{})
		rootReadingSIDs     = make(map[string]struct{})
		layerReads          = make(map[string]int)
		layerSessions       = make(map[string]map[string]struct{})
		cardReads           = make(map[string]int)
		cardSessions        = make(map[string]map[string]struct{})
		cardRootSessions    = make(map[string]map[string]struct{})
		recallTotal         int
		recallModes         = make(map[string]int)
		recallQueries       = make(map[string]int)
		zeroHitQueries      = make(map[string]int)
		recallTerritories   = make(map[string]int)
		traceTotal          int
		traceRaw            int
		traceTargets        = make(map[string]int)
		missingTraceTargets = make(map[string]int)
	)

	addToSetMap := func(m map[string]map[string]struct{}, k, v string) {
		if m[k] == nil {
			m[k] = make(map[string]struct{})
		}
		m[k][v] = struct{}{}
	}

	type sessionReadKey struct {
		sid    string
		target string
	}
	seenSessionReads := make(map[sessionReadKey]struct{})

	for _, ev := range events {
		sid := ev.SessionID
		switch ev.Event {
		case "inject":
			injections++
			if sid != "" {
				injectedSIDs[sid] = struct{}{}
			}
			if ws := strings.TrimSpace(ev.Workspace); ws != "" {
				workspaceImps[ws]++
			}
			offeredSet := make(map[string]struct{})
			for _, c := range ev.AtlasOffered {
				if c != "" {
					offeredSet[c] = struct{}{}
				}
			}
			for _, c := range ev.InsightsOffered {
				if c != "" {
					offeredSet[c] = struct{}{}
				}
			}
			if len(offeredSet) > 0 {
				scopedInjections++
			}
			for c := range offeredSet {
				cardImpressions[c]++
				if sid != "" {
					addToSetMap(cardInjectedSIDs, c, sid)
				}
			}

		case "read":
			target := ev.Target
			layer := ev.Layer
			if layer == "" {
				layer = classifyRelPath(target)
			}
			if !isActiveMemoryLayer(layer) {
				continue
			}
			if sid != "" && target != "" {
				key := sessionReadKey{sid: sid, target: target}
				if _, dup := seenSessionReads[key]; dup {
					continue
				}
				seenSessionReads[key] = struct{}{}
			}
			totalReads++
			actor := ev.Actor
			if actor == "" {
				actor = "root"
			}
			if actor == "subagent" {
				subagentReads++
			} else {
				rootReads++
				if sid != "" {
					rootReadingSIDs[sid] = struct{}{}
					if target != "" {
						addToSetMap(cardRootSessions, target, sid)
					}
				}
			}
			if sid != "" {
				readingSIDs[sid] = struct{}{}
				addToSetMap(layerSessions, layer, sid)
			}
			layerReads[layer]++
			if target != "" {
				cardReads[target]++
				if sid != "" {
					addToSetMap(cardSessions, target, sid)
				}
			}

		case "recall":
			recallTotal++
			mode := ev.Mode
			if mode == "" {
				mode = "query"
			}
			recallModes[mode]++
			q := strings.TrimSpace(ev.Query)
			terr := strings.TrimSpace(ev.Territory)
			if mode == "query" && q != "" {
				recallQueries[q]++
				if ev.Hits == 0 {
					zeroHitQueries[q]++
				}
			} else if mode == "territory" && terr != "" {
				recallTerritories[terr]++
			}

		case "trace":
			traceTotal++
			if ev.Raw {
				traceRaw++
			}
			tgt := strings.TrimSpace(ev.Target)
			if tgt != "" {
				found := true
				if ev.Found != nil {
					found = *ev.Found
				}
				if found {
					traceTargets[tgt]++
				} else {
					missingTraceTargets[tgt]++
				}
			}
		}
	}

	activeCards := make(map[string]string)
	for _, layer := range []string{"atlas", "insights"} {
		docs, err := store.ListDocs(filepath.Join(root, layer))
		if err != nil {
			return Summary{}, err
		}
		for _, doc := range docs {
			if doc.Meta.Status == "active" {
				title := doc.Meta.Title
				if title == "" {
					title = doc.Slug
				}
				activeCards[layer+"/"+doc.Name] = title
			}
		}
	}

	trackedSet := make(map[string]struct{})
	for k := range activeCards {
		trackedSet[k] = struct{}{}
	}
	for k := range cardImpressions {
		if isTrackedCard(k) {
			trackedSet[k] = struct{}{}
		}
	}
	for k := range cardReads {
		if isTrackedCard(k) {
			trackedSet[k] = struct{}{}
		}
	}

	tracked := make([]string, 0, len(trackedSet))
	for k := range trackedSet {
		tracked = append(tracked, k)
	}
	sort.Strings(tracked)

	cardRows := make([]CardUsageRow, 0, len(tracked))
	for _, rel := range tracked {
		imp := cardImpressions[rel]
		rds := cardReads[rel]
		if imp == 0 && rds == 0 {
			continue
		}
		title, isActive := activeCards[rel]
		if title == "" {
			title = strings.TrimSuffix(filepath.Base(rel), ".md")
		}
		var pulled int
		var pullPct *float64
		if injSIDs := cardInjectedSIDs[rel]; len(injSIDs) > 0 {
			pulled = setIntersectionCount(injSIDs, cardRootSessions[rel])
			pct := round1(100.0 * float64(pulled) / float64(len(injSIDs)))
			pullPct = &pct
		}
		cardRows = append(cardRows, CardUsageRow{
			Card:              rel,
			Title:             title,
			Active:            isActive,
			Impressions:       imp,
			PulledImpressions: pulled,
			Reads:             rds,
			UniqueSessions:    len(cardSessions[rel]),
			PullRatePct:       pullPct,
		})
	}
	sort.Slice(cardRows, func(i, j int) bool {
		if cardRows[i].Reads != cardRows[j].Reads {
			return cardRows[i].Reads > cardRows[j].Reads
		}
		if cardRows[i].Impressions != cardRows[j].Impressions {
			return cardRows[i].Impressions > cardRows[j].Impressions
		}
		return cardRows[i].Card < cardRows[j].Card
	})

	var unpulled []CardUsageRow
	for _, r := range cardRows {
		if r.Active && r.Impressions >= 2 && r.PulledImpressions == 0 && r.Reads == 0 {
			unpulled = append(unpulled, r)
		}
	}

	engaged := setIntersectionCount(injectedSIDs, rootReadingSIDs)
	var sessionPullPct *float64
	if len(injectedSIDs) > 0 {
		pct := round1(100.0 * float64(engaged) / float64(len(injectedSIDs)))
		sessionPullPct = &pct
	}

	byLayer := make([]LayerReadRow, 0, len(layerReads))
	for k, v := range layerReads {
		byLayer = append(byLayer, LayerReadRow{
			Layer:          k,
			Reads:          v,
			UniqueSessions: len(layerSessions[k]),
		})
	}
	sort.Slice(byLayer, func(i, j int) bool {
		if byLayer[i].Reads != byLayer[j].Reads {
			return byLayer[i].Reads > byLayer[j].Reads
		}
		return byLayer[i].Layer < byLayer[j].Layer
	})

	return Summary{
		WindowDays:  days,
		TotalEvents: len(events),
		Impressions: ImpressionsSummary{
			Total:              injections,
			WithCards:          scopedInjections,
			TrackedSessions:    len(injectedSIDs),
			EngagedSessions:    engaged,
			SessionPullRatePct: sessionPullPct,
			TopWorkspaces:      topN(workspaceImps, 10),
		},
		Reads: ReadsSummary{
			Total:          totalReads,
			Root:           rootReads,
			Subagent:       subagentReads,
			UniqueSessions: len(readingSIDs),
			ByLayer:        byLayer,
		},
		Cards:         cardRows,
		UnpulledCards: unpulled,
		Recall: RecallSummary{
			Total:          recallTotal,
			Modes:          recallModes,
			TopQueries:     topN(recallQueries, 10),
			ZeroHitQueries: topN(zeroHitQueries, 10),
			TopTerritories: topN(recallTerritories, 10),
		},
		Trace: TraceSummary{
			Total:          traceTotal,
			RawCount:       traceRaw,
			TopTargets:     topN(traceTargets, 10),
			MissingTargets: topN(missingTraceTargets, 10),
		},
	}, nil
}

// FormatReport renders Summary as a concise Markdown telemetry report.
func FormatReport(s Summary) string {
	win := "all recorded history"
	if s.WindowDays > 0 {
		win = fmt.Sprintf("last %d day(s)", s.WindowDays)
	}
	pullStr := ""
	if s.Impressions.SessionPullRatePct != nil {
		pullStr = fmt.Sprintf(
			" (%d/%d injected sessions pulled cards, %.1f%%)",
			s.Impressions.EngagedSessions,
			s.Impressions.TrackedSessions,
			*s.Impressions.SessionPullRatePct,
		)
	}

	lines := []string{
		fmt.Sprintf("# Dream Telemetry (%s)", win),
		"",
		"## Overview",
		fmt.Sprintf("- **SessionStart Impressions**: %d (%d workspace-matched)%s", s.Impressions.Total, s.Impressions.WithCards, pullStr),
		fmt.Sprintf("- **Memory Card Reads (`read_file`)**: %d across %d session(s) (`%d` root, `%d` subagent)", s.Reads.Total, s.Reads.UniqueSessions, s.Reads.Root, s.Reads.Subagent),
		fmt.Sprintf("- **CLI `recall` Searches**: %d (`%d` distinct zero-hit queries)", s.Recall.Total, len(s.Recall.ZeroHitQueries)),
		fmt.Sprintf("- **CLI `trace` Lookups**: %d (`%d` with `--raw`)", s.Trace.Total, s.Trace.RawCount),
	}

	if len(s.Reads.ByLayer) > 0 {
		lines = append(lines, "", "## Reads by Layer", "", "| Layer | Reads | Unique Sessions |", "|---|---:|---:|")
		for _, row := range s.Reads.ByLayer {
			lines = append(lines, fmt.Sprintf("| `%s` | %d | %d |", row.Layer, row.Reads, row.UniqueSessions))
		}
	}

	if len(s.Cards) > 0 {
		lines = append(lines,
			"",
			"## Atlas and Insight Usage (Top 15)",
			"",
			"| Card | Impressions | Reads | Sessions | Pull Rate |",
			"|---|---:|---:|---:|---:|",
		)
		limit := min(15, len(s.Cards))
		for _, row := range s.Cards[:limit] {
			rate := "organic"
			if row.PullRatePct != nil {
				rate = fmt.Sprintf("%.1f%%", *row.PullRatePct)
			}
			lines = append(lines, fmt.Sprintf("| `%s` | %d | %d | %d | %s |", row.Card, row.Impressions, row.Reads, row.UniqueSessions, rate))
		}
	}

	if len(s.UnpulledCards) > 0 {
		lines = append(lines, "", "## Offered But Unread (`>= 2` impressions, `0` reads)")
		for _, row := range s.UnpulledCards {
			lines = append(lines, fmt.Sprintf("- `%s` (%d impressions, 0 reads): check `when_to_read` trigger or prune.", row.Card, row.Impressions))
		}
	}

	if len(s.Recall.TopQueries) > 0 || len(s.Recall.TopTerritories) > 0 || len(s.Recall.ZeroHitQueries) > 0 {
		lines = append(lines, "", "## CLI Search Intent (`dreams recall`)")
		if len(s.Recall.TopTerritories) > 0 {
			lines = append(lines, "- **Territories**: "+formatCounts(s.Recall.TopTerritories))
		}
		if len(s.Recall.TopQueries) > 0 {
			lines = append(lines, "- **Queries**: "+formatCounts(s.Recall.TopQueries))
		}
		if len(s.Recall.ZeroHitQueries) > 0 {
			lines = append(lines, "- **Zero-Hit Misses**: "+formatCounts(s.Recall.ZeroHitQueries))
		}
	}

	if len(s.Trace.TopTargets) > 0 || len(s.Trace.MissingTargets) > 0 {
		lines = append(lines, "", "## Provenance Traces (`dreams trace`)")
		if len(s.Trace.TopTargets) > 0 {
			lines = append(lines, "- **Targets**: "+formatCounts(s.Trace.TopTargets))
		}
		if len(s.Trace.MissingTargets) > 0 {
			lines = append(lines, "- **Missing Targets**: "+formatCounts(s.Trace.MissingTargets))
		}
	}

	return strings.Join(lines, "\n")
}

func isActiveMemoryLayer(layer string) bool {
	return layer == "atlas" || layer == "insights"
}

func isTrackedCard(k string) bool {
	if strings.HasSuffix(k, "/index.md") {
		return false
	}
	return strings.HasPrefix(k, "atlas/") || strings.HasPrefix(k, "insights/")
}

func parseEventTS(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func setIntersectionCount(a, b map[string]struct{}) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	n := 0
	for k := range a {
		if _, ok := b[k]; ok {
			n++
		}
	}
	return n
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func topN(counts map[string]int, limit int) []NamedCount {
	if len(counts) == 0 {
		return nil
	}
	out := make([]NamedCount, 0, len(counts))
	for k, v := range counts {
		out = append(out, NamedCount{Name: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func formatCounts(items []NamedCount) string {
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = fmt.Sprintf("`%s` (%d)", it.Name, it.Count)
	}
	return strings.Join(parts, ", ")
}
