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

// Package okf implements OKF v0.3 YAML frontmatter parsing, serialization,
// typed card metadata, and text/path hygiene helpers for Dreams.
package okf

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Version is the OKF bundle schema version produced by Dreams.
const Version = "0.3"

// Layers are the canonical subdirectories in an OKF Dreams bundle.
var Layers = []string{
	"episodes",
	"atlas",
	"insights",
	"graveyard",
	"promotions",
}

// GeneratedInfo records when and by what component a card or index was generated.
type GeneratedInfo struct {
	At string `yaml:"at,omitempty" json:"at,omitempty"`
	By string `yaml:"by,omitempty" json:"by,omitempty"`
}

// EpisodeSource records raw transcript provenance for an episode card.
type EpisodeSource struct {
	ID         string `yaml:"id" json:"id"`
	Steps      string `yaml:"steps" json:"steps"`
	Transcript string `yaml:"transcript" json:"transcript"`
}

// ExternalSource records a cited external URL for an open-box discovery card.
type ExternalSource struct {
	URL         string `yaml:"url" json:"url"`
	Title       string `yaml:"title,omitempty" json:"title,omitempty"`
	Tier        string `yaml:"tier,omitempty" json:"tier,omitempty"`
	RetrievedAt string `yaml:"retrieved_at,omitempty" json:"retrieved_at,omitempty"`
}

// EvidenceEvent records a single dated observation backing a schema card.
type EvidenceEvent struct {
	Episode      string `yaml:"episode" json:"episode"`
	Date         string `yaml:"date" json:"date"`
	Evidence     string `yaml:"evidence" json:"evidence"`
	Territory    string `yaml:"territory" json:"territory"`
	Disconfirmed bool   `yaml:"disconfirmed,omitempty" json:"disconfirmed,omitempty"`
	Takeaway     string `yaml:"takeaway,omitempty" json:"takeaway,omitempty"`
}

// UnmarshalYAML accepts both canonical keys (episode, evidence) and legacy keys
// (episode_id, tier) from older OKF cards.
func (e *EvidenceEvent) UnmarshalYAML(value *yaml.Node) error {
	type rawEvent struct {
		Episode      string `yaml:"episode"`
		EpisodeID    string `yaml:"episode_id"`
		Date         string `yaml:"date"`
		Evidence     string `yaml:"evidence"`
		Tier         string `yaml:"tier"`
		Territory    string `yaml:"territory"`
		Disconfirmed bool   `yaml:"disconfirmed"`
		Takeaway     string `yaml:"takeaway"`
	}
	var raw rawEvent
	if err := value.Decode(&raw); err != nil {
		return err
	}
	ep := strings.TrimSpace(raw.Episode)
	if ep == "" {
		ep = strings.TrimSpace(raw.EpisodeID)
	}
	ev := strings.TrimSpace(raw.Evidence)
	if ev == "" {
		ev = strings.TrimSpace(raw.Tier)
	}
	e.Episode = ep
	e.Date = strings.TrimSpace(raw.Date)
	e.Evidence = NormalizeEvidence(ev, "direct")
	e.Territory = strings.TrimSpace(raw.Territory)
	e.Disconfirmed = raw.Disconfirmed
	e.Takeaway = strings.TrimSpace(raw.Takeaway)
	return nil
}

// PromotionNote is a lightweight advisory note attached to schemas that reach
// the promotion threshold (>=100 pts). It intentionally omits any multi-state
// lifecycle state machine.
type PromotionNote struct {
	Title          string `yaml:"title,omitempty" json:"title,omitempty"`
	TargetType     string `yaml:"target_type,omitempty" json:"target_type,omitempty"`
	TargetLocation string `yaml:"target_location,omitempty" json:"target_location,omitempty"`
	Rationale      string `yaml:"rationale,omitempty" json:"rationale,omitempty"`
	ProposedChange string `yaml:"proposed_change,omitempty" json:"proposed_change,omitempty"`
	Feasibility    string `yaml:"feasibility_check,omitempty" json:"feasibility_check,omitempty"`
	Dismissed      bool   `yaml:"dismissed,omitempty" json:"dismissed,omitempty"`
	DismissReason  string `yaml:"dismiss_reason,omitempty" json:"dismiss_reason,omitempty"`
	GraduatedAs    string `yaml:"graduated_as,omitempty" json:"graduated_as,omitempty"`
	NotedAt        string `yaml:"noted_at,omitempty" json:"noted_at,omitempty"`
}

