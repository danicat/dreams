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

// Package score implements deterministic integer evidence scoring and 8-day
// exponential decay for Dreams schema cards.
package score

import (
	"sort"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/okf"
)

// Scoring constants matching Dreams OKF v0.3 rules.
const (
	Direct             = 35
	Secondary          = 15
	CrossProjectBonus  = 10
	MaxDailyGain       = 60
	ScoreCap           = 200
	DisconfirmPenalty  = 40
	ActiveThreshold    = 50
	PromotionThreshold = 100
)

// Lifecycle states derived from a schema's current integer score.
const (
	LifecycleGraveyard      = "graveyard"
	LifecycleDraft          = "draft"
	LifecycleActive         = "active"
	LifecyclePromotionReady = "promotion_ready"
)

// Event represents a single dated evidence observation for a schema.
type Event struct {
	EpisodeID    string
	ObservedDate time.Time
	Evidence     string
	Territory    string
	Disconfirmed bool
	Takeaway     string
}

// Result summarizes the computed score, lifecycle, and recency of a schema.
type Result struct {
	Score               int
	Lifecycle           string
	HighestEvidence     string
	DistinctTerritories int
	LastSeen            *time.Time
	DaysSinceLastSeen   int
}

// DecayLossForDays returns the cumulative integer decay over idleDays:
// 1, 3, 7, 15, 31, 63, 127, 255 for days 1..8, capped at ScoreCap for >=12 days.
func DecayLossForDays(idleDays int) int {
	if idleDays <= 0 {
		return 0
	}
	if idleDays >= 12 {
		return ScoreCap
	}
	return (1 << idleDays) - 1
}

// EvidencePoints returns the base point value for a normalized evidence level.
func EvidencePoints(level string) int {
	if okf.NormalizeEvidence(level, "direct") == "direct" {
		return Direct
	}
	return Secondary
}

// Compute evaluates bounded integer evidence scoring with per-(day, territory)
// deduplication, per-day gain cap, cross-project bonus, disconfirmation
// penalties, and fast exponential decay as of asOf.
func Compute(events []Event, asOf time.Time) Result {
	refDate := utcDate(asOf)

	valid := make([]Event, 0, len(events))
	for _, ev := range events {
		d := utcDate(ev.ObservedDate)
		if !d.After(refDate) {
			ev.ObservedDate = d
			valid = append(valid, ev)
		}
	}
	if len(valid) == 0 {
		return Result{
			Score:           0,
			Lifecycle:       LifecycleGraveyard,
			HighestEvidence: "secondary",
		}
	}

	sort.Slice(valid, func(i, j int) bool {
		if !valid[i].ObservedDate.Equal(valid[j].ObservedDate) {
			return valid[i].ObservedDate.Before(valid[j].ObservedDate)
		}
		return valid[i].EpisodeID < valid[j].EpisodeID
	})

	score := 0
	var prevDate *time.Time
	seenTerritories := make(map[string]struct{})
	bestEvidence := "secondary"

	for i := 0; i < len(valid); {
		obsDay := valid[i].ObservedDate
		j := i + 1
		for j < len(valid) && valid[j].ObservedDate.Equal(obsDay) {
			j++
		}
		dayEvents := valid[i:j]
		i = j

		if prevDate != nil {
			gap := daysBetween(*prevDate, obsDay)
			score = max(0, score-DecayLossForDays(gap))
		}

		dayPenalty := 0
		dayTerrBest := make(map[string]int)
		dayTerrBonus := make(map[string]bool)

		for _, ev := range dayEvents {
			evLevel := okf.NormalizeEvidence(ev.Evidence, "direct")
			if evLevel == "direct" {
				bestEvidence = "direct"
			}
			if ev.Disconfirmed {
				dayPenalty += DisconfirmPenalty
				continue
			}

			terrTrim := strings.TrimSpace(ev.Territory)
			famKey := "_unscoped"
			if terrTrim != "" {
				famKey = okf.CanonicalizeTerritory(terrTrim)
			}
			pts := EvidencePoints(evLevel)
			if pts > dayTerrBest[famKey] {
				dayTerrBest[famKey] = pts
			}
			if terrTrim != "" {
				if _, seen := seenTerritories[famKey]; !seen {
					if len(seenTerritories) > 0 {
						dayTerrBonus[famKey] = true
					}
					seenTerritories[famKey] = struct{}{}
				}
			}
		}

		dayGain := 0
		for fam, pts := range dayTerrBest {
			dayGain += pts
			if dayTerrBonus[fam] {
				dayGain += CrossProjectBonus
			}
		}
		if dayGain > MaxDailyGain {
			dayGain = MaxDailyGain
		}
		score = min(ScoreCap, max(0, score+dayGain-dayPenalty))
		d := obsDay
		prevDate = &d
	}

	tailDays := daysBetween(*prevDate, refDate)
	score = max(0, score-DecayLossForDays(tailDays))

	var lifecycle string
	switch {
	case score <= 0:
		lifecycle = LifecycleGraveyard
	case score < ActiveThreshold:
		lifecycle = LifecycleDraft
	case score < PromotionThreshold:
		lifecycle = LifecycleActive
	default:
		lifecycle = LifecyclePromotionReady
	}

	return Result{
		Score:               score,
		Lifecycle:           lifecycle,
		HighestEvidence:     bestEvidence,
		DistinctTerritories: len(seenTerritories),
		LastSeen:            prevDate,
		DaysSinceLastSeen:   tailDays,
	}
}

