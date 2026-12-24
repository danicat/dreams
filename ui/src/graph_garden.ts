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

import { mountCosmos3D } from './graph_cosmos';
import {
  buildGraphLinkIndex,
  discoveryNodeId,
  episodeNodeId,
  escXml,
  formatLinksAttr,
  graveyardNodeId,
  hashString,
  KIND_LABELS,
  normalizeMemoryGraph,
  normalizeSlugKey,
  projectNodeId,
  renderGraphFloatingHud,
  schemaNodeId,
  sharedGraphBaseCSS,
  skillNodeId,
  truncateLabel,
  type GraphEpisode,
  type GraphNodeKind,
  type GraphProject,
  type MemoryGraphData,
} from './graph_types';

interface Point {
  x: number;
  y: number;
}

interface CubicCurve {
  p0: Point;
  c1: Point;
  c2: Point;
  p3: Point;
}

interface StructuralBough {
  id: number;
  curve: CubicCurve;
  baseW: number;
  tipW: number;
  sectorMinDeg: number;
  sectorMaxDeg: number;
}

interface BranchGeometry {
  project: GraphProject;
  nodeId: string;
  boughId: number;
  mainCurve: CubicCurve;
  twigs: CubicCurve[];
  labelAnchor: Point;
  dirAngle: number;
  richness: number;
  epCount: number;
}

interface LeafPlacement {
  episode: GraphEpisode;
  nodeId: string;
  x: number;
  y: number;
  anchorX: number;
  anchorY: number;
  angleDeg: number;
  scale: number;
  isLandmark: boolean;
  toneIndex: number;
}

function treeCSS(): string {
  return `
${sharedGraphBaseCSS()}
.dr-graph-tree {
  --tr-hud-bg: var(--dr-surface, #fbf8f1);
  --tr-hud-border: var(--dr-border, #d8d0c3);
  --tr-hud-text: var(--dr-text, #221d1a);
  --tr-hud-btn-hover: var(--dr-surface-alt, #efe9dc);
  --tr-trunk-dark: #432210;
  --tr-trunk-mid: #653619;
  --tr-trunk-light: #874c27;
  --tr-sub-dark: #542d16;
  --tr-sub-light: #935730;
  --tr-grain: rgba(40, 18, 7, 0.34);
  --tr-grain-hi: rgba(196, 134, 84, 0.24);
  --tr-grass-1: #d97706;
  --tr-grass-2: #b45309;
  --tr-grass-3: #849257;
  --tr-soil-shadow: rgba(68, 36, 16, 0.14);
  --tr-label-text: #3b2314;
  --tr-label-halo: #f6f2e8;
  --tr-label-muted: #7a6554;
  --tr-vine: #7c3aed;
  --tr-vine-promo: #d97706;
  --tr-stone-1: #d6d3cc;
  --tr-stone-2: #a8a29e;
  --tr-stone-stroke: #78716c;
  --tr-stone-moss: #7c9a68;
}

:root[data-theme="dark"] .dr-graph-tree,
html.dark .dr-graph-tree {
  --tr-hud-bg: var(--dr-surface, #242832);
  --tr-hud-border: var(--dr-border, #363c4a);
  --tr-hud-text: var(--dr-text, #e8e2d5);
  --tr-hud-btn-hover: var(--dr-surface-alt, #1c2028);
  --tr-trunk-dark: #381e10;
  --tr-trunk-mid: #5a321a;
  --tr-trunk-light: #7c4828;
  --tr-sub-dark: #4a2815;
  --tr-sub-light: #87502c;
  --tr-grain: rgba(18, 8, 4, 0.45);
  --tr-grain-hi: rgba(217, 155, 98, 0.22);
  --tr-grass-1: #b45309;
  --tr-grass-2: #78350f;
  --tr-grass-3: #4d6b47;
  --tr-soil-shadow: rgba(0, 0, 0, 0.38);
  --tr-label-text: #f3ece0;
  --tr-label-halo: #131822;
  --tr-label-muted: #9aa3b5;
  --tr-vine: #c4b5fd;
  --tr-vine-promo: #fbbf24;
  --tr-stone-1: #525969;
  --tr-stone-2: #363c4a;
  --tr-stone-stroke: #6b7280;
  --tr-stone-moss: #5c8a66;
}

.dr-graph-tree .dr-graph-hud-left,
.dr-graph-tree .dr-graph-hud-right {
  background: var(--tr-hud-bg);
  border: 1px solid var(--tr-hud-border);
  color: var(--tr-hud-text);
}

.dr-graph-tree .dr-graph-btn:hover {
  background: var(--tr-hud-btn-hover);
  border-color: var(--tr-hud-border);
}

.dr-tr-structural {
  pointer-events: none;
}

.dr-tr-branch-label {
  font-family: var(--dr-font);
  font-size: 13px;
  font-weight: 660;
  fill: var(--tr-label-text);
  paint-order: stroke;
  stroke: var(--tr-label-halo);
  stroke-width: 4.6px;
  stroke-linejoin: round;
  pointer-events: none;
}

.dr-tr-branch-label.is-secondary {
  opacity: 0;
  transition: opacity 180ms ease;
}

.dr-graph-stage.is-zoomed-in .dr-tr-branch-label.is-secondary {
  opacity: 0.94;
}

/* Crisp hover ring + 1.18x scale on hovered leaf / branch */
.dr-tr-leaf-body {
  transform-box: fill-box;
  transform-origin: center;
  transition: transform 150ms cubic-bezier(0.22, 1, 0.36, 1);
}

.dr-tr-hover-ring {
  opacity: 0;
  transition: opacity 140ms ease;
  pointer-events: none;
}

.dr-tr-leaf.is-active .dr-tr-leaf-body {
  transform: scale(1.18);
}

.dr-tr-leaf.is-active .dr-tr-hover-ring {
  opacity: 1;
}

.dr-tr-branch.is-active {
  filter: drop-shadow(0 0 9px rgba(251, 191, 36, 0.92));
}

.dr-tr-branch.is-active .dr-tr-branch-highlight {
  opacity: 0.92;
}

.dr-tr-branch-highlight {
  opacity: 0;
  transition: opacity 150ms ease;
  pointer-events: none;
}

@keyframes dr-tr-mote {
  0%, 100% { opacity: 0.65; }
  50% { opacity: 1; }
}

.dr-tr-firefly {
  animation: dr-tr-mote 3.6s ease-in-out infinite;
}
`;
}

function degToRad(deg: number): number {
  return (deg * Math.PI) / 180;
}

function evalCubic(c: CubicCurve, t: number): Point {
  const mt = 1 - t;
  return {
    x:
      mt * mt * mt * c.p0.x +
      3 * mt * mt * t * c.c1.x +
      3 * mt * t * t * c.c2.x +
      t * t * t * c.p3.x,
    y:
      mt * mt * mt * c.p0.y +
      3 * mt * mt * t * c.c1.y +
      3 * mt * t * t * c.c2.y +
      t * t * t * c.p3.y,
  };
}

function evalCubicTangent(c: CubicCurve, t: number): Point {
  const mt = 1 - t;
  const dx =
    3 * mt * mt * (c.c1.x - c.p0.x) +
    6 * mt * t * (c.c2.x - c.c1.x) +
    3 * t * t * (c.p3.x - c.c2.x);
  const dy =
    3 * mt * mt * (c.c1.y - c.p0.y) +
    6 * mt * t * (c.c2.y - c.c1.y) +
    3 * t * t * (c.p3.y - c.c2.y);
  const len = Math.hypot(dx, dy) || 1;
  return { x: dx / len, y: dy / len };
}

/**
 * Generates an organic tapered wood polygon silhouette along a cubic Bezier spine,
 * narrowing smoothly from wStart at t=0 to wEnd at t=1.
 */
function taperedBranchPath(curve: CubicCurve, wStart: number, wEnd: number, steps = 16): string {
  const left: Point[] = [];
  const right: Point[] = [];
  for (let i = 0; i <= steps; i++) {
    const t = i / steps;
    const p = evalCubic(curve, t);
    const tan = evalCubicTangent(curve, t);
    const nx = -tan.y;
    const ny = tan.x;
    const ease = Math.pow(1 - t, 1.16);
    const halfW = (wEnd + (wStart - wEnd) * ease) * 0.5;
    left.push({ x: p.x + nx * halfW, y: p.y + ny * halfW });
    right.push({ x: p.x - nx * halfW, y: p.y - ny * halfW });
  }
  const fwd = left.map((p, idx) => `${idx === 0 ? 'M' : 'L'} ${p.x.toFixed(1)} ${p.y.toFixed(1)}`).join(' ');
  const back = right
    .reverse()
    .map((p) => `L ${p.x.toFixed(1)} ${p.y.toFixed(1)}`)
    .join(' ');
  return `${fwd} ${back} Z`;
}

function spinePathD(c: CubicCurve): string {
  return `M ${c.p0.x.toFixed(1)} ${c.p0.y.toFixed(1)} C ${c.c1.x.toFixed(1)} ${c.c1.y.toFixed(1)}, ${c.c2.x.toFixed(1)} ${c.c2.y.toFixed(1)}, ${c.p3.x.toFixed(1)} ${c.p3.y.toFixed(1)}`;
}

/**
 * Crisp pointed botanical leaf with dedicated hover halo ring & inner 1.18x scaling body.
 */
