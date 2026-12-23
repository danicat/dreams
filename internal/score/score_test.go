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

func TestScoreBoundariesAndLifecycleThresholds(t *testing.T) {
	// DecayLossForDays exact boundaries around 0 and 12.
	if got := score.DecayLossForDays(-1); got != 0 {
		t.Errorf("DecayLossForDays(-1) = %d, want 0", got)
	}
	if got := score.DecayLossForDays(11); got != (1<<11)-1 {
		t.Errorf("DecayLossForDays(11) = %d, want %d", got, (1<<11)-1)
	}
	if got := score.EvidencePoints("secondary"); got != score.Secondary {
		t.Errorf("EvidencePoints(secondary) = %d, want %d", got, score.Secondary)
	}
	if got := score.EvidencePoints("direct"); got != score.Direct {
		t.Errorf("EvidencePoints(direct) = %d, want %d", got, score.Direct)
	}

	// Future events after asOf are ignored; secondary-only keeps HighestEvidence="secondary".
	secOnly := score.Compute([]score.Event{
		{EpisodeID: "20261101_s1", ObservedDate: d(2026, 11, 1), Evidence: "secondary", Territory: "alpha"},
		{EpisodeID: "20261105_future", ObservedDate: d(2026, 11, 5), Evidence: "direct", Territory: "beta"},
	}, d(2026, 11, 1))
	if secOnly.Score != 15 || secOnly.Lifecycle != score.LifecycleDraft || secOnly.HighestEvidence != "secondary" || secOnly.DistinctTerritories != 1 {
		t.Errorf("secOnly = %+v, want score=15 draft secondary terr=1", secOnly)
	}

	// Exact ActiveThreshold boundary: 49 -> draft, 50 -> active.
	// 49: Day 1 alpha direct (35), Day 2 (-1 -> 34) + alpha secondary (15) = 49.
	res49 := score.Compute([]score.Event{
		{EpisodeID: "20261102_b", ObservedDate: d(2026, 11, 2), Evidence: "secondary", Territory: "alpha"},
		{EpisodeID: "20261101_a", ObservedDate: d(2026, 11, 1), Evidence: "direct", Territory: "alpha"},
	}, d(2026, 11, 2))
	if res49.Score != 49 || res49.Lifecycle != score.LifecycleDraft {
		t.Errorf("res49 = %+v, want score=49 draft", res49)
	}
	// 50: Day 1 unscoped direct (35) + first named territory alpha secondary (15, no cross bonus) = 50.
	res50 := score.Compute([]score.Event{
		{EpisodeID: "20261101_u", ObservedDate: d(2026, 11, 1), Evidence: "direct", Territory: ""},
		{EpisodeID: "20261101_a", ObservedDate: d(2026, 11, 1), Evidence: "secondary", Territory: "alpha"},
	}, d(2026, 11, 1))
	if res50.Score != 50 || res50.Lifecycle != score.LifecycleActive || res50.DistinctTerritories != 1 {
		t.Errorf("res50 = %+v, want score=50 active terr=1", res50)
	}

	// Exact PromotionThreshold boundary: 99 -> active, 100 -> promotion_ready.
	// 99: Day 1 unscoped direct (35) + alpha secondary (15) = 50; Day 2 (-1 -> 49) + unscoped direct (35) + alpha secondary (15) = 99.
	res99 := score.Compute([]score.Event{
		{EpisodeID: "20261101_u", ObservedDate: d(2026, 11, 1), Evidence: "direct", Territory: ""},
		{EpisodeID: "20261101_a", ObservedDate: d(2026, 11, 1), Evidence: "secondary", Territory: "alpha"},
		{EpisodeID: "20261102_u", ObservedDate: d(2026, 11, 2), Evidence: "direct", Territory: ""},
		{EpisodeID: "20261102_a", ObservedDate: d(2026, 11, 2), Evidence: "secondary", Territory: "alpha"},
	}, d(2026, 11, 2))
	if res99.Score != 99 || res99.Lifecycle != score.LifecycleActive {
		t.Errorf("res99 = %+v, want score=99 active", res99)
	}
	// 100: Day 1 alpha direct (35) + beta direct (35) -> capped at 60;
	// Day 5 (+4 idle days, -15 -> 45) + alpha secondary (15) + beta secondary (15) + gamma secondary (15) + bonus (10) = 100.
	res100 := score.Compute([]score.Event{
		{EpisodeID: "20261101_a", ObservedDate: d(2026, 11, 1), Evidence: "direct", Territory: "alpha"},
		{EpisodeID: "20261101_b", ObservedDate: d(2026, 11, 1), Evidence: "direct", Territory: "beta"},
		{EpisodeID: "20261105_a", ObservedDate: d(2026, 11, 5), Evidence: "secondary", Territory: "alpha"},
		{EpisodeID: "20261105_b", ObservedDate: d(2026, 11, 5), Evidence: "secondary", Territory: "beta"},
		{EpisodeID: "20261105_c", ObservedDate: d(2026, 11, 5), Evidence: "secondary", Territory: "gamma"},
	}, d(2026, 11, 5))
	if res100.Score != 100 || res100.Lifecycle != score.LifecyclePromotionReady || res100.DistinctTerritories != 3 {
		t.Errorf("res100 = %+v, want score=100 promotion_ready terr=3", res100)
	}

	// Disconfirmation clamps score at 0 rather than negative.
	clamped := score.Compute([]score.Event{
		{EpisodeID: "20261101_a", ObservedDate: d(2026, 11, 1), Evidence: "secondary", Territory: "alpha"},
		{EpisodeID: "20261101_d", ObservedDate: d(2026, 11, 1), Evidence: "direct", Territory: "alpha", Disconfirmed: true},
	}, d(2026, 11, 1))
	if clamped.Score != 0 || clamped.Lifecycle != score.LifecycleGraveyard {
		t.Errorf("clamped = %+v, want score=0 graveyard", clamped)
	}

	// EventsFromOKF skips empty episodes and falls back to EpisodeDateFromID on short/bad dates;
	// ToOKFEvents sorts chronologically and breaks same-day ties by EpisodeID.
	fb := d(2026, 12, 1)
	converted := score.EventsFromOKF([]okf.EvidenceEvent{
		{Episode: "  ", Date: "2026-11-01", Evidence: "direct"},
		{Episode: "20261103_ep_z", Date: "bad", Evidence: "secondary", Territory: "alpha"},
		{Episode: "20261103_ep_a", Date: "2026-11-03T12:00:00Z", Evidence: "direct", Territory: "alpha"},
		{Episode: "no_date_ep", Date: "short", Evidence: "direct", Territory: "beta"},
	}, fb)
	if len(converted) != 3 {
		t.Fatalf("EventsFromOKF len = %d, want 3", len(converted))
	}
	okfBack := score.ToOKFEvents(converted)
	if len(okfBack) != 3 || okfBack[0].Episode != "20261103_ep_a" || okfBack[1].Episode != "20261103_ep_z" || okfBack[2].Episode != "no_date_ep" || okfBack[2].Date != "2026-12-01" {
		t.Errorf("ToOKFEvents order/dates = %+v", okfBack)
	}
}
