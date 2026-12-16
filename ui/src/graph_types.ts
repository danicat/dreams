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

export type GraphNodeKind =
  | 'project'
  | 'episode'
  | 'schema'
  | 'skill'
  | 'discovery'
  | 'graveyard';

export interface GraphProject {
  slug: string;
  title: string;
  description: string;
  rel_path: string;
  adr_count: number;
  episode_count: number;
}

export interface GraphEpisode {
  id: string;
  title: string;
  rel_path: string;
  territories: string[];
  salience: string;
  date: string;
}

export interface GraphSchema {
  slug: string;
  title: string;
  description: string;
  rel_path: string;
  score: number;
  territories: string[];
  episode_ids: string[];
  promotion_eligible: boolean;
}

export interface GraphSkill {
  slug: string;
  schema_slug: string;
  skill_name: string;
  summary: string;
  is_draft: boolean;
}

export interface GraphDiscovery {
  slug: string;
  title: string;
  description: string;
  rel_path: string;
  territories: string[];
  proof_tier: string;
}

export interface GraphGraveyardItem {
  slug: string;
  title: string;
  rel_path: string;
  original_layer: string;
  retired_reason: string;
}

export interface GraphInsight {
  slug: string;
  title: string;
  description: string;
  rel_path: string;
  origin?: string;
  score?: number;
  proof_tier?: string;
  territories: string[];
  episode_ids?: string[];
  promotion_eligible?: boolean;
}

export interface MemoryGraphData {
  projects_dir: string;
  projects: GraphProject[];
  episodes: GraphEpisode[];
  insights?: GraphInsight[];
  schemas?: GraphSchema[];
  skills: GraphSkill[];
  discoveries?: GraphDiscovery[];
  graveyard: GraphGraveyardItem[];
}

export interface NormalizedMemoryGraph {
  projectsDir: string;
  projects: GraphProject[];
  episodes: GraphEpisode[];
  schemas: GraphSchema[];
  skills: GraphSkill[];
  discoveries: GraphDiscovery[];
  graveyard: GraphGraveyardItem[];
}

export const KIND_LABELS: Record<GraphNodeKind, string> = {
  project: 'Project',
  episode: 'Episode',
  schema: 'Insight (Internal)',
  skill: 'Skill',
  discovery: 'Insight (External)',
  graveyard: 'Graveyard',
};

const ICON_ZOOM_IN = `<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/></svg>`;
const ICON_ZOOM_OUT = `<svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><line x1="5" y1="12" x2="19" y2="12"/></svg>`;
const ICON_RESET = `<svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/></svg>`;

export function normalizeMemoryGraph(raw: Partial<MemoryGraphData> | null | undefined): NormalizedMemoryGraph {
  const schemas: GraphSchema[] = Array.isArray(raw?.schemas) ? [...raw.schemas] : [];
  const discoveries: GraphDiscovery[] = Array.isArray(raw?.discoveries) ? [...raw.discoveries] : [];
  if (Array.isArray(raw?.insights)) {
    for (const ins of raw.insights) {
      const origin = (ins.origin || '').toLowerCase();
      if (origin === 'external') {
        discoveries.push({
          slug: ins.slug,
          title: ins.title,
          description: ins.description,
          rel_path: ins.rel_path,
          territories: Array.isArray(ins.territories) ? ins.territories : [],
          proof_tier: ins.proof_tier || 'T2',
        });
      } else {
        schemas.push({
          slug: ins.slug,
          title: ins.title,
          description: ins.description,
          rel_path: ins.rel_path,
          score: ins.score || 0,
          territories: Array.isArray(ins.territories) ? ins.territories : [],
          episode_ids: Array.isArray(ins.episode_ids) ? ins.episode_ids : [],
          promotion_eligible: Boolean(ins.promotion_eligible),
        });
      }
    }
  }
  return {
    projectsDir: raw?.projects_dir?.trim() || '~/projects',
    projects: Array.isArray(raw?.projects) ? raw.projects : [],
    episodes: Array.isArray(raw?.episodes) ? raw.episodes : [],
    schemas,
    skills: Array.isArray(raw?.skills) ? raw.skills : [],
    discoveries,
    graveyard: Array.isArray(raw?.graveyard) ? raw.graveyard : [],
  };
}