// EventsFromOKF converts OKF frontmatter EvidenceEvents into score.Events.
func EventsFromOKF(raw []okf.EvidenceEvent, fallback time.Time) []Event {
	out := make([]Event, 0, len(raw))
	for _, item := range raw {
		eid := strings.TrimSpace(item.Episode)
		if eid == "" {
			continue
		}
		var obsDate time.Time
		if len(item.Date) >= 10 {
			if parsed, err := time.Parse("2006-01-02", item.Date[:10]); err == nil {
				obsDate = parsed.UTC()
			}
		}
		if obsDate.IsZero() {
			obsDate = okf.EpisodeDateFromID(eid, fallback)
		}
		out = append(out, Event{
			EpisodeID:    eid,
			ObservedDate: utcDate(obsDate),
			Evidence:     okf.NormalizeEvidence(item.Evidence, "direct"),
			Territory:    strings.TrimSpace(item.Territory),
			Disconfirmed: item.Disconfirmed,
			Takeaway:     strings.TrimSpace(item.Takeaway),
		})
	}
	return out
}

// ToOKFEvents sorts score.Events chronologically and converts them back to
// OKF frontmatter EvidenceEvents with sanitized takeaways.
func ToOKFEvents(events []Event) []okf.EvidenceEvent {
	ordered := make([]Event, len(events))
	copy(ordered, events)
	sort.Slice(ordered, func(i, j int) bool {
		di, dj := utcDate(ordered[i].ObservedDate), utcDate(ordered[j].ObservedDate)
		if !di.Equal(dj) {
			return di.Before(dj)
		}
		return ordered[i].EpisodeID < ordered[j].EpisodeID
	})
	out := make([]okf.EvidenceEvent, 0, len(ordered))
	for _, ev := range ordered {
		out = append(out, okf.EvidenceEvent{
			Episode:      ev.EpisodeID,
			Date:         utcDate(ev.ObservedDate).Format("2006-01-02"),
			Evidence:     okf.NormalizeEvidence(ev.Evidence, "direct"),
			Territory:    ev.Territory,
			Disconfirmed: ev.Disconfirmed,
			Takeaway:     okf.SanitizeProse(ev.Takeaway),
		})
	}
	return out
}

func utcDate(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

func daysBetween(earlier, later time.Time) int {
	diff := int(later.Sub(earlier) / (24 * time.Hour))
	if diff < 0 {
		return 0
	}
	return diff
}