// CardMeta holds the OKF v0.3 YAML frontmatter fields for episodes, atlas
// territories, insights (internal, external, or merged), graveyard cards, and
// index documents.
type CardMeta struct {
	Type             string           `yaml:"type,omitempty" json:"type,omitempty"`
	Origin           string           `yaml:"origin,omitempty" json:"origin,omitempty"`
	Title            string           `yaml:"title,omitempty" json:"title,omitempty"`
	Description      string           `yaml:"description,omitempty" json:"description,omitempty"`
	Status           string           `yaml:"status,omitempty" json:"status,omitempty"`
	OKFVersion       string           `yaml:"okf_version,omitempty" json:"okf_version,omitempty"`
	WhenToRead       string           `yaml:"when_to_read,omitempty" json:"when_to_read,omitempty"`
	Score            int              `yaml:"score,omitempty" json:"score,omitempty"`
	Evidence         string           `yaml:"evidence,omitempty" json:"evidence,omitempty"`
	Salience         string           `yaml:"salience,omitempty" json:"salience,omitempty"`
	Territories      []string         `yaml:"territories,omitempty" json:"territories,omitempty"`
	Tags             []string         `yaml:"tags,omitempty" json:"tags,omitempty"`
	Motifs           []string         `yaml:"motifs,omitempty" json:"motifs,omitempty"`
	WorkspaceMarkers []string         `yaml:"workspace_markers,omitempty" json:"workspace_markers,omitempty"`
	ADRTitles        []string         `yaml:"adr_titles,omitempty" json:"adr_titles,omitempty"`
	Sources          []string         `yaml:"-" json:"sources,omitempty"`
	EpisodeSources   []EpisodeSource  `yaml:"-" json:"episode_sources,omitempty"`
	EvidenceEvents   []EvidenceEvent  `yaml:"evidence_events,omitempty" json:"evidence_events,omitempty"`
	ExternalSources  []ExternalSource `yaml:"external_sources,omitempty" json:"external_sources,omitempty"`
	Promotion        *PromotionNote   `yaml:"promotion,omitempty" json:"promotion,omitempty"`
	Angle            string           `yaml:"angle,omitempty" json:"angle,omitempty"`
	Depth            string           `yaml:"depth,omitempty" json:"depth,omitempty"`
	ProofTier        string           `yaml:"proof_tier,omitempty" json:"proof_tier,omitempty"`
	Generated        *GeneratedInfo   `yaml:"generated,omitempty" json:"generated,omitempty"`
	RetiredAt        string           `yaml:"retired_at,omitempty" json:"retired_at,omitempty"`
	RetiredReason    string           `yaml:"retired_reason,omitempty" json:"retired_reason,omitempty"`
	RevivedAt        string           `yaml:"revived_at,omitempty" json:"revived_at,omitempty"`
	OriginalLayer    string           `yaml:"original_layer,omitempty" json:"original_layer,omitempty"`
}

// UnmarshalYAML handles polymorphic YAML "sources" (either []string for derived
// cards or []EpisodeSource for episode cards) and float-valued legacy scores.
func (c *CardMeta) UnmarshalYAML(value *yaml.Node) error {
	type cardAlias struct {
		Type             string           `yaml:"type"`
		Origin           string           `yaml:"origin"`
		Title            string           `yaml:"title"`
		Description      string           `yaml:"description"`
		Status           string           `yaml:"status"`
		OKFVersion       string           `yaml:"okf_version"`
		WhenToRead       string           `yaml:"when_to_read"`
		Score            yaml.Node        `yaml:"score"`
		Evidence         string           `yaml:"evidence"`
		Salience         string           `yaml:"salience"`
		Territories      []string         `yaml:"territories"`
		Tags             []string         `yaml:"tags"`
		Motifs           []string         `yaml:"motifs"`
		WorkspaceMarkers []string         `yaml:"workspace_markers"`
		ADRTitles        []string         `yaml:"adr_titles"`
		Sources          yaml.Node        `yaml:"sources"`
		EvidenceEvents   []EvidenceEvent  `yaml:"evidence_events"`
		ExternalSources  []ExternalSource `yaml:"external_sources"`
		Promotion        *PromotionNote   `yaml:"promotion"`
		Angle            string           `yaml:"angle"`
		Depth            string           `yaml:"depth"`
		ProofTier        string           `yaml:"proof_tier"`
		Generated        *GeneratedInfo   `yaml:"generated"`
		RetiredAt        string           `yaml:"retired_at"`
		RetiredReason    string           `yaml:"retired_reason"`
		RevivedAt        string           `yaml:"revived_at"`
		OriginalLayer    string           `yaml:"original_layer"`
	}
	var raw cardAlias
	if err := value.Decode(&raw); err != nil {
		return err
	}

	c.Type = raw.Type
	c.Origin = raw.Origin
	c.Title = raw.Title
	c.Description = raw.Description
	c.Status = raw.Status
	c.OKFVersion = raw.OKFVersion
	c.WhenToRead = raw.WhenToRead
	c.Evidence = raw.Evidence
	c.Salience = raw.Salience
	c.Territories = raw.Territories
	c.Tags = raw.Tags
	c.Motifs = raw.Motifs
	c.WorkspaceMarkers = raw.WorkspaceMarkers
	c.ADRTitles = raw.ADRTitles
	c.EvidenceEvents = raw.EvidenceEvents
	c.ExternalSources = raw.ExternalSources
	c.Promotion = raw.Promotion
	c.Angle = raw.Angle
	c.Depth = raw.Depth
	c.ProofTier = raw.ProofTier
	c.Generated = raw.Generated
	c.RetiredAt = raw.RetiredAt
	c.RetiredReason = raw.RetiredReason
	c.RevivedAt = raw.RevivedAt
	c.OriginalLayer = raw.OriginalLayer

	if raw.Score.Kind == yaml.ScalarNode && raw.Score.Value != "" {
		sc, err := parseFlexInt(raw.Score.Value)
		if err != nil {
			return fmt.Errorf("parse score %q: %w", raw.Score.Value, err)
		}
		c.Score = sc
	}

	if raw.Sources.Kind == yaml.SequenceNode && len(raw.Sources.Content) > 0 {
		switch raw.Sources.Content[0].Kind {
		case yaml.MappingNode:
			if err := raw.Sources.Decode(&c.EpisodeSources); err != nil {
				return fmt.Errorf("decode episode sources: %w", err)
			}
		default:
			if err := raw.Sources.Decode(&c.Sources); err != nil {
				return fmt.Errorf("decode string sources: %w", err)
			}
		}
	}
	return nil
}