export function escXml(value: string | null | undefined): string {
  return String(value ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

export function truncateLabel(text: string, maxLen: number): string {
  const clean = text.trim().replace(/\s+/g, ' ');
  if (clean.length <= maxLen) return clean;
  return `${clean.slice(0, Math.max(1, maxLen - 1)).trimEnd()}…`;
}

export function hashString(input: string): number {
  let h = 2166136261;
  for (let i = 0; i < input.length; i++) {
    h ^= input.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

export function projectNodeId(p: GraphProject): string {
  return p.rel_path || p.slug;
}

export function episodeNodeId(e: GraphEpisode): string {
  return e.rel_path || e.id;
}

export function schemaNodeId(s: GraphSchema): string {
  return s.rel_path || s.slug;
}

export function skillNodeId(sk: GraphSkill): string {
  return sk.slug;
}

export function discoveryNodeId(d: GraphDiscovery): string {
  return d.rel_path || d.slug;
}

export function graveyardNodeId(g: GraphGraveyardItem): string {
  return g.rel_path || g.slug;
}

export function normalizeSlugKey(value: string): string {
  return value.trim().toLowerCase().replace(/^atlas\//, '').replace(/\.md$/, '');
}

export interface GraphLinkIndex {
  linksByNode: Map<string, Set<string>>;
  projectByKey: Map<string, GraphProject>;
  episodeById: Map<string, GraphEpisode>;
  schemaBySlug: Map<string, GraphSchema>;
  episodePrimaryProject: Map<string, string>;
}

function addUndirectedLink(map: Map<string, Set<string>>, a: string, b: string): void {
  if (!a || !b || a === b) return;
  let setA = map.get(a);
  if (!setA) {
    setA = new Set<string>();
    map.set(a, setA);
  }
  setA.add(b);

  let setB = map.get(b);
  if (!setB) {
    setB = new Set<string>();
    map.set(b, setB);
  }
  setB.add(a);
}

export function buildGraphLinkIndex(graph: NormalizedMemoryGraph): GraphLinkIndex {
  const linksByNode = new Map<string, Set<string>>();
  const projectByKey = new Map<string, GraphProject>();
  const episodeById = new Map<string, GraphEpisode>();
  const schemaBySlug = new Map<string, GraphSchema>();
  const episodePrimaryProject = new Map<string, string>();

  for (const p of graph.projects) {
    projectByKey.set(normalizeSlugKey(p.slug), p);
    if (p.title) projectByKey.set(normalizeSlugKey(p.title), p);
    if (p.rel_path) projectByKey.set(normalizeSlugKey(p.rel_path), p);
  }

  for (const ep of graph.episodes) {
    episodeById.set(ep.id, ep);
    if (ep.rel_path) episodeById.set(ep.rel_path, ep);

    const epId = episodeNodeId(ep);
    const territories = Array.isArray(ep.territories) ? ep.territories : [];
    for (const t of territories) {
      const proj = projectByKey.get(normalizeSlugKey(t));
      if (proj) {
        const pId = projectNodeId(proj);
        addUndirectedLink(linksByNode, epId, pId);
        if (!episodePrimaryProject.has(epId)) {
          episodePrimaryProject.set(epId, proj.slug);
        }
      }
    }
  }

  for (const sc of graph.schemas) {
    schemaBySlug.set(normalizeSlugKey(sc.slug), sc);
    const scId = schemaNodeId(sc);

    const epIds = Array.isArray(sc.episode_ids) ? sc.episode_ids : [];
    for (const ref of epIds) {
      const ep = episodeById.get(ref);
      if (ep) {
        const epId = episodeNodeId(ep);
        addUndirectedLink(linksByNode, scId, epId);
        const epTerrs = Array.isArray(ep.territories) ? ep.territories : [];
        for (const t of epTerrs) {
          const proj = projectByKey.get(normalizeSlugKey(t));
          if (proj) {
            addUndirectedLink(linksByNode, scId, projectNodeId(proj));
          }
        }
      }
    }

    const territories = Array.isArray(sc.territories) ? sc.territories : [];
    for (const t of territories) {
      const proj = projectByKey.get(normalizeSlugKey(t));
      if (proj) {
        addUndirectedLink(linksByNode, scId, projectNodeId(proj));
      }
    }
  }

  for (const sk of graph.skills) {
    const skId = skillNodeId(sk);
    const parentSchema = schemaBySlug.get(normalizeSlugKey(sk.schema_slug));
    if (parentSchema) {
      const scId = schemaNodeId(parentSchema);
      addUndirectedLink(linksByNode, skId, scId);
      const schemaLinks = linksByNode.get(scId);
      if (schemaLinks) {
        for (const linked of schemaLinks) {
          addUndirectedLink(linksByNode, skId, linked);
        }
      }
    }
  }

  for (const d of graph.discoveries) {
    const dId = discoveryNodeId(d);
    const territories = Array.isArray(d.territories) ? d.territories : [];
    for (const t of territories) {
      const proj = projectByKey.get(normalizeSlugKey(t));
      if (proj) {
        addUndirectedLink(linksByNode, dId, projectNodeId(proj));
      }
    }
  }

  return {
    linksByNode,
    projectByKey,
    episodeById,
    schemaBySlug,
    episodePrimaryProject,
  };
}

export function formatLinksAttr(index: GraphLinkIndex, nodeId: string): string {
  const set = index.linksByNode.get(nodeId);
  if (!set || set.size === 0) return '';
  return Array.from(set).join(',');
}

export function sharedGraphBaseCSS(): string {
  return `
.dr-graph-shell {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 520px;
  overflow: hidden;
  user-select: none;
  background: transparent;
}

.dr-graph-viewport {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 520px;
  overflow: hidden;
  cursor: grab;
  touch-action: none;
  background: transparent;
}

.dr-graph-viewport.is-dragging {
  cursor: grabbing;
}

.dr-graph-svg,
.dr-cosmos-canvas {
  display: block;
  width: 100%;
  height: 100%;
  background: transparent;
}

.dr-graph-stage {
  transform-origin: 0 0;
}

/* Floating translucent glass overlays (top-left legend, top-right controls) */
.dr-graph-hud-left,
.dr-graph-hud-right {
  position: absolute;
  top: 10px;
  z-index: 12;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 9px;
  border-radius: 10px;
  backdrop-filter: blur(10px);
  -webkit-backdrop-filter: blur(10px);
  box-shadow: 0 4px 16px rgba(0, 0, 0, 0.16);
}

.dr-graph-hud-left {
  left: 10px;
  max-width: calc(100% - 175px);
  flex-wrap: wrap;
  gap: 5px 9px;
  pointer-events: auto;
}

.dr-graph-hud-right {
  right: 10px;
  padding: 4px;
  gap: 3px;
}

.dr-graph-legend-item {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 10.5px;
  font-weight: 560;
  white-space: nowrap;
  letter-spacing: 0.01em;
}

.dr-graph-swatch {
  width: 7.5px;
  height: 7.5px;
  border-radius: 999px;
  display: inline-block;
  flex-shrink: 0;
}

.dr-graph-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  height: 24px;
  min-width: 24px;
  padding: 0 6px;
  border: 1px solid transparent;
  border-radius: 7px;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: 10.5px;
  font-weight: 600;
  cursor: pointer;
  transition: background 120ms ease, border-color 120ms ease, transform 100ms ease;
}

.dr-graph-btn:active {
  transform: scale(0.95);
}

.dr-graph-zoom-readout {
  font-family: var(--dr-mono, monospace);
  font-size: 10px;
  opacity: 0.78;
  min-width: 34px;
  text-align: center;
}

.dr-graph-hint {
  position: absolute;
  bottom: 10px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 10;
  padding: 3px 10px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 520;
  letter-spacing: 0.02em;
  pointer-events: none;
  opacity: 0.72;
  white-space: nowrap;
}

/* Interactive SVG node + edge hover spotlight */
.dr-g-node {
  cursor: pointer;
  outline: none;
  transition: opacity 180ms ease, filter 180ms ease;
}

.dr-g-node:focus-visible {
  filter: drop-shadow(0 0 6px rgba(250, 204, 21, 0.92));
}

.dr-g-edge {
  transition: opacity 180ms ease, stroke-width 180ms ease;
}

.dr-graph-stage.is-dimming .dr-g-node {
  opacity: 0.16;
}

.dr-graph-stage.is-dimming .dr-g-edge {
  opacity: 0.08;
}

.dr-graph-stage.is-dimming .dr-g-decor {
  opacity: 0.28;
  transition: opacity 180ms ease;
}

.dr-graph-stage.is-dimming .dr-g-node.is-linked {
  opacity: 0.96;
}

.dr-graph-stage.is-dimming .dr-g-edge.is-linked {
  opacity: 0.94;
}

.dr-graph-stage.is-dimming .dr-g-node.is-active {
  opacity: 1;
  filter: drop-shadow(0 0 7px rgba(251, 191, 36, 0.72));
}

/* Opaque floating tooltip card */
.dr-graph-tooltip {
  position: absolute;
  top: 0;
  left: 0;
  z-index: 25;
  pointer-events: none;
  max-width: min(272px, calc(100% - 20px));
  padding: 9px 11px;
  border-radius: 10px;
  background: var(--dr-tooltip-bg, #18181b);
  color: var(--dr-tooltip-text, #f8fafc);
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.36);
  border: 1px solid rgba(255, 255, 255, 0.14);
  font-size: 12px;
  line-height: 1.38;
  opacity: 0;
  transform: translate3d(0, 4px, 0);
  transition: opacity 120ms ease, transform 120ms ease;
}

.dr-graph-tooltip.is-visible {
  opacity: 1;
  transform: translate3d(0, 0, 0);
}

.dr-graph-tip-head {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 3px;
}

.dr-graph-tip-kind {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 9.5px;
  font-weight: 700;
  letter-spacing: 0.03em;
  text-transform: uppercase;
  flex-shrink: 0;
}

.dr-graph-tip-kind[data-kind="project"] { background: #fde68a; color: #78350f; }
.dr-graph-tip-kind[data-kind="episode"] { background: #fed7aa; color: #7c2d12; }
.dr-graph-tip-kind[data-kind="schema"] { background: #c7d2fe; color: #312e81; }
.dr-graph-tip-kind[data-kind="skill"] { background: #fef08a; color: #713f12; }
.dr-graph-tip-kind[data-kind="discovery"] { background: #bae6fd; color: #0c4a6e; }
.dr-graph-tip-kind[data-kind="graveyard"] { background: #cbd5e1; color: #1e293b; }

.dr-graph-tip-title {
  font-weight: 660;
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dr-graph-tip-summary {
  font-size: 11.5px;
  opacity: 0.9;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
  word-break: break-word;
}

.dr-graph-tip-meta {
  margin-top: 4px;
  font-size: 10.5px;
  opacity: 0.72;
  font-family: var(--dr-mono, monospace);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
`;
}

export function renderGraphFloatingHud(
  legendItems: Array<{ label: string; color: string; border?: string }>
): string {
  const legendHtml = legendItems
    .map(
      (item) =>
        `<span class="dr-graph-legend-item"><span class="dr-graph-swatch" style="background:${item.color};${item.border ? `box-shadow:inset 0 0 0 1px ${item.border};` : ''}"></span>${escXml(item.label)}</span>`
    )
    .join('');

  return `<div class="dr-graph-hud-left" aria-label="Graph legend">${legendHtml}</div>
  <div class="dr-graph-hud-right" role="toolbar" aria-label="Graph zoom controls">
    <button type="button" class="dr-graph-btn" data-graph-action="zoom-out" title="Zoom out" aria-label="Zoom out">${ICON_ZOOM_OUT}</button>
    <span class="dr-graph-zoom-readout" data-graph-zoom-label>100%</span>
    <button type="button" class="dr-graph-btn" data-graph-action="zoom-in" title="Zoom in" aria-label="Zoom in">${ICON_ZOOM_IN}</button>
    <button type="button" class="dr-graph-btn" data-graph-action="reset" title="Reset view" aria-label="Reset view">${ICON_RESET}</button>
  </div>`;
}
