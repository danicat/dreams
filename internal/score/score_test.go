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

package score_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/danicat/dreams/internal/okf"
	"github.com/danicat/dreams/internal/score"
)

func d(year, month, day int) time.Time {
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

func TestDecayLossForDays(t *testing.T) {
	want := []int{0, 1, 3, 7, 15, 31, 63, 127, 255}
	for days, w := range want {
		if got := score.DecayLossForDays(days); got != w {
			t.Errorf("DecayLossForDays(%d) = %d, want %d", days, got, w)
		}
	}
	if got := score.DecayLossForDays(-5); got != 0 {
		t.Errorf("DecayLossForDays(-5) = %d, want 0", got)
	}
	if got := score.DecayLossForDays(12); got != score.ScoreCap {
		t.Errorf("DecayLossForDays(12) = %d, want %d", got, score.ScoreCap)
	}
	if got := score.DecayLossForDays(100); got != score.ScoreCap {
		t.Errorf("DecayLossForDays(100) = %d, want %d", got, score.ScoreCap)
	}
}

func TestComputeCapsAndFastExponentialDecay(t *testing.T) {
	// Empty events -> graveyard.
	empty := score.Compute(nil, d(2026, 11, 1))
	if empty.Score != 0 || empty.Lifecycle != score.LifecycleGraveyard || empty.LastSeen != nil {
		t.Errorf("empty result = %+v", empty)
	}

	// Per-(day, territory) deduplication blocks single-repo swarm burst inflation (35 pts max).
	burst := make([]score.Event, 5)
	for i := range burst {
		burst[i] = score.Event{
			EpisodeID:    fmt.Sprintf("20261101_sess%d_s0-10", i),
			ObservedDate: d(2026, 11, 1),
			Evidence:     "direct",
			Territory:    "alpha",
		}
	}
	resBurst := score.Compute(burst, d(2026, 11, 1))
	if resBurst.Score != 35 || resBurst.Lifecycle != score.LifecycleDraft {
		t.Errorf("burst = %+v, want score=35 draft", resBurst)
	}

	// Cross-repo proof across 2+ distinct territories on the same day reaches active (capped at MaxDailyGain).
	crossDay := []score.Event{
		{EpisodeID: "20261101_s1_s0-10", ObservedDate: d(2026, 11, 1), Evidence: "direct", Territory: "alpha"},
		{EpisodeID: "20261101_s2_s0-10", ObservedDate: d(2026, 11, 1), Evidence: "direct", Territory: "beta"},
	}
	resCross := score.Compute(crossDay, d(2026, 11, 1))
	if resCross.Score != score.MaxDailyGain || resCross.Lifecycle != score.LifecycleActive || resCross.DistinctTerritories != 2 {
		t.Errorf("crossDay = %+v, want score=%d active terr=2", resCross, score.MaxDailyGain)
	}

	// Multi-day reinforcement hits ScoreCap (200) and decays to 0 in 8 idle days.
	multi := make([]score.Event, 0, 7)
	for day := 1; day <= 7; day++ {
		terr := "beta"
		if day%2 == 1 {
			terr = "alpha"
		}
		multi = append(multi, score.Event{
			EpisodeID:    fmt.Sprintf("2026110%d_s%d_s0-20", day, day),
			ObservedDate: d(2026, 11, day),
			Evidence:     "direct",
			Territory:    terr,
		})
	}
	peak := score.Compute(multi, d(2026, 11, 7))
	if peak.Score != score.ScoreCap || peak.Lifecycle != score.LifecyclePromotionReady {
		t.Errorf("peak = %+v, want score=%d promotion_ready", peak, score.ScoreCap)
	}

	day7Idle := score.Compute(multi, d(2026, 11, 14))
	if day7Idle.Score <= 0 || day7Idle.DaysSinceLastSeen != 7 {
		t.Errorf("day7Idle = %+v, want score>0 days=7", day7Idle)
	}

	day8Idle := score.Compute(multi, d(2026, 11, 15))
	if day8Idle.Score != 0 || day8Idle.Lifecycle != score.LifecycleGraveyard || day8Idle.DaysSinceLastSeen != 8 {
		t.Errorf("day8Idle = %+v, want score=0 graveyard days=8", day8Idle)
	}

	// Disconfirmation on a subsequent day subtracts 40 pts (plus 1-day idle decay).
	disconf := append(append([]score.Event{}, multi...), score.Event{
		EpisodeID:    "20261108_pivot_s0-10",
		ObservedDate: d(2026, 11, 8),
		Evidence:     "direct",
		Territory:    "alpha",
		Disconfirmed: true,
	})
	resDis := score.Compute(disconf, d(2026, 11, 8))
	if resDis.Score != 159 {
		t.Errorf("disconf score = %d, want 159", resDis.Score)
	}
}

func TestSameDaySecondaryBeforeDirectCrossProjectBonus(t *testing.T) {
	// Day 1: alpha (direct, 35 pts).
	// Day 2: beta gets secondary (15) BEFORE direct (35) on the same day.
	// Expected Day 2: 35 - 1 (1-day decay) = 34; beta upgrades to 35 + 10 (cross-project bonus) = 45 -> total 79.
	// Must NOT lose the +10 bonus and must NOT double-count it.
	events := []score.Event{
		{EpisodeID: "20261101_a1", ObservedDate: d(2026, 11, 1), Evidence: "direct", Territory: "alpha"},
		{EpisodeID: "20261102_b1", ObservedDate: d(2026, 11, 2), Evidence: "secondary", Territory: "beta"},
		{EpisodeID: "20261102_b2", ObservedDate: d(2026, 11, 2), Evidence: "direct", Territory: "beta"},
	}
	res := score.Compute(events, d(2026, 11, 2))
	if res.Score != 79 {
		t.Errorf("score = %d, want 79", res.Score)
	}
	if res.DistinctTerritories != 2 || res.HighestEvidence != "direct" {
		t.Errorf("unexpected result: %+v", res)
	}
}

func TestTerritoryAliasDeduplicationAndOKFConversion(t *testing.T) {
	// "dream" and "dreams" canonicalize to the same territory and must deduplicate on the same day.
	raw := []okf.EvidenceEvent{
		{Episode: "20261105_s1", Date: "2026-11-05", Evidence: "direct", Territory: "dream", Takeaway: "Fix \u2014 clean."},
		{Episode: "20261105_s2", Date: "2026-11-05", Evidence: "direct", Territory: "dreams"},
	}
	evs := score.EventsFromOKF(raw, d(2026, 11, 5))
	res := score.Compute(evs, d(2026, 11, 5))
	if res.Score != 35 || res.DistinctTerritories != 1 {
		t.Errorf("alias dedup result = %+v, want score=35 terr=1", res)
	}

	back := score.ToOKFEvents(evs)
	if len(back) != 2 || back[0].Takeaway != "Fix, clean." {
		t.Errorf("ToOKFEvents = %+v", back)
	}
}