// MarshalYAML emits either EpisodeSources or Sources under the YAML "sources" key.
func (c CardMeta) MarshalYAML() (any, error) {
	type cardOut struct {
		Type             string           `yaml:"type,omitempty"`
		Origin           string           `yaml:"origin,omitempty"`
		Title            string           `yaml:"title,omitempty"`
		Description      string           `yaml:"description,omitempty"`
		Status           string           `yaml:"status,omitempty"`
		OKFVersion       string           `yaml:"okf_version,omitempty"`
		WhenToRead       string           `yaml:"when_to_read,omitempty"`
		Score            int              `yaml:"score,omitempty"`
		Evidence         string           `yaml:"evidence,omitempty"`
		Salience         string           `yaml:"salience,omitempty"`
		Territories      []string         `yaml:"territories,omitempty"`
		Tags             []string         `yaml:"tags,omitempty"`
		Motifs           []string         `yaml:"motifs,omitempty"`
		WorkspaceMarkers []string         `yaml:"workspace_markers,omitempty"`
		ADRTitles        []string         `yaml:"adr_titles,omitempty"`
		Sources          any              `yaml:"sources,omitempty"`
		EvidenceEvents   []EvidenceEvent  `yaml:"evidence_events,omitempty"`
		ExternalSources  []ExternalSource `yaml:"external_sources,omitempty"`
		Promotion        *PromotionNote   `yaml:"promotion,omitempty"`
		Angle            string           `yaml:"angle,omitempty"`
		Depth            string           `yaml:"depth,omitempty"`
		ProofTier        string           `yaml:"proof_tier,omitempty"`
		Generated        *GeneratedInfo   `yaml:"generated,omitempty"`
		RetiredAt        string           `yaml:"retired_at,omitempty"`
		RetiredReason    string           `yaml:"retired_reason,omitempty"`
		RevivedAt        string           `yaml:"revived_at,omitempty"`
		OriginalLayer    string           `yaml:"original_layer,omitempty"`
	}
	var src any
	if len(c.EpisodeSources) > 0 {
		src = c.EpisodeSources
	} else if len(c.Sources) > 0 {
		src = c.Sources
	}
	return cardOut{
		Type:             c.Type,
		Origin:           c.Origin,
		Title:            c.Title,
		Description:      c.Description,
		Status:           c.Status,
		OKFVersion:       c.OKFVersion,
		WhenToRead:       c.WhenToRead,
		Score:            c.Score,
		Evidence:         c.Evidence,
		Salience:         c.Salience,
		Territories:      c.Territories,
		Tags:             c.Tags,
		Motifs:           c.Motifs,
		WorkspaceMarkers: c.WorkspaceMarkers,
		ADRTitles:        c.ADRTitles,
		Sources:          src,
		EvidenceEvents:   c.EvidenceEvents,
		ExternalSources:  c.ExternalSources,
		Promotion:        c.Promotion,
		Angle:            c.Angle,
		Depth:            c.Depth,
		ProofTier:        c.ProofTier,
		Generated:        c.Generated,
		RetiredAt:        c.RetiredAt,
		RetiredReason:    c.RetiredReason,
		RevivedAt:        c.RevivedAt,
		OriginalLayer:    c.OriginalLayer,
	}, nil
}

func parseFlexInt(s string) (int, error) {
	if i, err := strconv.Atoi(s); err == nil {
		return i, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("non-finite float %q", s)
	}
	return int(math.Round(f)), nil
}
