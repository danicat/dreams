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

package llm

// MapSchema returns the strict JSON schema for prompts/map.md.
func MapSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"skip_reason": map[string]any{"type": "string"},
			"episodes": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"title":             map[string]any{"type": "string"},
						"description":       map[string]any{"type": "string"},
						"evidence":          map[string]any{"type": "string", "enum": []string{"direct", "secondary"}},
						"salience":          map[string]any{"type": "string", "enum": []string{"landmark", "notable"}},
						"territories":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"workspace_markers": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"motifs":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"goal":              map[string]any{"type": "string"},
						"obstacles":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"resolution":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"quotes":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"breakthroughs":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"decisions": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"title":     map[string]any{"type": "string"},
									"context":   map[string]any{"type": "string"},
									"decision":  map[string]any{"type": "string"},
									"rationale": map[string]any{"type": "string"},
								},
								"required": []string{"title", "context", "decision", "rationale"},
							},
						},
					},
					"required": []string{
						"title", "description", "evidence", "salience", "territories",
						"motifs", "goal", "obstacles", "resolution", "quotes",
						"breakthroughs", "decisions",
					},
				},
			},
		},
		"required": []string{"episodes", "skip_reason"},
	}
}

// SpatialSchema returns the strict JSON schema for prompts/spatial.md.
func SpatialSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"title":             map[string]any{"type": "string"},
			"status":            map[string]any{"type": "string", "enum": []string{"active", "archived"}},
			"description":       map[string]any{"type": "string"},
			"when_to_read":      map[string]any{"type": "string"},
			"workspace_markers": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"decisions": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"title":       map[string]any{"type": "string"},
						"rule":        map[string]any{"type": "string"},
						"trap":        map[string]any{"type": "string"},
						"scope":       map[string]any{"type": "string"},
						"evidence":    map[string]any{"type": "string", "enum": []string{"direct", "secondary"}},
						"episode_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					},
					"required": []string{"title", "rule", "trap", "scope", "evidence", "episode_ids"},
				},
			},
		},
		"required": []string{"title", "status", "description", "when_to_read", "workspace_markers", "decisions"},
	}
}

// AssociativeSchema returns the strict JSON schema for prompts/associative.md.
func AssociativeSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"patterns": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"slug":         map[string]any{"type": "string"},
						"title":        map[string]any{"type": "string"},
						"when_to_read": map[string]any{"type": "string"},
						"description":  map[string]any{"type": "string"},
						"summary":      map[string]any{"type": "string"},
						"traps":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"playbook":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"boundaries":   map[string]any{"type": "string"},
						"tags":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"receipts": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"episode_id":   map[string]any{"type": "string"},
									"territory":    map[string]any{"type": "string"},
									"evidence":     map[string]any{"type": "string", "enum": []string{"direct", "secondary"}},
									"disconfirmed": map[string]any{"type": "boolean"},
									"takeaway":     map[string]any{"type": "string"},
								},
								"required": []string{"episode_id", "territory", "evidence", "disconfirmed", "takeaway"},
							},
						},
						"promotion": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"eligible":                 map[string]any{"type": "boolean"},
								"covered_by_builtin_skill": map[string]any{"type": "boolean"},
								"title":                    map[string]any{"type": "string"},
								"target_type": map[string]any{
									"type": "string",
									"enum": []string{"none", "new_skill", "skill_update", "local_rule", "global_rule"},
								},
								"target_location":   map[string]any{"type": "string"},
								"rationale":         map[string]any{"type": "string"},
								"proposed_change":   map[string]any{"type": "string"},
								"feasibility_check": map[string]any{"type": "string"},
							},
							"required": []string{
								"eligible", "covered_by_builtin_skill", "title", "target_type",
								"target_location", "rationale", "proposed_change", "feasibility_check",
							},
						},
					},
					"required": []string{
						"slug", "title", "when_to_read", "description", "summary",
						"traps", "playbook", "boundaries", "tags", "receipts", "promotion",
					},
				},
			},
			"disconfirmations": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"slug":       map[string]any{"type": "string"},
						"episode_id": map[string]any{"type": "string"},
						"territory":  map[string]any{"type": "string"},
						"reason":     map[string]any{"type": "string"},
					},
					"required": []string{"slug", "episode_id", "territory", "reason"},
				},
			},
		},
		"required": []string{"patterns", "disconfirmations"},
	}
}