function renderBotanicalLeaf(leaf: LeafPlacement, linksAttr: string): string {
  const palette = [
    { fill: '#f59e0b', shade: '#b45309', vein: '#fef3c7' }, // rich amber
    { fill: '#fbbf24', shade: '#d97706', vein: '#fffbeb' }, // marigold gold
    { fill: '#ea580c', shade: '#9a3412', vein: '#fed7aa' }, // autumn vermilion
    { fill: '#f97316', shade: '#c2410c', vein: '#ffedd5' }, // warm tangerine
    { fill: '#d97706', shade: '#92400e', vein: '#fde68a' }, // golden ochre
    { fill: '#dc4c1e', shade: '#9a3412', vein: '#fed7aa' }, // terracotta russet
  ];
  const tone = leaf.isLandmark
    ? { fill: '#fde047', shade: '#d97706', vein: '#ffffff' }
    : palette[leaf.toneIndex % palette.length];

  const summary = leaf.episode.salience
    ? `${leaf.episode.salience} episode${leaf.episode.date ? ` from ${leaf.episode.date}` : ''}`
    : leaf.episode.date
      ? `Captured on ${leaf.episode.date}`
      : 'Captured memory episode';
  const meta = [leaf.isLandmark ? 'Landmark' : leaf.episode.salience || 'Episode', leaf.episode.date]
    .filter(Boolean)
    .join(' · ');

  // Draw a delicate fine stem linking the leaf back toward its twig anchor if relaxation nudged it slightly.
  const stemDist = Math.hypot(leaf.x - leaf.anchorX, leaf.y - leaf.anchorY);
  const petioleSvg =
    stemDist > 3 && stemDist < 42
      ? `<line x1="${leaf.anchorX.toFixed(1)}" y1="${leaf.anchorY.toFixed(1)}" x2="${leaf.x.toFixed(1)}" y2="${leaf.y.toFixed(1)}" stroke="var(--tr-sub-light)" stroke-width="0.95" stroke-linecap="round" opacity="0.58" pointer-events="none" />`
      : '';

  return `<g class="dr-g-node dr-tr-leaf"
    data-node-kind="episode"
    data-node-id="${escXml(leaf.nodeId)}"
    data-links="${escXml(linksAttr)}"
    data-title="${escXml(leaf.episode.title || leaf.episode.id)}"
    data-summary="${escXml(summary)}"
    data-meta="${escXml(meta)}"
    tabindex="0"
    role="button"
    aria-label="${escXml(`Episode: ${leaf.episode.title || leaf.episode.id}`)}">
    ${petioleSvg}
    <g transform="translate(${leaf.x.toFixed(1)}, ${leaf.y.toFixed(1)}) rotate(${leaf.angleDeg.toFixed(1)}) scale(${leaf.scale.toFixed(2)})">
      <g class="dr-tr-leaf-body">
        <circle cx="0" cy="0" r="13.5" fill="transparent" />
        <ellipse class="dr-tr-hover-ring" cx="0" cy="0" rx="14.2" ry="9.4" fill="rgba(254, 240, 138, 0.28)" stroke="#f59e0b" stroke-width="1.6" />
        ${leaf.isLandmark ? `<ellipse cx="0" cy="0" rx="13" ry="7.8" fill="rgba(254, 240, 138, 0.36)" pointer-events="none" />` : ''}
        <path d="M -9.5 0 C -5.8 -6.2, 2.2 -6.6, 10 0 C 2.2 6.6, -5.8 6.2, -9.5 0 Z" fill="${tone.fill}" stroke="${tone.shade}" stroke-width="${leaf.isLandmark ? '1.15' : '0.8'}" stroke-linejoin="round" />
        <path d="M -11.5 0.2 L 6.2 0" stroke="${tone.vein}" stroke-width="0.8" stroke-linecap="round" opacity="0.76" />
        <path d="M -3.5 0 L -0.2 -2.6 M 0.2 0 L 3.2 2.3" stroke="${tone.vein}" stroke-width="0.5" stroke-linecap="round" opacity="0.55" />
      </g>
    </g>
  </g>`;
}

export function renderGardenGraph(rawData: MemoryGraphData): string {
  const data = normalizeMemoryGraph(rawData);
  const linkIndex = buildGraphLinkIndex(data);

  // Dynamically scale SVG world coordinate space with project & episode count so large gardens breathe spaciously!
  const projCount = data.projects.length;
  const epCountTotal = data.episodes.length;
  const scaleFactor =
    projCount > 12 || epCountTotal > 90
      ? 1.0 + Math.min(0.32, Math.max(0, projCount - 16) * 0.025 + Math.max(0, epCountTotal - 140) * 0.002)
      : projCount > 6 || epCountTotal > 45
        ? 0.84
        : 0.72;

  const W = Math.round(1860 * scaleFactor);
  const H = Math.round(1180 * scaleFactor);
  const trunkX = Math.round(W * 0.455);
  const groundY = Math.round(H * 0.885);
  const forkX = trunkX - 4;
  const forkY = Math.round(H * 0.60); // Trunk terminates cleanly into 4 structural boughs!

  // Sculptural trunk rising from roots (y = 88.5%) up to the primary fork (y = 60%).
  const trunkSpine: CubicCurve = {
    p0: { x: trunkX, y: groundY + 6 },
    c1: { x: trunkX - 16, y: groundY - (groundY - forkY) * 0.34 },
    c2: { x: forkX + 12, y: groundY - (groundY - forkY) * 0.72 },
    p3: { x: forkX, y: forkY },
  };

  // Flared spreading roots anchoring the trunk into the ground (= projects_dir).
  const rootSpan = Math.round(W * 0.145);
  const rootCurves: Array<{ curve: CubicCurve; w0: number; w1: number }> = [
    {
      curve: { p0: { x: trunkX - 20, y: groundY - 42 }, c1: { x: trunkX - rootSpan * 0.32, y: groundY - 4 }, c2: { x: trunkX - rootSpan * 0.68, y: groundY + 4 }, p3: { x: trunkX - rootSpan, y: groundY + 16 } },
      w0: 36,
      w1: 2.0,
    },
    {
      curve: { p0: { x: trunkX - 12, y: groundY - 20 }, c1: { x: trunkX - rootSpan * 0.22, y: groundY + 12 }, c2: { x: trunkX - rootSpan * 0.46, y: groundY + 20 }, p3: { x: trunkX - rootSpan * 0.68, y: groundY + 30 } },
      w0: 25,
      w1: 1.6,
    },
    {
      curve: { p0: { x: trunkX - 2, y: groundY - 8 }, c1: { x: trunkX - 16, y: groundY + 20 }, c2: { x: trunkX - 36, y: groundY + 30 }, p3: { x: trunkX - 66, y: groundY + 42 } },
      w0: 20,
      w1: 1.6,
    },
    {
      curve: { p0: { x: trunkX + 20, y: groundY - 40 }, c1: { x: trunkX + rootSpan * 0.32, y: groundY - 2 }, c2: { x: trunkX + rootSpan * 0.68, y: groundY + 6 }, p3: { x: trunkX + rootSpan * 1.02, y: groundY + 18 } },
      w0: 35,
      w1: 2.0,
    },
    {
      curve: { p0: { x: trunkX + 10, y: groundY - 16 }, c1: { x: trunkX + rootSpan * 0.22, y: groundY + 14 }, c2: { x: trunkX + rootSpan * 0.44, y: groundY + 22 }, p3: { x: trunkX + rootSpan * 0.64, y: groundY + 32 } },
      w0: 22,
      w1: 1.6,
    },
  ];

  // 1. Sculpt 4 SPACIOUS STRUCTURAL BOUGHS splitting off the trunk with >= 36° separation!
  //    Bough 0: Lower-Left   (-152° -> sector -166°..-134°)
  //    Bough 1: Upper-Left   (-114° -> sector -130°..-96°)
  //    Bough 2: Upper-Right  (-66°  -> sector -84°..-50°)
  //    Bough 3: Lower-Right  (-28°  -> sector -46°..-14°)
  const makeBough = (
    id: number,
    trunkT: number,
    sideXOffset: number,
    angleDeg: number,
    lengthX: number,
    lengthY: number,
    swayY: number,
    baseW: number,
    tipW: number,
    sectorMinDeg: number,
    sectorMaxDeg: number
  ): StructuralBough => {
    const start = evalCubic(trunkSpine, trunkT);
    const p0: Point = { x: start.x + sideXOffset, y: start.y };
    const rad = degToRad(angleDeg);
    const p3: Point = {
      x: p0.x + Math.cos(rad) * lengthX,
      y: p0.y + Math.sin(rad) * lengthY,
    };
    // Upward-biased organic crotch angle so every major bough sweeps smoothly from the trunk.
    const c1Angle = rad * 0.58 + degToRad(-90) * 0.42;
    const len = Math.hypot(p3.x - p0.x, p3.y - p0.y);
    const c1: Point = {
      x: p0.x + Math.cos(c1Angle) * len * 0.4,
      y: p0.y + Math.sin(c1Angle) * len * 0.4,
    };
    const c2: Point = {
      x: p0.x + (p3.x - p0.x) * 0.74,
      y: p0.y + (p3.y - p0.y) * 0.72 + swayY,
    };
    return {
      id,
      curve: { p0, c1, c2, p3 },
      baseW,
      tipW,
      sectorMinDeg,
      sectorMaxDeg,
    };
  };

  const boughRx = W * 0.285;
  const boughRy = H * 0.36;
  const structuralBoughs: StructuralBough[] = [
    makeBough(0, 0.78, -18, -152, boughRx * 1.15, boughRy * 0.92, -16, 36, 9, -166, -134),
    makeBough(1, 0.96, -10, -114, boughRx * 0.92, boughRy * 1.12, -22, 34, 8.5, -130, -96),
    makeBough(2, 0.98, 10, -66, boughRx * 0.92, boughRy * 1.12, -22, 34, 8.5, -84, -50),
    makeBough(3, 0.8, 18, -28, boughRx * 1.12, boughRy * 0.92, -16, 35, 9, -46, -14),
  ];

  // Group episodes by primary project slug.
  const episodesByProj = new Map<string, GraphEpisode[]>();
  const orphanEpisodes: GraphEpisode[] = [];
  const projectSlugs = new Set(data.projects.map((p) => normalizeSlugKey(p.slug)));

  for (const ep of data.episodes) {
    const epId = episodeNodeId(ep);
    const primary = linkIndex.episodePrimaryProject.get(epId);
    if (primary && projectSlugs.has(normalizeSlugKey(primary))) {
      const k = normalizeSlugKey(primary);
      const list = episodesByProj.get(k) ?? [];
      list.push(ep);
      episodesByProj.set(k, list);
    } else {
      const fallbackTerr = (ep.territories ?? []).find((t) => projectSlugs.has(normalizeSlugKey(t)));
      if (fallbackTerr) {
        const k = normalizeSlugKey(fallbackTerr);
        const list = episodesByProj.get(k) ?? [];
        list.push(ep);
        episodesByProj.set(k, list);
      } else {
        orphanEpisodes.push(ep);
      }
    }
  }

  // Sort projects by richness and deal them across the 4 structural boughs in a balanced snake order
  // so every bough gets a harmonious mix of rich and compact projects.
  const sortedByRichness = [...data.projects].sort((a, b) => {
    const ra = (episodesByProj.get(normalizeSlugKey(a.slug))?.length ?? a.episode_count) + a.adr_count;
    const rb = (episodesByProj.get(normalizeSlugKey(b.slug))?.length ?? b.episode_count) + b.adr_count;
    if (rb !== ra) return rb - ra;
    return a.slug.localeCompare(b.slug);
  });

  const projectsByBough: GraphProject[][] = [[], [], [], []];
  // Prefer upper crown boughs (1, 2) first for small project counts so 1-2 projects look balanced in the crown!
  const boughDealOrder = [1, 2, 0, 3];
  sortedByRichness.forEach((proj, idx) => {
    const round = Math.floor(idx / 4);
    const pos = idx % 4;
    const boughIdx = round % 2 === 0 ? boughDealOrder[pos] : boughDealOrder[3 - pos];
    projectsByBough[boughIdx].push(proj);
  });

  // 2. Attach Projects as staggered Fibonacci / golden-ratio sub-branches along the 4 structural boughs!
  //    Alternating left/right sides along each bough so sub-branches NEVER cross and tips stay >= 72px apart!
  const branches: BranchGeometry[] = [];
  const branchBySlug = new Map<string, BranchGeometry>();
  const existingTips: Point[] = [];

  const minTipSeparation = 76;

  structuralBoughs.forEach((bough) => {
    const boughProjects = projectsByBough[bough.id];
    const k = boughProjects.length;
    if (k === 0) return;

    // Order projects along this bough so richer ones sit comfortably mid-outer with breathing room.
    boughProjects.forEach((project, idx) => {
      const h = hashString(project.slug);
      const epCount = episodesByProj.get(normalizeSlugKey(project.slug))?.length ?? project.episode_count;
      const richness = Math.min(20, epCount + project.adr_count * 1.2);

      // Golden-ratio staggered attachment point along the structural bough (t = 0.24..0.96).
      const baseT = k === 1 ? 0.82 : 0.24 + (idx / Math.max(1, k - 1)) * 0.72;
      const goldenJitter = (((idx * 0.61803398875) % 1) - 0.5) * 0.04;
      const attachT = Math.max(0.2, Math.min(0.97, baseT + goldenJitter));
      const collar = evalCubic(bough.curve, attachT);
      const boughTan = evalCubicTangent(bough.curve, attachT);
      const boughAngle = Math.atan2(boughTan.y, boughTan.x);

      // Alternate left/right off the parent bough; last (outermost) project extends cleanly along the bough's crest!
      const isTerminal = idx === k - 1 && k > 1;
      const sideSign = isTerminal ? 0 : idx % 2 === 0 ? -1 : 1;

      // Spread angle cleanly off the bough tangent while staying upward-growing (-172°..-8°).
      const spreadDeg = isTerminal ? 0 : 28 + ((h % 13) - 4) * 1.1;
      let dirAngle = boughAngle + degToRad(sideSign * spreadDeg);
      // Keep every sub-branch gracefully rising or gently fanning (never plunging straight downward).
      dirAngle = Math.max(degToRad(-172), Math.min(degToRad(-8), dirAngle));

      const baseLen = (155 + Math.sqrt(richness) * 18) * scaleFactor * (isTerminal ? 1.08 : 0.92 + (idx % 2) * 0.08);
      let tipX = collar.x + Math.cos(dirAngle) * baseLen;
      let tipY = collar.y + Math.sin(dirAngle) * baseLen;

      // Clamp gracefully inside the botanical dome margins (keeping right side open for Graveyard!).
      tipX = Math.max(85, Math.min(W - 220, tipX));
      tipY = Math.max(88, Math.min(forkY + 25, tipY));

      // Enforce guaranteed >= 76px separation between adjacent project branch tips!
      for (let attempt = 0; attempt < 12; attempt++) {
        let pushed = false;
        for (const other of existingTips) {
          const dx = tipX - other.x;
          const dy = tipY - other.y;
          const dist = Math.hypot(dx, dy);
          if (dist < minTipSeparation) {
            const safeDist = dist || 1;
            const push = (minTipSeparation - dist) * 0.65 + 4;
            tipX += (dx / safeDist) * push;
            tipY += (dy / safeDist) * push;
            tipX = Math.max(85, Math.min(W - 220, tipX));
            tipY = Math.max(88, Math.min(forkY + 25, tipY));
            pushed = true;
          }
        }
        if (!pushed) break;
      }
      existingTips.push({ x: tipX, y: tipY });

      const actualAngle = Math.atan2(tipY - collar.y, tipX - collar.x);
      const actualLen = Math.hypot(tipX - collar.x, tipY - collar.y);
      const c1Angle = boughAngle * 0.45 + actualAngle * 0.55;
      const swaySign = sideSign || (h % 2 === 0 ? 1 : -1);
      const c1: Point = {
        x: collar.x + Math.cos(c1Angle) * actualLen * 0.42,
        y: collar.y + Math.sin(c1Angle) * actualLen * 0.42,
      };
      const c2: Point = {
        x: collar.x + (tipX - collar.x) * 0.72 - Math.sin(actualAngle) * 14 * swaySign,
        y: collar.y + (tipY - collar.y) * 0.72 + Math.cos(actualAngle) * 14 * swaySign - 8,
      };
      const mainCurve: CubicCurve = { p0: collar, c1, c2, p3: { x: tipX, y: tipY } };

      // Sprout 2..3 fine tapered twigs at the outer half of each project sub-branch.
      const twigCount = Math.max(2, Math.min(3, Math.ceil(epCount / 4) + 1));
      const twigs: CubicCurve[] = [];
      for (let ti = 0; ti < twigCount; ti++) {
        const twT = 0.46 + (ti / Math.max(1, twigCount - 1)) * 0.4;
        const basePt = evalCubic(mainCurve, twT);
        const tan = evalCubicTangent(mainCurve, twT);
        const tanAngle = Math.atan2(tan.y, tan.x);
        const twSide = ti % 2 === 0 ? 1 : -1;
        let twAngle = tanAngle + twSide * degToRad(26 + ((h + ti * 7) % 10));
        twAngle = Math.max(degToRad(-174), Math.min(degToRad(-6), twAngle));
        const twLen = (52 + ((h + ti * 19) % 24)) * scaleFactor;
        const twEnd: Point = {
          x: Math.max(64, Math.min(W - 190, basePt.x + Math.cos(twAngle) * twLen)),
          y: Math.max(68, Math.min(forkY + 18, basePt.y + Math.sin(twAngle) * twLen)),
        };
        const twC1: Point = {
          x: basePt.x + Math.cos((tanAngle + twAngle) * 0.5) * twLen * 0.45,
          y: basePt.y + Math.sin((tanAngle + twAngle) * 0.5) * twLen * 0.45,
        };
        const twC2: Point = {
          x: basePt.x + (twEnd.x - basePt.x) * 0.74,
          y: basePt.y + (twEnd.y - basePt.y) * 0.74 - 5,
        };
        twigs.push({ p0: basePt, c1: twC1, c2: twC2, p3: twEnd });
      }

      const labelPt = evalCubic(mainCurve, 0.72);
      const geom: BranchGeometry = {
        project,
        nodeId: projectNodeId(project),
        boughId: bough.id,
        mainCurve,
        twigs,
        labelAnchor: { x: labelPt.x, y: labelPt.y - 16 },
        dirAngle: actualAngle,
        richness,
        epCount,
      };
      branches.push(geom);
      branchBySlug.set(normalizeSlugKey(project.slug), geom);
    });
  });

  // 3. Seed EVERY episode as an individual sharp botanical leaf using Golden-Angle (137.508°) Fibonacci phyllotaxis!
  const leaves: LeafPlacement[] = [];
  const leafById = new Map<string, LeafPlacement>();
  const GOLDEN_ANGLE_RAD = degToRad(137.50776405003785);

  for (const br of branches) {
    const eps = episodesByProj.get(normalizeSlugKey(br.project.slug)) ?? [];
    const foliageCurves = [...br.twigs, br.mainCurve];

    eps.forEach((ep, i) => {
      const curve = foliageCurves[i % foliageCurves.length];
      const isMain = curve === br.mainCurve;
      const slot = Math.floor(i / foliageCurves.length);
      const h = hashString(ep.id + ep.title);
      const t = isMain
        ? Math.min(0.98, 0.56 + ((slot * 0.24) % 0.42))
        : Math.min(0.98, 0.36 + ((slot * 0.28) % 0.62));
      const anchor = evalCubic(curve, t);
      const tan = evalCubicTangent(curve, t);
      const tanDeg = (Math.atan2(tan.y, tan.x) * 180) / Math.PI;

      // Golden-angle spiral offset around the twig anchor so siblings start evenly fanned out!
      const phi = i * GOLDEN_ANGLE_RAD + (h % 13) * 0.22;
      const rad = 16 + Math.sqrt(slot + 0.6) * 20;
      const lx = anchor.x + Math.cos(phi) * rad;
      const ly = anchor.y + Math.sin(phi) * rad;
      const isLandmark = /landmark|high|critical/i.test(ep.salience || '');

      const placement: LeafPlacement = {
        episode: ep,
        nodeId: episodeNodeId(ep),
        x: lx,
        y: ly,
        anchorX: anchor.x,
        anchorY: anchor.y,
        angleDeg: tanDeg + ((Math.cos(phi) >= 0 ? 1 : -1) * (24 + (h % 36))),
        scale: isLandmark ? 1.32 : 0.92 + ((h >>> 4) % 24) * 0.01,
        isLandmark,
        toneIndex: h % 6,
      };
      leaves.push(placement);
      leafById.set(ep.id, placement);
      if (ep.rel_path) leafById.set(ep.rel_path, placement);
    });
  }

  // Orphan episodes sprout delicately along a lower-left young shoot off the trunk.
  let orphanShootSvg = '';
  if (orphanEpisodes.length > 0) {
    const shootStart = evalCubic(trunkSpine, 0.45);
    const shootCurve: CubicCurve = {
      p0: shootStart,
      c1: { x: shootStart.x - 86, y: shootStart.y - 24 },
      c2: { x: shootStart.x - 168, y: shootStart.y - 62 },
      p3: { x: shootStart.x - 240, y: shootStart.y - 118 },
    };
    orphanShootSvg = `<path class="dr-g-decor dr-tr-structural" d="${taperedBranchPath(shootCurve, 10, 1.4, 12)}" fill="url(#tr-bark)" opacity="0.82" />`;

    orphanEpisodes.forEach((ep, i) => {
      const t = 0.24 + ((i + 0.5) / orphanEpisodes.length) * 0.74;
      const anchor = evalCubic(shootCurve, t);
      const phi = i * GOLDEN_ANGLE_RAD;
      const h = hashString(ep.id);
      const isLandmark = /landmark|high|critical/i.test(ep.salience || '');
      const placement: LeafPlacement = {
        episode: ep,
        nodeId: episodeNodeId(ep),
        x: anchor.x + Math.cos(phi) * 18,
        y: anchor.y + Math.sin(phi) * 18,
        anchorX: anchor.x,
        anchorY: anchor.y,
        angleDeg: -145 + (i % 2 === 0 ? -24 : 24),
        scale: isLandmark ? 1.28 : 0.94,
        isLandmark,
        toneIndex: h % 6,
      };
      leaves.push(placement);
      leafById.set(ep.id, placement);
      if (ep.rel_path) leafById.set(ep.rel_path, placement);
    });
  }

  // 4. GLOBAL MINIMUM-DISTANCE SEPARATION PASS across ALL leaves (guaranteed minDist >= 24px everywhere!).
  const TARGET_MIN_DIST = 28;
  const leafCount = leaves.length;
  for (let iter = 0; iter < 65; iter++) {
    let anyOverlap = false;
    const tetherStrength = iter < 40 ? 0.04 : 0.008;
    for (let i = 0; i < leafCount; i++) {
      const a = leaves[i];
      for (let j = i + 1; j < leafCount; j++) {
        const b = leaves[j];
        let dx = b.x - a.x;
        let dy = b.y - a.y;
        let dist = Math.hypot(dx, dy);
        if (dist < TARGET_MIN_DIST) {
          anyOverlap = true;
          if (dist < 0.01) {
            const angle = ((i * 7 + j * 13) % 360) * (Math.PI / 180);
            dx = Math.cos(angle);
            dy = Math.sin(angle);
            dist = 1;
          }
          const push = (TARGET_MIN_DIST - dist) * 0.54;
          const px = (dx / dist) * push;
          const py = (dy / dist) * push;
          a.x -= px;
          a.y -= py;
          b.x += px;
          b.y += py;
        }
      }
    }
    // Gentle elastic tether keeping each leaf close to its home branch & inside canvas margins.
    for (let i = 0; i < leafCount; i++) {
      const l = leaves[i];
      l.x += (l.anchorX - l.x) * tetherStrength;
      l.y += (l.anchorY - l.y) * tetherStrength;
      l.x = Math.max(42, Math.min(W - 150, l.x));
      l.y = Math.max(48, Math.min(groundY - 95, l.y));
    }
    if (!anyOverlap) break;
  }

  // Final strict polish pass without tether so minDist >= 24px holds unconditionally.
  for (let iter = 0; iter < 25; iter++) {
    let anyOverlap = false;
    for (let i = 0; i < leafCount; i++) {
      const a = leaves[i];
      for (let j = i + 1; j < leafCount; j++) {
        const b = leaves[j];
        let dx = b.x - a.x;
        let dy = b.y - a.y;
        let dist = Math.hypot(dx, dy);
        if (dist < 25.5) {
          anyOverlap = true;
          if (dist < 0.01) {
            dx = 1;
            dy = 0.5;
            dist = 1.12;
          }
          const push = (25.5 - dist) * 0.55;
          a.x = Math.max(38, Math.min(W - 145, a.x - (dx / dist) * push));
          a.y = Math.max(44, Math.min(groundY - 90, a.y - (dy / dist) * push));
          b.x = Math.max(38, Math.min(W - 145, b.x + (dx / dist) * push));
          b.y = Math.max(44, Math.min(groundY - 90, b.y + (dy / dist) * push));
        }
      }
    }
    if (!anyOverlap) break;
  }

  // 5. Strict 2D bounding-box collision culling for understated project branch labels.
  const placedBoxes: Array<{ x1: number; y1: number; x2: number; y2: number }> = [];
  const labelLayouts: Array<{ branch: BranchGeometry; x: number; y: number; text: string; secondary: boolean }> = [];
  const priorityBranches = [...branches].sort((a, b) => b.richness - a.richness);

  for (const br of priorityBranches) {
    const text = truncateLabel(br.project.title || br.project.slug, 17);
    const w = text.length * 7.8 + 18;
    const h = 22;
    const tip = br.mainCurve.p3;
    const mid = evalCubic(br.mainCurve, 0.58);
    const candidates: Point[] = [
      { x: tip.x, y: tip.y - 22 },
      { x: br.labelAnchor.x, y: br.labelAnchor.y },
      { x: mid.x, y: mid.y - 16 },
      { x: tip.x + Math.cos(br.dirAngle) * 28, y: tip.y + Math.sin(br.dirAngle) * 28 },
      { x: br.labelAnchor.x, y: br.labelAnchor.y + 24 },
      { x: br.labelAnchor.x - 36, y: br.labelAnchor.y - 14 },
      { x: br.labelAnchor.x + 36, y: br.labelAnchor.y - 14 },
    ];

    let chosen: Point | null = null;
    for (const cand of candidates) {
      const cx = Math.max(w * 0.5 + 24, Math.min(W - w * 0.5 - 32, cand.x));
      const cy = Math.max(54, Math.min(groundY - 110, cand.y));
      const box = { x1: cx - w * 0.5, y1: cy - h * 0.5, x2: cx + w * 0.5, y2: cy + h * 0.5 };
      const collides = placedBoxes.some(
        (b) => box.x1 < b.x2 && box.x2 > b.x1 && box.y1 < b.y2 && box.y2 > b.y1
      );
      if (!collides) {
        placedBoxes.push(box);
        chosen = { x: cx, y: cy };
        break;
      }
    }

    if (chosen) {
      labelLayouts.push({ branch: br, x: chosen.x, y: chosen.y, text, secondary: false });
    } else {
      labelLayouts.push({ branch: br, x: br.labelAnchor.x, y: br.labelAnchor.y, text, secondary: true });
    }
  }

  // 6. Delicate Luminous Lifelines (Schemas) arching gracefully between connected leaves/boughs.
  const schemaCurves = new Map<string, CubicCurve[]>();
  const schemaElements: string[] = [];

  data.schemas.forEach((sc, idx) => {
    const scId = schemaNodeId(sc);
    const linksAttr = formatLinksAttr(linkIndex, scId);
    const anchors: Point[] = [];

    for (const epRef of sc.episode_ids ?? []) {
      const lp = leafById.get(epRef);
      if (lp) anchors.push({ x: lp.x, y: lp.y });
    }
    if (anchors.length < 2) {
      for (const terr of sc.territories ?? []) {
        const br = branchBySlug.get(normalizeSlugKey(terr));
        if (br) {
          const tip = evalCubic(br.mainCurve, 0.85);
          if (!anchors.some((p) => Math.hypot(p.x - tip.x, p.y - tip.y) < 18)) {
            anchors.push(tip);
          }
        }
      }
    }

    const curves: CubicCurve[] = [];
    if (anchors.length >= 2) {
      anchors.sort((a, b) => a.x - b.x);
      const chain = anchors.length <= 5 ? anchors : [anchors[0], anchors[Math.floor(anchors.length / 2)], anchors[anchors.length - 1]];
      for (let i = 0; i < chain.length - 1; i++) {
        const a = chain[i];
        const b = chain[i + 1];
        const lift = Math.min(165, 48 + Math.hypot(b.x - a.x, b.y - a.y) * 0.22 + (idx % 3) * 18);
        const peakY = Math.max(42, Math.min(a.y, b.y) - lift);
        curves.push({
          p0: a,
          c1: { x: a.x + (b.x - a.x) * 0.28, y: peakY },
          c2: { x: b.x - (b.x - a.x) * 0.28, y: peakY },
          p3: b,
        });
      }
    } else if (anchors.length === 1) {
      const a = anchors[0];
      curves.push({
        p0: { x: a.x - 46, y: a.y + 10 },
        c1: { x: a.x - 30, y: a.y - 58 },
        c2: { x: a.x + 30, y: a.y - 58 },
        p3: { x: a.x + 46, y: a.y + 10 },
      });
    } else {
      const cx = forkX + ((idx % 3) - 1) * 190;
      const cy = H * 0.28 + (idx % 2) * 56;
      curves.push({
        p0: { x: cx - 72, y: cy + 16 },
        c1: { x: cx - 36, y: cy - 48 },
        c2: { x: cx + 36, y: cy - 48 },
        p3: { x: cx + 72, y: cy + 16 },
      });
    }

    schemaCurves.set(normalizeSlugKey(sc.slug), curves);
    const primary = curves[Math.floor(curves.length / 2)];
    const knot = evalCubic(primary, 0.5);
    const isPromo = Boolean(sc.promotion_eligible);
    const strokeVar = isPromo ? 'var(--tr-vine-promo)' : 'var(--tr-vine)';

    const meta = [
      typeof sc.score === 'number' && sc.score > 0 ? `Score ${sc.score}` : '',
      isPromo ? 'Promotion ready' : '',
      sc.episode_ids?.length ? `${sc.episode_ids.length} episode${sc.episode_ids.length === 1 ? '' : 's'}` : '',
    ]
      .filter(Boolean)
      .join(' · ');

    const paths = curves
      .map(
        (c) =>
          `<path d="${spinePathD(c)}" fill="none" stroke="${strokeVar}" stroke-width="5.2" stroke-linecap="round" opacity="0.16" />
           <path d="${spinePathD(c)}" fill="none" stroke="${strokeVar}" stroke-width="1.65" stroke-linecap="round" stroke-dasharray="5 4" opacity="0.88" />`
      )
      .join('');

    schemaElements.push(`<g class="dr-g-node dr-tr-schema"
      data-node-kind="schema"
      data-node-id="${escXml(scId)}"
      data-links="${escXml(linksAttr)}"
      data-title="${escXml(sc.title || sc.slug)}"
      data-summary="${escXml(sc.description || 'Luminous lifeline linking recurring episodes')}"
      data-meta="${escXml(meta || 'Schema lifeline')}"
      tabindex="0"
      role="button"
      aria-label="${escXml(`Schema: ${sc.title || sc.slug}`)}">
      <g filter="url(#tr-glow)">${paths}</g>
      <circle cx="${knot.x.toFixed(1)}" cy="${knot.y.toFixed(1)}" r="${isPromo ? '8.5' : '7.0'}" fill="var(--tr-label-halo)" stroke="${strokeVar}" stroke-width="2" />
      <circle cx="${knot.x.toFixed(1)}" cy="${knot.y.toFixed(1)}" r="3.2" fill="${strokeVar}" />
    </g>`);
  });

  // 7. Tasteful Jewel Fruits (Skills) hanging along their parent schema lifelines.
  const skillSlots = new Map<string, number>();
  const skillElements: string[] = [];

  data.skills.forEach((sk, idx) => {
    const skId = skillNodeId(sk);
    const linksAttr = formatLinksAttr(linkIndex, skId);
    const schemaKey = normalizeSlugKey(sk.schema_slug);
    const slot = skillSlots.get(schemaKey) ?? 0;
    skillSlots.set(schemaKey, slot + 1);

    const curves = schemaCurves.get(schemaKey);
    let anchor: Point;
    if (curves && curves.length > 0) {
      const c = curves[slot % curves.length];
      const tOffsets = [0.34, 0.66, 0.24, 0.76];
      anchor = evalCubic(c, tOffsets[slot % tOffsets.length]);
    } else {
      anchor = { x: forkX - 180 + ((idx * 107) % 360), y: H * 0.3 + (idx % 3) * 58 };
    }

    const fruitY = anchor.y + 18;
    const statusLabel = sk.is_draft ? 'Saved skill draft' : 'Promotion-ready candidate';

    skillElements.push(`<g class="dr-g-node dr-tr-skill"
      data-node-kind="skill"
      data-node-id="${escXml(skId)}"
      data-schema-slug="${escXml(sk.schema_slug)}"
      data-is-draft="${sk.is_draft ? 'true' : 'false'}"
      data-links="${escXml(linksAttr)}"
      data-title="${escXml(sk.skill_name || sk.slug)}"
      data-summary="${escXml(sk.summary || statusLabel)}"
      data-meta="${escXml(statusLabel)}"
      tabindex="0"
      role="button"
      aria-label="${escXml(`Skill: ${sk.skill_name || sk.slug}`)}"
      transform="translate(${anchor.x.toFixed(1)}, ${fruitY.toFixed(1)})">
      <path d="M 0 -17 Q 2 -10 0 -6" fill="none" stroke="var(--tr-trunk-light)" stroke-width="1.5" stroke-linecap="round" />
      ${
        sk.is_draft
          ? `<circle cx="0" cy="1" r="8.5" fill="url(#tr-fruit-jewel)" stroke="#9a3412" stroke-width="1.3" filter="url(#tr-glow)" />
             <circle cx="-2.6" cy="-1.5" r="2.2" fill="rgba(255,255,255,0.68)" />`
          : `<circle cx="0" cy="1" r="9.5" fill="none" stroke="#f59e0b" stroke-width="1.4" stroke-dasharray="3 2.4" />
             <circle cx="0" cy="1" r="5.6" fill="#fef08a" stroke="#d97706" stroke-width="1.2" />`
      }
    </g>`);
  });

  // 8. Subtle Warm Fireflies (Discoveries) drifting near their branch tips.
  const discSlots = new Map<string, number>();
  const discoveryElements: string[] = [];

  data.discoveries.forEach((d, idx) => {
    const dId = discoveryNodeId(d);
    const linksAttr = formatLinksAttr(linkIndex, dId);
    const matchedTerr = (d.territories ?? []).find((t) => branchBySlug.has(normalizeSlugKey(t)));
    const br = matchedTerr ? branchBySlug.get(normalizeSlugKey(matchedTerr)) : undefined;

    let fx: number;
    let fy: number;
    if (br) {
      const k = normalizeSlugKey(br.project.slug);
      const slot = discSlots.get(k) ?? 0;
      discSlots.set(k, slot + 1);
      const tip = br.mainCurve.p3;
      fx = Math.max(58, Math.min(W - 140, tip.x + Math.cos(br.dirAngle) * 32 + ((slot % 2) * 24 - 12)));
      fy = Math.max(58, tip.y - 26 - slot * 22);
    } else {
      fx = W * 0.2 + ((idx * 237) % Math.round(W * 0.56));
      fy = 110 + (idx % 3) * 48;
    }

    const meta = d.proof_tier ? `Proof ${d.proof_tier}` : 'Web-grounded discovery';
    discoveryElements.push(`<g class="dr-g-node dr-tr-discovery"
      data-node-kind="discovery"
      data-node-id="${escXml(dId)}"
      data-links="${escXml(linksAttr)}"
      data-title="${escXml(d.title || d.slug)}"
      data-summary="${escXml(d.description || 'Research discovery note')}"
      data-meta="${escXml(meta)}"
      tabindex="0"
      role="button"
      aria-label="${escXml(`Discovery: ${d.title || d.slug}`)}"
      transform="translate(${fx.toFixed(1)}, ${fy.toFixed(1)})">
      <circle class="dr-tr-firefly" cx="0" cy="0" r="22" fill="url(#tr-firefly-glow)" />
      <circle cx="0" cy="0" r="5.0" fill="#fef08a" stroke="#f59e0b" stroke-width="1.1" />
      <circle cx="-1.3" cy="-1.3" r="1.6" fill="#ffffff" />
    </g>`);
  });

  // 9. Drifting Autumn Leaves falling gracefully toward the right graveyard sanctuary.
  const driftingSpecs = [
    { rx: 0.14, ry: 0.74, rot: -26, s: 0.88, fill: '#f59e0b' },
    { rx: 0.22, ry: 0.82, rot: 14, s: 0.8, fill: '#ea580c' },
    { rx: 0.71, ry: 0.68, rot: 34, s: 0.9, fill: '#fbbf24' },
    { rx: 0.78, ry: 0.74, rot: -18, s: 0.84, fill: '#f97316' },
    { rx: 0.83, ry: 0.79, rot: 42, s: 0.82, fill: '#ea580c' },
    { rx: 0.88, ry: 0.73, rot: -32, s: 0.78, fill: '#fbbf24' },
    { rx: 0.91, ry: 0.81, rot: 22, s: 0.76, fill: '#d97706' },
    { rx: 0.74, ry: 0.84, rot: 8, s: 0.78, fill: '#f59e0b' },
  ];
  const driftingLeavesSvg = driftingSpecs
    .map(
      (d) =>
        `<path class="dr-g-decor" d="M 0 0 C 3 -5, 9 -5.5, 15 0 C 9 5.5, 3 5, 0 0 Z" fill="${d.fill}" opacity="0.82" transform="translate(${(W * d.rx).toFixed(1)}, ${(H * d.ry).toFixed(1)}) rotate(${d.rot}) scale(${d.s})" />`
    )
    .join('');

  // 10. Peaceful Minimalist Weathered Stones (Graveyard — Extreme Right).
  const graveCenterX = Math.round(W * 0.89);
  const graveSpanW = Math.round(W * 0.14);
  const graveStartX = Math.round(graveCenterX - graveSpanW * 0.5);
  const graveCols = Math.max(2, Math.ceil(Math.max(1, data.graveyard.length) / 2));
  const graveyardElements: string[] = [];

  data.graveyard.forEach((g, idx) => {
    const gId = graveyardNodeId(g);
    const linksAttr = formatLinksAttr(linkIndex, gId);
    const col = idx % graveCols;
    const row = Math.floor(idx / graveCols);
    const gx = graveStartX + (graveCols === 1 ? graveSpanW * 0.5 : (col / Math.max(1, graveCols - 1)) * graveSpanW);
    const gy = groundY + 4 - (row % 2) * 44 + (col % 2) * 8;
    const label = truncateLabel(g.title || g.slug, 14);
    const meta = [g.original_layer ? `From ${g.original_layer}` : 'Retired', g.retired_reason].filter(Boolean).join(' · ');

    const isCairn = idx % 2 === 1;
    const shape = isCairn
      ? `<ellipse cx="0" cy="4" rx="18" ry="5" fill="var(--tr-soil-shadow)" />
         <ellipse cx="0" cy="-2" rx="15" ry="7" fill="url(#tr-stone)" stroke="var(--tr-stone-stroke)" stroke-width="1.2" />
         <ellipse cx="0.5" cy="-12" rx="10.5" ry="5.5" fill="url(#tr-stone)" stroke="var(--tr-stone-stroke)" stroke-width="1.2" />
         <ellipse cx="-0.5" cy="-19.5" rx="6.5" ry="3.8" fill="url(#tr-stone)" stroke="var(--tr-stone-stroke)" stroke-width="1.1" />`
      : `<ellipse cx="0" cy="4" rx="18" ry="4.8" fill="var(--tr-soil-shadow)" />
         <path d="M -14 3 L -14 -16 A 14 14 0 0 1 14 -16 L 14 3 Z" fill="url(#tr-stone)" stroke="var(--tr-stone-stroke)" stroke-width="1.3" />
         <path d="M -10 -25 Q -2 -32 8 -26" fill="none" stroke="var(--tr-stone-moss)" stroke-width="3" stroke-linecap="round" />`;

    graveyardElements.push(`<g class="dr-g-node dr-tr-stone"
      data-node-kind="graveyard"
      data-node-id="${escXml(gId)}"
      data-links="${escXml(linksAttr)}"
      data-title="${escXml(g.title || g.slug)}"
      data-summary="${escXml(g.retired_reason || 'Retired memory resting peacefully')}"
      data-meta="${escXml(meta)}"
      tabindex="0"
      role="button"
      aria-label="${escXml(`Graveyard: ${g.title || g.slug}`)}"
      transform="translate(${gx.toFixed(1)}, ${gy.toFixed(1)})">
      ${shape}
      <text x="0" y="20" text-anchor="middle" font-size="11.5" font-weight="580" fill="var(--tr-label-muted)" font-family="var(--dr-font)">${escXml(label)}</text>
    </g>`);
  });

  // Fine editorial meadow grass blades hugging the trunk root collar.
  const grassSpan = Math.round(W * 0.14);
  const grassBlades = Array.from({ length: 56 }, (_, i) => {
    const gx = trunkX - grassSpan + (i / 55) * grassSpan * 2 + ((i * 13) % 7) - 3;
    const distFromCenter = Math.abs(gx - trunkX) / grassSpan;
    const h = (18 + ((i * 23) % 32)) * (1.14 - distFromCenter * 0.56);
    const lean = (gx - trunkX) * 0.14 + ((i % 3) - 1) * 5;
    const col = i % 3 === 0 ? 'var(--tr-grass-1)' : i % 3 === 1 ? 'var(--tr-grass-2)' : 'var(--tr-grass-3)';
    return `<path d="M ${gx.toFixed(1)} ${(groundY + 14).toFixed(1)} Q ${(gx + lean * 0.45).toFixed(1)} ${(groundY + 14 - h * 0.55).toFixed(1)} ${(gx + lean).toFixed(1)} ${(groundY + 14 - h).toFixed(1)}" fill="none" stroke="${col}" stroke-width="${(1.1 + (i % 2) * 0.5).toFixed(1)}" stroke-linecap="round" opacity="0.72" />`;
  }).join('');

  // Organic bark grain curves etched along the main trunk (stopping cleanly at the fork).
  const barkGrains = [
    `M ${(trunkX - 22).toFixed(1)} ${(groundY - 6).toFixed(1)} C ${(trunkX - 24).toFixed(1)} ${(groundY - 120).toFixed(1)}, ${(trunkX - 10).toFixed(1)} ${(forkY + 130).toFixed(1)}, ${(forkX - 16).toFixed(1)} ${(forkY + 24).toFixed(1)}`,
    `M ${(trunkX - 4).toFixed(1)} ${(groundY + 2).toFixed(1)} C ${(trunkX - 8).toFixed(1)} ${(groundY - 135).toFixed(1)}, ${(trunkX + 4).toFixed(1)} ${(forkY + 115).toFixed(1)}, ${(forkX - 2).toFixed(1)} ${(forkY + 14).toFixed(1)}`,
    `M ${(trunkX + 16).toFixed(1)} ${(groundY - 4).toFixed(1)} C ${(trunkX + 12).toFixed(1)} ${(groundY - 125).toFixed(1)}, ${(trunkX + 20).toFixed(1)} ${(forkY + 135).toFixed(1)}, ${(forkX + 14).toFixed(1)} ${(forkY + 24).toFixed(1)}`,
  ];

  // Structural primary boughs (non-interactive architectural skeleton, pointer-events: none).
  const structuralBoughsSvg = structuralBoughs
    .map(
      (b) =>
        `<path d="${taperedBranchPath(b.curve, b.baseW, b.tipW, 18)}" fill="url(#tr-bark)" />
         <path d="${spinePathD(b.curve)}" fill="none" stroke="var(--tr-grain-hi)" stroke-width="1.8" stroke-linecap="round" opacity="0.45" />`
    )
    .join('');

  // Render clickable project sub-branches & twigs (below leaves in z-order so leaves always win hover!).
  const projectBranchElements = branches
    .map((br) => {
      const baseW = Math.min(18, 10 + Math.sqrt(br.richness) * 1.8);
      const linksAttr = formatLinksAttr(linkIndex, br.nodeId);
      const metaParts: string[] = [];
      if (br.epCount > 0) metaParts.push(`${br.epCount} episode${br.epCount === 1 ? '' : 's'}`);
      if (br.project.adr_count > 0) metaParts.push(`${br.project.adr_count} ADR${br.project.adr_count === 1 ? '' : 's'}`);
      const metaText = metaParts.join(' · ') || 'Project branch';

      const twigsSvg = br.twigs
        .map((tw) => `<path d="${taperedBranchPath(tw, Math.max(4, baseW * 0.36), 1.0, 12)}" fill="url(#tr-sub-bark)" />`)
        .join('');

      const budsSvg =
        br.epCount === 0
          ? br.twigs
              .map(
                (tw) =>
                  `<circle cx="${tw.p3.x.toFixed(1)}" cy="${tw.p3.y.toFixed(1)}" r="3.4" fill="#fbbf24" opacity="0.72" />`
              )
              .join('')
          : '';

      return `<g class="dr-g-node dr-tr-branch"
        data-node-kind="project"
        data-node-id="${escXml(br.nodeId)}"
        data-links="${escXml(linksAttr)}"
        data-title="${escXml(br.project.title || br.project.slug)}"
        data-summary="${escXml(br.project.description || 'Project memory branch')}"
        data-meta="${escXml(metaText)}"
        tabindex="0"
        role="button"
        aria-label="${escXml(`Project: ${br.project.title || br.project.slug}`)}">
        <path d="${spinePathD(br.mainCurve)}" fill="none" stroke="transparent" stroke-width="20" stroke-linecap="round" />
        <path class="dr-tr-branch-highlight" d="${spinePathD(br.mainCurve)}" fill="none" stroke="#fbbf24" stroke-width="${(baseW * 0.65).toFixed(1)}" stroke-linecap="round" />
        <path d="${taperedBranchPath(br.mainCurve, baseW, 1.8, 16)}" fill="url(#tr-sub-bark)" />
        <path d="${spinePathD(br.mainCurve)}" fill="none" stroke="var(--tr-grain-hi)" stroke-width="1.2" stroke-linecap="round" opacity="0.55" />
        ${twigsSvg}
        ${budsSvg}
      </g>`;
    })
    .join('');

  // Render collision-free editorial project labels.
  const projectLabelElements = labelLayouts
    .map(
      (item) =>
        `<text class="dr-tr-branch-label dr-g-decor${item.secondary ? ' is-secondary' : ''}" x="${item.x.toFixed(1)}" y="${item.y.toFixed(1)}" text-anchor="middle">${escXml(item.text)}</text>`
    )
    .join('');

  const hud = renderGraphFloatingHud([
    { label: 'Branches · Projects', color: '#653619' },
    { label: 'Leaves · Episodes', color: '#f59e0b' },
    { label: 'Lifelines · Internal Insights', color: '#8b5cf6' },
    { label: 'Fruits · Skills', color: '#fb923c' },
    { label: 'Fireflies · External Insights', color: '#fde047', border: '#d97706' },
    { label: 'Graveyard', color: '#a8a29e' },
  ]);

  const dirLabel = truncateLabel(data.projectsDir, 44);

  return `<div class="dr-graph-shell dr-graph-tree" data-graph-mode="tree">
    <style>${treeCSS()}</style>
    ${hud}
    <div class="dr-graph-viewport" data-graph-viewport>
      <svg class="dr-graph-svg" viewBox="0 0 ${W} ${H}" preserveAspectRatio="xMidYMid meet" data-base-width="${W}" data-base-height="${H}" role="img" aria-label="Memory World Tree interactive visualization">
        <defs>
          <linearGradient id="tr-bark" x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" style="stop-color: var(--tr-trunk-dark)" />
            <stop offset="46%" style="stop-color: var(--tr-trunk-mid)" />
            <stop offset="100%" style="stop-color: var(--tr-trunk-light)" />
          </linearGradient>
          <linearGradient id="tr-sub-bark" x1="0%" y1="0%" x2="100%" y2="0%">
            <stop offset="0%" style="stop-color: var(--tr-sub-dark)" />
            <stop offset="100%" style="stop-color: var(--tr-sub-light)" />
          </linearGradient>
          <linearGradient id="tr-stone" x1="0%" y1="0%" x2="0%" y2="100%">
            <stop offset="0%" style="stop-color: var(--tr-stone-1)" />
            <stop offset="100%" style="stop-color: var(--tr-stone-2)" />
          </linearGradient>
          <radialGradient id="tr-fruit-jewel" cx="35%" cy="30%" r="70%">
            <stop offset="0%" stop-color="#fef3c7" />
            <stop offset="48%" stop-color="#fb923c" />
            <stop offset="100%" stop-color="#e11d48" />
          </radialGradient>
          <radialGradient id="tr-firefly-glow" cx="50%" cy="50%" r="50%">
            <stop offset="0%" stop-color="#fef08a" stop-opacity="0.82" />
            <stop offset="50%" stop-color="#fbbf24" stop-opacity="0.25" />
            <stop offset="100%" stop-color="#fbbf24" stop-opacity="0" />
          </radialGradient>
          <filter id="tr-glow" x="-30%" y="-30%" width="160%" height="160%">
            <feGaussianBlur stdDeviation="2.6" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
        </defs>

        <g class="dr-graph-stage" data-graph-stage>
          <!-- Soft ground shadows beneath roots & Graveyard -->
          <ellipse class="dr-g-decor dr-tr-structural" cx="${trunkX}" cy="${(groundY + 24).toFixed(1)}" rx="${Math.round(W * 0.17)}" ry="22" fill="var(--tr-soil-shadow)" aria-hidden="true" />
          <ellipse class="dr-g-decor dr-tr-structural" cx="${graveCenterX}" cy="${(groundY + 18).toFixed(1)}" rx="${Math.round(W * 0.08)}" ry="14" fill="var(--tr-soil-shadow)" opacity="0.7" aria-hidden="true" />

          <!-- Non-interactive Sculptural Trunk, Roots & 4 Structural Primary Boughs -->
          <g class="dr-tr-trunk dr-tr-structural" aria-hidden="true">
            ${rootCurves.map((r) => `<path d="${taperedBranchPath(r.curve, r.w0, r.w1, 14)}" fill="url(#tr-bark)" />`).join('')}
            <path d="${taperedBranchPath(trunkSpine, 86, 44, 18)}" fill="url(#tr-bark)" />
            <circle cx="${forkX}" cy="${(forkY + 4).toFixed(1)}" r="22" fill="url(#tr-bark)" />
            ${barkGrains.map((d) => `<path d="${d}" fill="none" stroke="var(--tr-grain)" stroke-width="2.4" stroke-linecap="round" />`).join('')}
            ${structuralBoughsSvg}
            ${orphanShootSvg}
          </g>

          <!-- Clickable Project Sub-Branches & Twigs (below leaves in z-order) -->
          <g class="dr-tr-branches">
            ${projectBranchElements}
          </g>

          <!-- Fine Editorial Grass Tufts & Drifting Autumn Leaves (non-interactive) -->
          <g class="dr-g-decor dr-tr-structural" aria-hidden="true">
            ${grassBlades}
            ${driftingLeavesSvg}
          </g>

          <!-- Delicate Luminous Schema Lifelines -->
          <g class="dr-tr-schemas">
            ${schemaElements.join('')}
          </g>

          <!-- Non-Overlapping Fibonacci Phyllotaxis Leaves (= Episodes, cleanly ON TOP for effortless click/hover!) -->
          <g class="dr-tr-leaves">
            ${leaves.map((l) => renderBotanicalLeaf(l, formatLinksAttr(linkIndex, l.nodeId))).join('')}
          </g>

          <!-- Hanging Jewel Fruits (= Skills) -->
          <g class="dr-tr-skills">
            ${skillElements.join('')}
          </g>

          <!-- Subtle Glowing Fireflies (= Discoveries) -->
          <g class="dr-tr-discoveries">
            ${discoveryElements.join('')}
          </g>

          <!-- Peaceful Graveyard Stones (Extreme Right) -->
          <g class="dr-tr-graveyard">
            ${graveyardElements.join('')}
            ${
              data.graveyard.length === 0
                ? `<g class="dr-g-decor dr-tr-structural" transform="translate(${graveCenterX}, ${(groundY + 6).toFixed(1)})" aria-hidden="true" opacity="0.65">
                    <ellipse cx="-18" cy="0" rx="12" ry="5" fill="url(#tr-stone)" stroke="var(--tr-stone-stroke)" stroke-width="1.1" />
                    <ellipse cx="8" cy="3" rx="15" ry="6.2" fill="url(#tr-stone)" stroke="var(--tr-stone-stroke)" stroke-width="1.1" />
                    <ellipse cx="28" cy="1" rx="9" ry="4" fill="url(#tr-stone)" stroke="var(--tr-stone-stroke)" stroke-width="1" />
                  </g>`
                : ''
            }
            <text class="dr-g-decor dr-tr-structural" x="${graveCenterX}" y="${(groundY + 46).toFixed(1)}" text-anchor="middle" font-size="12" font-weight="620" letter-spacing="0.06em" fill="var(--tr-label-muted)" font-family="var(--dr-font)" aria-hidden="true">GRAVEYARD</text>
          </g>

          <!-- Zero-Collision Editorial Project Labels (non-interactive, pointer-events: none) -->
          <g class="dr-tr-structural" aria-hidden="true">
            ${projectLabelElements}
          </g>

          <!-- Trunk Root Label (= projects_dir) -->
          <text class="dr-g-decor dr-tr-structural" x="${trunkX}" y="${(groundY + 68).toFixed(1)}" text-anchor="middle" font-size="15" font-weight="640" fill="var(--tr-label-muted)" font-family="var(--dr-mono)" aria-hidden="true">${escXml(dirLabel)}</text>

          ${
            projCount === 0
              ? `<text class="dr-g-decor dr-tr-structural" x="${forkX}" y="${Math.round(H * 0.24)}" text-anchor="middle" font-size="16" font-weight="600" fill="var(--tr-label-muted)" font-family="var(--dr-font)" aria-hidden="true">Run a dream cycle to grow branches &amp; leaves</text>`
              : ''
          }
        </g>
      </svg>
      <div class="dr-graph-tooltip" data-graph-tooltip role="tooltip" hidden></div>
    </div>
  </div>`;
}