// ResearchGateSchema returns the strict JSON schema for prompts/research_gate.md.
func ResearchGateSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"skip_reason": map[string]any{"type": "string"},
			"leads": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"slug":     map[string]any{"type": "string"},
						"title":    map[string]any{"type": "string"},
						"question": map[string]any{"type": "string"},
						"angle": map[string]any{
							"type": "string",
							"enum": []string{
								"cross_pollination",
								"assumption_challenge",
								"upstream_alternative",
								"blind_spot",
							},
						},
						"depth":       map[string]any{"type": "string", "enum": []string{"search", "deep_research"}},
						"territories": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"episode_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"why_now":     map[string]any{"type": "string"},
					},
					"required": []string{
						"slug", "title", "question", "angle", "depth",
						"territories", "episode_ids", "why_now",
					},
				},
			},
		},
		"required": []string{"skip_reason", "leads"},
	}
}

// ResearchSweepSchema returns the strict JSON schema for prompts/research_sweep.md.
func ResearchSweepSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"findings": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"claim":           map[string]any{"type": "string"},
						"tier":            map[string]any{"type": "string", "enum": []string{"T1", "T2", "T3", "T4"}},
						"url":             map[string]any{"type": "string"},
						"source_title":    map[string]any{"type": "string"},
						"surprise_factor": map[string]any{"type": "string"},
					},
					"required": []string{"claim", "tier", "url", "source_title", "surprise_factor"},
				},
			},
			"synthesis_notes": map[string]any{"type": "string"},
		},
		"required": []string{"findings", "synthesis_notes"},
	}
}

// DiscoverySynthesisSchema returns the strict JSON schema for prompts/discovery_synthesize.md.
func DiscoverySynthesisSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"worthy":       map[string]any{"type": "boolean"},
			"skip_reason":  map[string]any{"type": "string"},
			"title":        map[string]any{"type": "string"},
			"description":  map[string]any{"type": "string"},
			"when_to_read": map[string]any{"type": "string"},
			"proof_tier":   map[string]any{"type": "string", "enum": []string{"T1", "T2", "T3", "T4"}},
			"summary":      map[string]any{"type": "string"},
			"surprise":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"alternatives": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"boundaries": map[string]any{"type": "string"},
			"tags":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"external_sources": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"title": map[string]any{"type": "string"},
						"url":   map[string]any{"type": "string"},
						"tier":  map[string]any{"type": "string", "enum": []string{"T1", "T2", "T3", "T4"}},
					},
					"required": []string{"title", "url", "tier"},
				},
			},
		},
		"required": []string{
			"worthy", "skip_reason", "title", "description", "when_to_read",
			"proof_tier", "summary", "surprise", "alternatives", "boundaries",
			"external_sources",
		},
	}
}

// CombineInsightsSchema returns the strict JSON schema for prompts/combine_insights.md.
func CombineInsightsSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"slug":         map[string]any{"type": "string"},
			"title":        map[string]any{"type": "string"},
			"description":  map[string]any{"type": "string"},
			"when_to_read": map[string]any{"type": "string"},
			"summary":      map[string]any{"type": "string"},
			"sections": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"heading": map[string]any{"type": "string"},
						"rule":    map[string]any{"type": "string"},
						"avoid":   map[string]any{"type": "string"},
					},
					"required": []string{"heading", "rule", "avoid"},
				},
			},
			"boundaries": map[string]any{"type": "string"},
			"tags":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		},
		"required": []string{
			"slug", "title", "description", "when_to_read",
			"summary", "sections", "boundaries", "tags",
		},
	}
}

// SimplificationReviewSchema returns the strict JSON schema for the mandatory
// contrarian simplification review (prompts/uno_reverse_review.md).
func SimplificationReviewSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"approved": map[string]any{
				"type":        "boolean",
				"description": "True only if the draft is high-signal, grounded, and plain English after cutting noise; false to reject it.",
			},
			"reason": map[string]any{
				"type":        "string",
				"description": "One short plain-English verdict explaining why the draft was approved or rejected.",
			},
			"cuts": map[string]any{
				"type":        "array",
				"description": "Redundant, speculative, or low-signal items cut during review.",
				"items":       map[string]any{"type": "string"},
			},
			"title": map[string]any{
				"type":        "string",
				"description": "Tightened plain-English title (empty if rejected).",
			},
			"description": map[string]any{
				"type":        "string",
				"description": "Tightened verdict-first plain-English description under 150 chars (empty if rejected).",
			},
			"when_to_read": map[string]any{
				"type":        "string",
				"description": "Tightened -ing trigger phrase under 165 chars (empty if rejected or unused).",
			},
			"summary": map[string]any{
				"type":        "string",
				"description": "Tightened 1-2 sentence plain-English verdict under 40 words (empty if rejected or unused).",
			},
		},
		"required": []string{
			"approved", "reason", "cuts", "title", "description", "when_to_read", "summary",
		},
	}
}