// Track active cleanup disposers per container so switching Tree <-> Cosmos never leaks rAF loops or listeners.
const activeGraphDisposers = new WeakMap<HTMLElement, () => void>();

export function attachGraphInteractions(
  container: HTMLElement,
  onSelect: (kind: string, id: string) => void
): () => void {
  const prevDispose = activeGraphDisposers.get(container);
  if (prevDispose) prevDispose();

  // Delegate directly to the 60 FPS 3D Interactive Spiral Galaxy engine when Cosmos canvas is mounted!
  if (container.querySelector('[data-cosmos-canvas]')) {
    const disposeCosmos = mountCosmos3D(container, onSelect);
    const wrappedDispose = (): void => {
      disposeCosmos();
      activeGraphDisposers.delete(container);
    };
    activeGraphDisposers.set(container, wrappedDispose);
    return wrappedDispose;
  }

  const controller = new AbortController();
  const { signal } = controller;

  const viewport = container.querySelector<HTMLElement>('[data-graph-viewport]');
  const svg = container.querySelector<SVGSVGElement>('svg.dr-graph-svg');
  const stage = container.querySelector<SVGGElement>('[data-graph-stage]');
  const tooltip = container.querySelector<HTMLElement>('[data-graph-tooltip]');
  const zoomLabel = container.querySelector<HTMLElement>('[data-graph-zoom-label]');

  if (!viewport || !svg || !stage) return () => {};

  const baseW = Number(svg.dataset.baseWidth) || 1860;
  const baseH = Number(svg.dataset.baseHeight) || 1180;

  // Silky-smooth exponential zoom + rAF lerp camera state (0.18 smoothing factor, maxZoom = 8.0!).
  let currScale = 1;
  let currTx = 0;
  let currTy = 0;
  let targetScale = 1;
  let targetTx = 0;
  let targetTy = 0;
  let rafId = 0;
  let dragResetTimer = 0;
  const minScale = 0.5;
  const maxScale = 8.0;

  const applyTransform = (): void => {
    stage.setAttribute(
      'transform',
      `translate(${currTx.toFixed(2)} ${currTy.toFixed(2)}) scale(${currScale.toFixed(4)})`
    );
    stage.classList.toggle('is-zoomed-in', currScale >= 1.65);
    if (zoomLabel) {
      zoomLabel.textContent = `${Math.round(currScale * 100)}%`;
    }
  };

  const ensureLerpLoop = (): void => {
    if (rafId || signal.aborted) return;
    const tick = (): void => {
      if (signal.aborted || !svg.isConnected) {
        rafId = 0;
        return;
      }
      const lerp = 0.18;
      currScale += (targetScale - currScale) * lerp;
      currTx += (targetTx - currTx) * lerp;
      currTy += (targetTy - currTy) * lerp;

      const settled =
        Math.abs(targetScale - currScale) < 0.0008 &&
        Math.abs(targetTx - currTx) < 0.08 &&
        Math.abs(targetTy - currTy) < 0.08;

      if (settled) {
        currScale = targetScale;
        currTx = targetTx;
        currTy = targetTy;
        applyTransform();
        rafId = 0;
        return;
      }
      applyTransform();
      rafId = window.requestAnimationFrame(tick);
    };
    rafId = window.requestAnimationFrame(tick);
  };

  const dispose = (): void => {
    if (rafId) {
      window.cancelAnimationFrame(rafId);
      rafId = 0;
    }
    if (dragResetTimer) {
      window.clearTimeout(dragResetTimer);
      dragResetTimer = 0;
    }
    controller.abort();
    activeGraphDisposers.delete(container);
  };
  activeGraphDisposers.set(container, dispose);

  const clientToSvgCoords = (clientX: number, clientY: number): Point => {
    const rect = svg.getBoundingClientRect();
    if (rect.width === 0 || rect.height === 0) return { x: baseW * 0.5, y: baseH * 0.5 };
    const viewRatio = baseW / baseH;
    const rectRatio = rect.width / rect.height;
    let renderedW = rect.width;
    let renderedH = rect.height;
    let offsetX = 0;
    let offsetY = 0;
    if (rectRatio > viewRatio) {
      renderedW = rect.height * viewRatio;
      offsetX = (rect.width - renderedW) * 0.5;
    } else {
      renderedH = rect.width / viewRatio;
      offsetY = (rect.height - renderedH) * 0.5;
    }
    return {
      x: ((clientX - rect.left - offsetX) / renderedW) * baseW,
      y: ((clientY - rect.top - offsetY) / renderedH) * baseH,
    };
  };

  const zoomAtTarget = (factor: number, focalSvgPoint: Point): void => {
    const nextScale = Math.max(minScale, Math.min(maxScale, targetScale * factor));
    const ratio = nextScale / targetScale;
    targetTx = focalSvgPoint.x - (focalSvgPoint.x - targetTx) * ratio;
    targetTy = focalSvgPoint.y - (focalSvgPoint.y - targetTy) * ratio;
    targetScale = nextScale;
    ensureLerpLoop();
  };

  container.querySelectorAll<HTMLButtonElement>('[data-graph-action]').forEach((btn) => {
    btn.addEventListener(
      'click',
      () => {
        const action = btn.dataset.graphAction;
        const center: Point = { x: baseW * 0.5, y: baseH * 0.5 };
        if (action === 'zoom-in') {
          zoomAtTarget(1.32, center);
        } else if (action === 'zoom-out') {
          zoomAtTarget(0.75, center);
        } else if (action === 'reset') {
          targetScale = 1;
          targetTx = 0;
          targetTy = 0;
          ensureLerpLoop();
        }
      },
      { signal }
    );
  });

  // Smooth exponential wheel zoom (works cleanly with both trackpads and mouse wheels).
  viewport.addEventListener(
    'wheel',
    (ev: WheelEvent) => {
      ev.preventDefault();
      const clampedDelta = Math.max(-120, Math.min(120, ev.deltaY));
      const factor = Math.exp(-clampedDelta * 0.0014);
      const focal = clientToSvgCoords(ev.clientX, ev.clientY);
      zoomAtTarget(factor, focal);
    },
    { passive: false, signal }
  );

  let pointerDown = false;
  let dragged = false;
  let activePointerId = -1;
  let startClientX = 0;
  let startClientY = 0;
  let startTargetTx = 0;
  let startTargetTy = 0;

  viewport.addEventListener(
    'pointerdown',
    (ev: PointerEvent) => {
      if (ev.button !== 0) return;
      pointerDown = true;
      dragged = false;
      activePointerId = ev.pointerId;
      startClientX = ev.clientX;
      startClientY = ev.clientY;
      startTargetTx = targetTx;
      startTargetTy = targetTy;
    },
    { signal }
  );

  viewport.addEventListener(
    'pointermove',
    (ev: PointerEvent) => {
      if (!pointerDown || ev.pointerId !== activePointerId) return;
      const dxClient = ev.clientX - startClientX;
      const dyClient = ev.clientY - startClientY;
      if (!dragged && Math.hypot(dxClient, dyClient) > 4) {
        dragged = true;
        viewport.classList.add('is-dragging');
        try {
          viewport.setPointerCapture(ev.pointerId);
        } catch {
          // Ignore
        }
        hideTooltip();
      }
      if (dragged) {
        const p0 = clientToSvgCoords(startClientX, startClientY);
        const p1 = clientToSvgCoords(ev.clientX, ev.clientY);
        targetTx = startTargetTx + (p1.x - p0.x);
        targetTy = startTargetTy + (p1.y - p0.y);
        ensureLerpLoop();
      }
    },
    { signal }
  );

  const endDrag = (ev: PointerEvent): void => {
    if (!pointerDown || ev.pointerId !== activePointerId) return;
    pointerDown = false;
    viewport.classList.remove('is-dragging');
    try {
      if (viewport.hasPointerCapture(ev.pointerId)) {
        viewport.releasePointerCapture(ev.pointerId);
      }
    } catch {
      // Ignore
    }
    if (dragged) {
      if (dragResetTimer) window.clearTimeout(dragResetTimer);
      dragResetTimer = window.setTimeout(() => {
        dragResetTimer = 0;
        dragged = false;
      }, 30);
    }
  };

  viewport.addEventListener('pointerup', endDrag, { signal });
  viewport.addEventListener('pointercancel', endDrag, { signal });

  const allNodes = Array.from(stage.querySelectorAll<SVGElement>('[data-node-kind]'));
  const allEdges = Array.from(stage.querySelectorAll<SVGElement>('[data-edge-links]'));
  const reverseLinks = new Map<string, Set<string>>();

  for (const node of allNodes) {
    const id = node.dataset.nodeId || '';
    const links = (node.dataset.links || '')
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    for (const target of links) {
      let set = reverseLinks.get(target);
      if (!set) {
        set = new Set<string>();
        reverseLinks.set(target, set);
      }
      set.add(id);
    }
  }

  const clearHighlight = (): void => {
    stage.classList.remove('is-dimming');
    for (const node of allNodes) {
      node.classList.remove('is-active', 'is-linked');
    }
    for (const edge of allEdges) {
      edge.classList.remove('is-linked');
    }
  };

  const highlightNode = (activeNode: SVGElement): void => {
    const activeId = activeNode.dataset.nodeId || '';
    const related = new Set<string>([activeId]);
    const rawLinks = activeNode.dataset.links || '';
    for (const id of rawLinks.split(',')) {
      const trimmed = id.trim();
      if (trimmed) related.add(trimmed);
    }
    const rev = reverseLinks.get(activeId);
    if (rev) {
      for (const id of rev) related.add(id);
    }

    stage.classList.add('is-dimming');
    for (const node of allNodes) {
      const id = node.dataset.nodeId || '';
      const isSelf = node === activeNode;
      node.classList.toggle('is-active', isSelf);
      node.classList.toggle('is-linked', !isSelf && related.has(id));
    }
    for (const edge of allEdges) {
      const endpoints = (edge.dataset.edgeLinks || '')
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
      const linked = endpoints.length > 0 && endpoints.every((id) => related.has(id));
      edge.classList.toggle('is-linked', linked);
    }
  };

  const hideTooltip = (): void => {
    if (!tooltip) return;
    tooltip.classList.remove('is-visible');
    tooltip.hidden = true;
  };

  const positionTooltip = (clientX: number, clientY: number): void => {
    if (!tooltip || tooltip.hidden) return;
    const vpRect = viewport.getBoundingClientRect();
    const tipRect = tooltip.getBoundingClientRect();
    const pad = 10;
    let left = clientX - vpRect.left + 14;
    let top = clientY - vpRect.top - tipRect.height - 12;

    if (left + tipRect.width > vpRect.width - pad) {
      left = clientX - vpRect.left - tipRect.width - 14;
    }
    if (left < pad) left = pad;
    if (top < pad) {
      top = clientY - vpRect.top + 16;
    }
    if (top + tipRect.height > vpRect.height - pad) {
      top = Math.max(pad, vpRect.height - tipRect.height - pad);
    }
    tooltip.style.left = `${Math.round(left)}px`;
    tooltip.style.top = `${Math.round(top)}px`;
  };

  const showTooltipForNode = (node: SVGElement, clientX?: number, clientY?: number): void => {
    if (!tooltip || dragged) return;
    const kind = (node.dataset.nodeKind || 'project') as GraphNodeKind;
    const kindLabel = KIND_LABELS[kind] || kind;
    const title = node.dataset.title || node.dataset.nodeId || '';
    const summary = node.dataset.summary || '';
    const meta = node.dataset.meta || '';

    tooltip.innerHTML = `
      <div class="dr-graph-tip-head">
        <span class="dr-graph-tip-kind" data-kind="${escXml(kind)}">${escXml(kindLabel)}</span>
        <span class="dr-graph-tip-title">${escXml(title)}</span>
      </div>
      ${summary ? `<div class="dr-graph-tip-summary">${escXml(summary)}</div>` : ''}
      ${meta ? `<div class="dr-graph-tip-meta">${escXml(meta)}</div>` : ''}
    `;
    tooltip.hidden = false;
    tooltip.classList.add('is-visible');

    if (typeof clientX === 'number' && typeof clientY === 'number') {
      positionTooltip(clientX, clientY);
    } else {
      const rect = node.getBoundingClientRect();
      positionTooltip(rect.left + rect.width * 0.5, rect.top);
    }
  };

  for (const node of allNodes) {
    node.addEventListener(
      'pointerenter',
      (ev: PointerEvent) => {
        if (dragged) return;
        highlightNode(node);
        showTooltipForNode(node, ev.clientX, ev.clientY);
      },
      { signal }
    );

    node.addEventListener(
      'pointermove',
      (ev: PointerEvent) => {
        if (dragged) return;
        positionTooltip(ev.clientX, ev.clientY);
      },
      { signal }
    );

    node.addEventListener(
      'pointerleave',
      () => {
        clearHighlight();
        hideTooltip();
      },
      { signal }
    );

    node.addEventListener(
      'focusin',
      () => {
        highlightNode(node);
        showTooltipForNode(node);
      },
      { signal }
    );

    node.addEventListener(
      'focusout',
      () => {
        clearHighlight();
        hideTooltip();
      },
      { signal }
    );

    node.addEventListener(
      'click',
      (ev: MouseEvent) => {
        if (dragged) return;
        ev.stopPropagation();
        const kind = node.dataset.nodeKind;
        const id = node.dataset.nodeId;
        if (kind && id) {
          onSelect(kind, id);
        }
      },
      { signal }
    );

    node.addEventListener(
      'keydown',
      (ev: KeyboardEvent) => {
        if (ev.key === 'Enter' || ev.key === ' ') {
          ev.preventDefault();
          const kind = node.dataset.nodeKind;
          const id = node.dataset.nodeId;
          if (kind && id) {
            onSelect(kind, id);
          }
        }
      },
      { signal }
    );
  }

  return dispose;
}
