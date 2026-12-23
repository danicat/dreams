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

import {
  buildGraphLinkIndex,
  discoveryNodeId,
  episodeNodeId,
  escXml,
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
  type GraphNodeKind,
  type MemoryGraphData,
  type NormalizedMemoryGraph,
} from './graph_types';

interface Vec3 {
  x: number;
  y: number;
  z: number;
}

interface GalaxyNode {
  id: string;
  kind: GraphNodeKind;
  title: string;
  summary: string;
  meta: string;
  pos: Vec3;
  // Expanded 3D position used when this node's parent cluster is locked (fans out tight satellites)
  fannedPos: Vec3;
  parentProjectId: string | null;
  baseRadius: number;
  color: string;
  coreColor: string;
  isLandmark?: boolean;
  isDraft?: boolean;
  links: Set<string>;
  tailDir?: Vec3;
}

interface GalaxyThread {
  aId: string;
  bId: string;
  aNode: GalaxyNode;
  bNode: GalaxyNode;
  color: string;
}

interface GalaxySchemaArc {
  nodeId: string;
  segments: Array<{ p0: Vec3; ctrl: Vec3; p1: Vec3 }>;
  apex: Vec3;
  color: string;
  isPromo: boolean;
}

interface NebulaCloud {
  pos: Vec3;
  radius: number;
  spriteKey: string;
  alpha: number;
}

interface BgStar {
  pos: Vec3;
  size: number;
  color: string;
  alpha: number;
}

interface ProjectedPoint {
  sx: number;
  sy: number;
  depth: number;
  scale: number;
  visible: boolean;
}

// Module-level registry connecting renderCosmosGraph() HTML output to mountCosmos3D().
const cosmosPayloadRegistry = new Map<string, NormalizedMemoryGraph>();
let cosmosIdCounter = 0;

// Refined stellar spectral/nebula hues for project main-sequence stars.
const STAR_HUES = [
  '#7dd3fc', // sky-blue B-type
  '#a5b4fc', // periwinkle A-type
  '#6ee7b7', // emerald-mint
  '#fde68a', // golden G-type
  '#fda4af', // rose-coral
  '#d8b4fe', // amethyst-violet
  '#fdba74', // amber K-type
  '#67e8f9', // cyan
  '#93c5fd', // ice-blue
  '#f9a8d4', // magenta-pink
];

function cosmosCSS(): string {
  return `
${sharedGraphBaseCSS()}
.dr-graph-cosmos {
  background: #050711;
  --cs-hud-bg: rgba(8, 11, 24, 0.76);
  --cs-hud-border: rgba(148, 163, 184, 0.2);
  --cs-hud-text: #dbe4f3;
  --cs-hud-btn-hover: rgba(148, 163, 184, 0.2);
}

.dr-graph-cosmos .dr-graph-hud-left,
.dr-graph-cosmos .dr-graph-hud-right {
  background: var(--cs-hud-bg);
  border: 1px solid var(--cs-hud-border);
  color: var(--cs-hud-text);
}

.dr-graph-cosmos .dr-graph-btn:hover {
  background: var(--cs-hud-btn-hover);
  border-color: var(--cs-hud-border);
}

.dr-graph-cosmos .dr-graph-hint {
  background: rgba(8, 11, 24, 0.68);
  border: 1px solid rgba(148, 163, 184, 0.16);
  color: #94a3b8;
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
}

.dr-cosmos-lock-pill {
  position: absolute;
  bottom: 10px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 14;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  max-width: calc(100% - 24px);
  padding: 5px 8px 5px 11px;
  border-radius: 999px;
  background: rgba(10, 14, 30, 0.88);
  border: 1px solid rgba(148, 163, 184, 0.28);
  color: #e2e8f0;
  font-size: 11px;
  line-height: 1.25;
  backdrop-filter: blur(10px);
  -webkit-backdrop-filter: blur(10px);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.42);
  pointer-events: auto;
}

.dr-cosmos-lock-pill[hidden] {
  display: none;
}

.dr-cosmos-lock-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dr-cosmos-lock-text strong {
  color: #f8fafc;
  font-weight: 650;
}

.dr-cosmos-lock-sub {
  color: #94a3b8;
}

.dr-cosmos-lock-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 22px;
  padding: 0 8px;
  border-radius: 999px;
  border: 1px solid rgba(125, 211, 252, 0.38);
  background: rgba(56, 189, 248, 0.18);
  color: #e0f2fe;
  font: inherit;
  font-size: 10.5px;
  font-weight: 620;
  cursor: pointer;
  flex-shrink: 0;
  transition: background 120ms ease, border-color 120ms ease;
}

.dr-cosmos-lock-btn:hover {
  background: rgba(56, 189, 248, 0.32);
  border-color: rgba(125, 211, 252, 0.65);
}

.dr-cosmos-unlock-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  padding: 0;
  border-radius: 999px;
  border: 1px solid rgba(148, 163, 184, 0.24);
  background: rgba(148, 163, 184, 0.1);
  color: #cbd5e1;
  font: inherit;
  font-size: 13px;
  line-height: 1;
  cursor: pointer;
  flex-shrink: 0;
  transition: background 120ms ease, color 120ms ease;
}

.dr-cosmos-unlock-btn:hover {
  background: rgba(148, 163, 184, 0.24);
  color: #ffffff;
}
`;
}

// Deterministic pseudo-random generator (Mulberry32) so galaxy geometry is 100% stable across renders.
function mulberry32(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function hexToRgb(hex: string): [number, number, number] {
  const clean = hex.replace('#', '');
  const num = parseInt(clean.length === 3 ? clean.split('').map((c) => c + c).join('') : clean, 16);
  return [(num >> 16) & 255, (num >> 8) & 255, num & 255];
}

function createGlowSprite(hex: string, innerAlpha: number, midStop: number): HTMLCanvasElement {
  const size = 96;
  const c = document.createElement('canvas');
  c.width = size;
  c.height = size;
  const g = c.getContext('2d');
  if (!g) return c;
  const [r, gr, b] = hexToRgb(hex);
  const half = size * 0.5;
  const grad = g.createRadialGradient(half, half, 0, half, half, half);
  grad.addColorStop(0, `rgba(${r},${gr},${b},${innerAlpha})`);
  grad.addColorStop(midStop, `rgba(${r},${gr},${b},${(innerAlpha * 0.42).toFixed(3)})`);
  grad.addColorStop(0.72, `rgba(${r},${gr},${b},${(innerAlpha * 0.1).toFixed(3)})`);
  grad.addColorStop(1, `rgba(${r},${gr},${b},0)`);
  g.fillStyle = grad;
  g.fillRect(0, 0, size, size);
  return c;
}

function buildGalaxyScene(data: NormalizedMemoryGraph): {
  nodes: GalaxyNode[];
  nodeById: Map<string, GalaxyNode>;
  clusterMembers: Map<string, Set<string>>;
  threads: GalaxyThread[];
  schemaArcs: GalaxySchemaArc[];
  nebulaClouds: NebulaCloud[];
  bgStars: BgStar[];
} {
  const linkIndex = buildGraphLinkIndex(data);
  const rng = mulberry32(hashString(data.projectsDir + ':' + data.projects.length + ':' + data.episodes.length));

  const nodes: GalaxyNode[] = [];
  const nodeById = new Map<string, GalaxyNode>();
  const projectBySlug = new Map<string, GalaxyNode>();
  const clusterMembers = new Map<string, Set<string>>();
  const threads: GalaxyThread[] = [];
  const schemaArcs: GalaxySchemaArc[] = [];

  const getLinks = (id: string): Set<string> => {
    const s = new Set<string>();
    const existing = linkIndex.linksByNode.get(id);
    if (existing) {
      for (const v of existing) s.add(v);
    }
    return s;
  };

  const addClusterMember = (projectId: string, memberId: string): void => {
    let set = clusterMembers.get(projectId);
    if (!set) {
      set = new Set<string>([projectId]);
      clusterMembers.set(projectId, set);
    }
    set.add(memberId);
  };

  // 1. Volumetric multi-layered nebula gas clouds along two logarithmic spiral arms + core.
  const nebulaClouds: NebulaCloud[] = [];
  nebulaClouds.push(
    { pos: { x: 0, y: 0, z: 0 }, radius: 220, spriteKey: 'neb-core', alpha: 0.24 },
    { pos: { x: 18, y: -10, z: -12 }, radius: 340, spriteKey: 'neb-indigo', alpha: 0.16 }
  );

  const armSprites = ['neb-indigo', 'neb-violet', 'neb-teal', 'neb-rose'];
  for (let arm = 0; arm < 2; arm++) {
    for (let i = 0; i < 24; i++) {
      const u = (i + 0.5) / 24;
      const theta = arm * Math.PI + u * 2.85 + (rng() - 0.5) * 0.28;
      const rad = 115 + u * 500 + (rng() - 0.5) * 70;
      nebulaClouds.push({
        pos: {
          x: Math.cos(theta) * rad,
          y: (rng() - 0.5) * (76 * (1 - u * 0.45)),
          z: Math.sin(theta) * rad,
        },
        radius: 130 + rng() * 140,
        spriteKey: armSprites[(i + arm * 2) % armSprites.length],
        alpha: 0.08 + rng() * 0.08,
      });
    }
  }
  nebulaClouds.push(
    { pos: { x: 720, y: 8, z: 0 }, radius: 240, spriteKey: 'neb-grave', alpha: 0.16 },
    { pos: { x: 760, y: -22, z: 95 }, radius: 180, spriteKey: 'neb-grave', alpha: 0.12 }
  );

  // 2. 1,200 depth-sorted background micro-stars (820 along the 3D spiral disk + 380 deep-field stars).
  const bgStars: BgStar[] = [];
  const spectralColors = ['#bfdbfe', '#f8fafc', '#e0e7ff', '#fef3c7', '#fed7aa', '#bae6fd'];
  for (let i = 0; i < 820; i++) {
    const arm = i % 2;
    const u = Math.pow(rng(), 0.78);
    const scatterAngle = (rng() - 0.5) * (0.95 + u * 0.75);
    const theta = arm * Math.PI + u * 3.1 + scatterAngle;
    const rad = 45 + u * 640 + (rng() - 0.5) * 90;
    const diskThick = 68 * Math.exp(-u * 1.1) + 18;
    bgStars.push({
      pos: {
        x: Math.cos(theta) * rad,
        y: (rng() - 0.5) * 2 * diskThick,
        z: Math.sin(theta) * rad,
      },
      size: 0.65 + Math.pow(rng(), 2.2) * 1.65,
      color: spectralColors[Math.floor(rng() * spectralColors.length)],
      alpha: 0.22 + rng() * 0.56,
    });
  }
  for (let i = 0; i < 380; i++) {
    const theta = rng() * Math.PI * 2;
    const phi = Math.acos(2 * rng() - 1);
    const rad = 820 + rng() * 680;
    bgStars.push({
      pos: {
        x: rad * Math.sin(phi) * Math.cos(theta),
        y: rad * Math.cos(phi),
        z: rad * Math.sin(phi) * Math.sin(theta),
      },
      size: 0.55 + Math.pow(rng(), 2.5) * 1.4,
      color: spectralColors[Math.floor(rng() * spectralColors.length)],
      alpha: 0.14 + rng() * 0.38,
    });
  }

  // 3. Place Projects as luminous Main-Sequence Stars across the wide 3D spiral disk.
  const degreeByProject = new Map<string, number>();
  for (const ep of data.episodes) {
    for (const t of ep.territories ?? []) {
      const k = normalizeSlugKey(t);
      degreeByProject.set(k, (degreeByProject.get(k) ?? 0) + 1);
    }
  }

  const projectNodes: GalaxyNode[] = [];
  const projCount = data.projects.length;
  data.projects.forEach((proj, idx) => {
    const slugKey = normalizeSlugKey(proj.slug);
    const h = hashString(proj.slug);
    const arm = idx % 2;
    const armRank = Math.floor(idx / 2);
    const armTotal = Math.max(1, Math.ceil(projCount / 2));
    const u = (armRank + 0.45) / armTotal;
    const theta = arm * Math.PI + u * 2.55 + ((h % 19) - 9) * 0.045;
    const rad = projCount <= 1 ? 0 : 185 + u * 405;
    const yElev = (((h >>> 8) % 100) / 100 - 0.5) * 150;

    const deg = degreeByProject.get(slugKey) ?? proj.episode_count ?? 0;
    const baseRadius = Math.min(11, 5.8 + Math.sqrt(Math.max(0, deg + proj.adr_count)) * 1.15);
    const color = STAR_HUES[idx % STAR_HUES.length];
    const id = projectNodeId(proj);

    const metaParts: string[] = [];
    if (deg > 0) metaParts.push(`${deg} episode${deg === 1 ? '' : 's'}`);
    if (proj.adr_count > 0) metaParts.push(`${proj.adr_count} ADR${proj.adr_count === 1 ? '' : 's'}`);

    const pos: Vec3 = { x: Math.cos(theta) * rad, y: yElev, z: Math.sin(theta) * rad };
    const gNode: GalaxyNode = {
      id,
      kind: 'project',
      title: proj.title || proj.slug,
      summary: proj.description || 'Project star system',
      meta: metaParts.join(' · ') || 'Project hub',
      pos,
      fannedPos: { ...pos },
      parentProjectId: id,
      baseRadius,
      color,
      coreColor: '#ffffff',
      links: getLinks(id),
    };
    projectNodes.push(gNode);
    nodes.push(gNode);
    nodeById.set(id, gNode);
    projectBySlug.set(slugKey, gNode);
    clusterMembers.set(id, new Set<string>([id]));
  });

  // Gentle 3D repulsion pass among project stars so clusters have spacious cosmic breathing room.
  for (let step = 0; step < 45; step++) {
    for (let i = 0; i < projectNodes.length; i++) {
      for (let j = i + 1; j < projectNodes.length; j++) {
        const a = projectNodes[i].pos;
        const b = projectNodes[j].pos;
        const dx = b.x - a.x;
        const dy = (b.y - a.y) * 1.4;
        const dz = b.z - a.z;
        const dist = Math.hypot(dx, dy, dz) || 1;
        const minGap = 172;
        if (dist < minGap) {
          const push = ((minGap - dist) / dist) * 0.24;
          a.x -= dx * push;
          a.y -= (dy / 1.4) * push * 0.5;
          a.z -= dz * push;
          b.x += dx * push;
          b.y += (dy / 1.4) * push * 0.5;
          b.z += dz * push;
        }
      }
    }
    for (const p of projectNodes) {
      const r = Math.hypot(p.pos.x, p.pos.z);
      if (r > 610) {
        p.pos.x *= 610 / r;
        p.pos.z *= 610 / r;
      }
      p.pos.y = Math.max(-88, Math.min(88, p.pos.y));
      p.fannedPos = { ...p.pos };
    }
  }

  // 4. Place Episodes as tiny sparkling star-motes in a tilted 3D cloud around their project star,
  //    plus compute a generous fanned-out 3D halo (fannedPos) used when their cluster is locked!
  const episodesByProject = new Map<string, GalaxyNode[]>();
  data.episodes.forEach((ep, idx) => {
    const epId = episodeNodeId(ep);
    const h = hashString(ep.id + ep.title);
    const isLandmark = /landmark|high|critical/i.test(ep.salience || '');

    const matchedProjects: GalaxyNode[] = [];
    for (const t of ep.territories ?? []) {
      const p = projectBySlug.get(normalizeSlugKey(t));
      if (p && !matchedProjects.includes(p)) matchedProjects.push(p);
    }

    let pos: Vec3;
    let fannedPos: Vec3;
    let color = '#cbd5e1';
    let parentProjectId: string | null = null;

    if (matchedProjects.length > 0) {
      const primary = matchedProjects[0];
      parentProjectId = primary.id;
      const list = episodesByProject.get(primary.id) ?? [];
      const slot = list.length;

      const golden = 2.399963229728653;
      const theta = slot * golden + (h % 13) * 0.31;
      const cloudR = 30 + Math.sqrt(slot + 1) * 16 + ((h >>> 6) % 14);
      const tilt = ((hashString(primary.id) % 100) / 100 - 0.5) * 0.9;
      const lx = Math.cos(theta) * cloudR;
      const lz = Math.sin(theta) * cloudR;
      const ly = (((h >>> 12) % 100) / 100 - 0.5) * 28;
      const ry = ly * Math.cos(tilt) - lz * Math.sin(tilt) * 0.45;
      const rz = ly * Math.sin(tilt) * 0.45 + lz * Math.cos(tilt);

      pos = {
        x: primary.pos.x + lx,
        y: primary.pos.y + ry,
        z: primary.pos.z + rz,
      };

      // Spacious golden-spiral fanned position when cluster is locked so every moon is effortlessly clickable.
      const fanR = 54 + Math.sqrt(slot + 1) * 26;
      const fanLx = Math.cos(theta) * fanR;
      const fanLz = Math.sin(theta) * fanR;
      const fanLy = (((h >>> 12) % 100) / 100 - 0.5) * 56;
      fannedPos = {
        x: primary.pos.x + fanLx,
        y: primary.pos.y + fanLy,
        z: primary.pos.z + fanLz,
      };
      color = isLandmark ? '#fef08a' : primary.color;

      for (const mp of matchedProjects) {
        addClusterMember(mp.id, epId);
      }
    } else {
      const theta = (idx / Math.max(1, data.episodes.length)) * Math.PI * 2 + 0.5;
      const rad = 520 + (h % 95);
      pos = {
        x: Math.cos(theta) * rad,
        y: (((h >>> 8) % 100) / 100 - 0.5) * 120,
        z: Math.sin(theta) * rad,
      };
      fannedPos = { ...pos };
      color = isLandmark ? '#fef08a' : '#94a3b8';
    }

    const summary = ep.salience
      ? `${ep.salience} episode${ep.date ? ` from ${ep.date}` : ''}`
      : ep.date
        ? `Captured on ${ep.date}`
        : 'Captured memory episode';
    const meta = [isLandmark ? 'Landmark' : ep.salience || 'Episode', ep.date].filter(Boolean).join(' · ');

    const epNode: GalaxyNode = {
      id: epId,
      kind: 'episode',
      title: ep.title || ep.id,
      summary,
      meta,
      pos,
      fannedPos,
      parentProjectId,
      baseRadius: isLandmark ? 3.5 : 2.0 + ((h >>> 4) % 14) * 0.1,
      color,
      coreColor: isLandmark ? '#ffffff' : '#f8fafc',
      isLandmark,
      links: getLinks(epId),
    };
    nodes.push(epNode);
    nodeById.set(epId, epNode);
    if (ep.id !== epId) nodeById.set(ep.id, epNode);

    if (parentProjectId) {
      const list = episodesByProject.get(parentProjectId) ?? [];
      list.push(epNode);
      episodesByProject.set(parentProjectId, list);
    }

    for (const p of matchedProjects) {
      threads.push({
        aId: epId,
        bId: p.id,
        aNode: epNode,
        bNode: p,
        color: p.color,
      });
    }
  });

  // 3D separation pass on fannedPos within each project cluster so locked satellites never stack.
  for (const [, sats] of episodesByProject) {
    for (let iter = 0; iter < 18; iter++) {
      for (let i = 0; i < sats.length; i++) {
        for (let j = i + 1; j < sats.length; j++) {
          const a = sats[i].fannedPos;
          const b = sats[j].fannedPos;
          const dx = b.x - a.x;
          const dy = b.y - a.y;
          const dz = b.z - a.z;
          const dist = Math.hypot(dx, dy, dz) || 1;
          const minSatGap = 42;
          if (dist < minSatGap) {
            const push = ((minSatGap - dist) / dist) * 0.45;
            a.x -= dx * push;
            a.y -= dy * push;
            a.z -= dz * push;
            b.x += dx * push;
            b.y += dy * push;
            b.z += dz * push;
          }
        }
      }
    }
  }

  // 5. Schemas = Luminous 3D Constellation Arcs bridging connected clusters.
  const arcBySchemaSlug = new Map<string, GalaxySchemaArc>();
  data.schemas.forEach((sc, idx) => {
    const scId = schemaNodeId(sc);
    const pts: Vec3[] = [];
    const linkedProjIds = new Set<string>();
    for (const ref of sc.episode_ids ?? []) {
      const n = nodeById.get(ref);
      if (n) {
        pts.push(n.pos);
        if (n.parentProjectId) linkedProjIds.add(n.parentProjectId);
      }
    }
    for (const t of sc.territories ?? []) {
      const p = projectBySlug.get(normalizeSlugKey(t));
      if (p) {
        linkedProjIds.add(p.id);
        if (pts.length < 2 && !pts.includes(p.pos)) pts.push(p.pos);
      }
    }

    for (const pId of linkedProjIds) {
      addClusterMember(pId, scId);
    }

    let anchors: Vec3[];
    if (pts.length >= 2) {
      anchors = pts.length <= 5 ? pts : [pts[0], pts[Math.floor(pts.length / 2)], pts[pts.length - 1]];
    } else if (pts.length === 1) {
      const a = pts[0];
      anchors = [a, { x: a.x + 85, y: a.y - 40, z: a.z + 55 }];
    } else {
      const theta = idx * 1.3;
      anchors = [
        { x: Math.cos(theta) * 200, y: -30, z: Math.sin(theta) * 200 },
        { x: Math.cos(theta + 0.9) * 240, y: -50, z: Math.sin(theta + 0.9) * 240 },
      ];
    }

    const segments: Array<{ p0: Vec3; ctrl: Vec3; p1: Vec3 }> = [];
    for (let i = 0; i < anchors.length - 1; i++) {
      const p0 = anchors[i];
      const p1 = anchors[i + 1];
      const dist = Math.hypot(p1.x - p0.x, p1.y - p0.y, p1.z - p0.z);
      const lift = Math.min(135, 58 + dist * 0.22);
      segments.push({
        p0,
        ctrl: {
          x: (p0.x + p1.x) * 0.5,
          y: Math.min(p0.y, p1.y) - lift,
          z: (p0.z + p1.z) * 0.5,
        },
        p1,
      });
    }

    const primarySeg = segments[Math.floor(segments.length / 2)];
    const apex: Vec3 = {
      x: 0.25 * primarySeg.p0.x + 0.5 * primarySeg.ctrl.x + 0.25 * primarySeg.p1.x,
      y: 0.25 * primarySeg.p0.y + 0.5 * primarySeg.ctrl.y + 0.25 * primarySeg.p1.y,
      z: 0.25 * primarySeg.p0.z + 0.5 * primarySeg.ctrl.z + 0.25 * primarySeg.p1.z,
    };

    const isPromo = Boolean(sc.promotion_eligible);
    const color = isPromo ? '#fde047' : '#c4b5fd';
    const arc: GalaxySchemaArc = { nodeId: scId, segments, apex, color, isPromo };
    schemaArcs.push(arc);
    arcBySchemaSlug.set(normalizeSlugKey(sc.slug), arc);

    const meta = [
      typeof sc.score === 'number' && sc.score > 0 ? `Score ${sc.score}` : '',
      isPromo ? 'Promotion ready' : '',
      sc.episode_ids?.length ? `${sc.episode_ids.length} episode${sc.episode_ids.length === 1 ? '' : 's'}` : '',
    ]
      .filter(Boolean)
      .join(' · ');

    const scNode: GalaxyNode = {
      id: scId,
      kind: 'schema',
      title: sc.title || sc.slug,
      summary: sc.description || '3D constellation arc bridging related clusters',
      meta: meta || 'Schema constellation',
      pos: apex,
      fannedPos: { ...apex },
      parentProjectId: linkedProjIds.size === 1 ? Array.from(linkedProjIds)[0] : null,
      baseRadius: 5.2,
      color,
      coreColor: '#ffffff',
      links: getLinks(scId),
    };
    nodes.push(scNode);
    nodeById.set(scId, scNode);
  });

  // 6. Skills = Blazing 4-Point Guiding Stars positioned along their parent Schema arc.
  const skillSlots = new Map<string, number>();
  data.skills.forEach((sk, idx) => {
    const skId = skillNodeId(sk);
    const key = normalizeSlugKey(sk.schema_slug);
    const slot = skillSlots.get(key) ?? 0;
    skillSlots.set(key, slot + 1);

    const arc = arcBySchemaSlug.get(key);
    let pos: Vec3;
    if (arc && arc.segments.length > 0) {
      const seg = arc.segments[slot % arc.segments.length];
      const t = [0.32, 0.68, 0.22, 0.78][slot % 4];
      const mt = 1 - t;
      pos = {
        x: mt * mt * seg.p0.x + 2 * mt * t * seg.ctrl.x + t * t * seg.p1.x,
        y: mt * mt * seg.p0.y + 2 * mt * t * seg.ctrl.y + t * t * seg.p1.y - 12,
        z: mt * mt * seg.p0.z + 2 * mt * t * seg.ctrl.z + t * t * seg.p1.z,
      };
    } else {
      const theta = idx * 1.2 + 0.4;
      pos = { x: Math.cos(theta) * 260, y: -80, z: Math.sin(theta) * 260 };
    }

    const parentSchema = linkIndex.schemaBySlug.get(key);
    const parentProjIds: string[] = [];
    if (parentSchema) {
      for (const t of parentSchema.territories ?? []) {
        const p = projectBySlug.get(normalizeSlugKey(t));
        if (p) {
          addClusterMember(p.id, skId);
          parentProjIds.push(p.id);
        }
      }
    }

    const statusLabel = sk.is_draft ? 'Saved skill draft' : 'Promotion-ready candidate';
    const skNode: GalaxyNode = {
      id: skId,
      kind: 'skill',
      title: sk.skill_name || sk.slug,
      summary: sk.summary || statusLabel,
      meta: statusLabel,
      pos,
      fannedPos: { ...pos },
      parentProjectId: parentProjIds[0] ?? null,
      baseRadius: sk.is_draft ? 6.2 : 5.2,
      color: '#fef08a',
      coreColor: '#ffffff',
      isDraft: sk.is_draft,
      links: getLinks(skId),
    };
    nodes.push(skNode);
    nodeById.set(skId, skNode);
  });

  // 7. Discoveries = Glowing Cyan-Gold Comets with curved tails in 3D space.
  data.discoveries.forEach((d, idx) => {
    const dId = discoveryNodeId(d);
    const h = hashString(d.slug);
    const matchedProj = (d.territories ?? [])
      .map((t) => projectBySlug.get(normalizeSlugKey(t)))
      .find((p): p is GalaxyNode => Boolean(p));

    let pos: Vec3;
    let fannedPos: Vec3;
    if (matchedProj) {
      const a = ((h % 360) * Math.PI) / 180;
      pos = {
        x: matchedProj.pos.x + Math.cos(a) * 72,
        y: matchedProj.pos.y - 38 - ((h >>> 6) % 28),
        z: matchedProj.pos.z + Math.sin(a) * 72,
      };
      fannedPos = {
        x: matchedProj.pos.x + Math.cos(a) * 108,
        y: matchedProj.pos.y - 54 - ((h >>> 6) % 28),
        z: matchedProj.pos.z + Math.sin(a) * 108,
      };
      addClusterMember(matchedProj.id, dId);
    } else {
      const theta = idx * 1.45 - 0.6;
      pos = { x: Math.cos(theta) * 440, y: -65, z: Math.sin(theta) * 440 };
      fannedPos = { ...pos };
    }

    const len = Math.hypot(pos.x, pos.y, pos.z) || 1;
    const tailDir: Vec3 = {
      x: (pos.x / len) * 64,
      y: (pos.y / len) * 26 - 16,
      z: (pos.z / len) * 64,
    };

    const meta = d.proof_tier ? `Proof ${d.proof_tier}` : 'Web-grounded discovery';
    const dNode: GalaxyNode = {
      id: dId,
      kind: 'discovery',
      title: d.title || d.slug,
      summary: d.description || 'Research discovery note',
      meta,
      pos,
      fannedPos,
      parentProjectId: matchedProj?.id ?? null,
      baseRadius: 4.5,
      color: '#38bdf8',
      coreColor: '#fef9c3',
      links: getLinks(dId),
      tailDir,
    };
    nodes.push(dNode);
    nodeById.set(dId, dNode);

    if (matchedProj) {
      threads.push({
        aId: dId,
        bId: matchedProj.id,
        aNode: dNode,
        bNode: matchedProj,
        color: '#38bdf8',
      });
    }
  });

  // 8. Graveyard = Quiet Distant Nebula Cluster on the far right (+X) outer rim.
  data.graveyard.forEach((g, idx) => {
    const gId = graveyardNodeId(g);
    const h = hashString(g.slug);
    const frac = data.graveyard.length === 1 ? 0.5 : idx / Math.max(1, data.graveyard.length - 1);
    const pos: Vec3 = {
      x: 685 + ((h % 90) - 20),
      y: (((h >>> 8) % 100) / 100 - 0.5) * 110,
      z: (frac - 0.5) * 320 + (((h >>> 14) % 40) - 20),
    };
    const meta = [g.original_layer ? `From ${g.original_layer}` : 'Retired', g.retired_reason].filter(Boolean).join(' · ');

    const gNode: GalaxyNode = {
      id: gId,
      kind: 'graveyard',
      title: g.title || g.slug,
      summary: g.retired_reason || 'Retired memory resting in distant nebula',
      meta,
      pos,
      fannedPos: { ...pos },
      parentProjectId: null,
      baseRadius: 3.4,
      color: '#94a3b8',
      coreColor: '#cbd5e1',
      links: getLinks(gId),
    };
    nodes.push(gNode);
    nodeById.set(gId, gNode);
  });

  return { nodes, nodeById, clusterMembers, threads, schemaArcs, nebulaClouds, bgStars };
}

export function renderCosmosGraph(rawData: MemoryGraphData): string {
  const data = normalizeMemoryGraph(rawData);
  const cosmosId = `cosmos-${++cosmosIdCounter}`;

  if (cosmosPayloadRegistry.size > 6) {
    const oldestKey = cosmosPayloadRegistry.keys().next().value;
    if (oldestKey) cosmosPayloadRegistry.delete(oldestKey);
  }
  cosmosPayloadRegistry.set(cosmosId, data);

  const hud = renderGraphFloatingHud([
    { label: 'Projects', color: '#7dd3fc' },
    { label: 'Episodes', color: '#a5b4fc' },
    { label: 'Insights (Internal)', color: '#c4b5fd' },
    { label: 'Skills', color: '#fef08a' },
    { label: 'Insights (External)', color: '#38bdf8', border: '#fef08a' },
    { label: 'Graveyard', color: '#94a3b8' },
  ]);

  return `<div class="dr-graph-shell dr-graph-cosmos" data-graph-mode="cosmos" data-cosmos-id="${escXml(cosmosId)}">
    <style>${cosmosCSS()}</style>
    ${hud}
    <div class="dr-graph-viewport" data-graph-viewport>
      <canvas class="dr-cosmos-canvas" data-cosmos-canvas aria-label="Memory Cosmos interactive 3D spiral galaxy"></canvas>
      <div class="dr-graph-hint" data-cosmos-hint aria-hidden="true">Drag to rotate · Scroll to zoom · Click to lock · Double-click to open</div>
      <div class="dr-cosmos-lock-pill" data-cosmos-lock-pill hidden>
        <span class="dr-cosmos-lock-text" data-cosmos-lock-text></span>
        <button type="button" class="dr-cosmos-lock-btn" data-cosmos-open-btn>Open</button>
        <button type="button" class="dr-cosmos-unlock-btn" data-cosmos-unlock-btn title="Unlock (Esc)" aria-label="Unlock">&times;</button>
      </div>
      <div class="dr-graph-tooltip" data-graph-tooltip role="tooltip" hidden></div>
    </div>
  </div>`;
}

export function mountCosmos3D(
  container: HTMLElement,
  onSelect: (kind: string, id: string) => void
): () => void {
  const shell = container.querySelector<HTMLElement>('[data-cosmos-id]');
  const viewport = container.querySelector<HTMLElement>('[data-graph-viewport]');
  const canvas = container.querySelector<HTMLCanvasElement>('[data-cosmos-canvas]');
  const tooltip = container.querySelector<HTMLElement>('[data-graph-tooltip]');
  const zoomLabel = container.querySelector<HTMLElement>('[data-graph-zoom-label]');
  const hintPill = container.querySelector<HTMLElement>('[data-cosmos-hint]');
  const lockPill = container.querySelector<HTMLElement>('[data-cosmos-lock-pill]');
  const lockText = container.querySelector<HTMLElement>('[data-cosmos-lock-text]');
  const openBtn = container.querySelector<HTMLButtonElement>('[data-cosmos-open-btn]');
  const unlockBtn = container.querySelector<HTMLButtonElement>('[data-cosmos-unlock-btn]');

  if (!shell || !viewport || !canvas) return () => {};
  const ctx = canvas.getContext('2d');
  if (!ctx) return () => {};

  const cosmosId = shell.dataset.cosmosId || '';
  const data = cosmosPayloadRegistry.get(cosmosId) ?? normalizeMemoryGraph(undefined);
  const scene = buildGalaxyScene(data);

  const controller = new AbortController();
  const { signal } = controller;

  // Pre-bake additive glow sprites ONCE for crisp high-DPI rendering.
  const sprites = new Map<string, HTMLCanvasElement>();
  sprites.set('neb-core', createGlowSprite('#fde68a', 0.55, 0.32));
  sprites.set('neb-indigo', createGlowSprite('#4f46e5', 0.42, 0.36));
  sprites.set('neb-violet', createGlowSprite('#7c3aed', 0.38, 0.35));
  sprites.set('neb-teal', createGlowSprite('#0d9488', 0.36, 0.36));
  sprites.set('neb-rose', createGlowSprite('#be185d', 0.34, 0.36));
  sprites.set('neb-grave', createGlowSprite('#64748b', 0.35, 0.38));
  sprites.set('#ffffff', createGlowSprite('#ffffff', 0.9, 0.25));
  sprites.set('#fef08a', createGlowSprite('#fef08a', 0.85, 0.28));
  sprites.set('#c4b5fd', createGlowSprite('#c4b5fd', 0.78, 0.28));
  sprites.set('#38bdf8', createGlowSprite('#38bdf8', 0.82, 0.28));
  sprites.set('#94a3b8', createGlowSprite('#94a3b8', 0.55, 0.3));
  for (const hue of STAR_HUES) {
    sprites.set(hue, createGlowSprite(hue, 0.82, 0.26));
  }

  const getSprite = (hex: string): HTMLCanvasElement => {
    let sp = sprites.get(hex);
    if (!sp) {
      sp = createGlowSprite(hex, 0.78, 0.28);
      sprites.set(hex, sp);
    }
    return sp;
  };

  let cssW = Math.max(320, viewport.clientWidth || 720);
  let cssH = Math.max(320, viewport.clientHeight || 560);
  let dpr = Math.min(2, window.devicePixelRatio || 1);

  const resize = (): void => {
    const rect = viewport.getBoundingClientRect();
    cssW = Math.max(240, rect.width || viewport.clientWidth || 720);
    cssH = Math.max(240, rect.height || viewport.clientHeight || 560);
    dpr = Math.min(2, window.devicePixelRatio || 1);
    canvas.width = Math.round(cssW * dpr);
    canvas.height = Math.round(cssH * dpr);
    scheduleRender();
  };

  // Manual 3D orbit camera around 3D look-at focal point (ZERO automatic idle rotation!).
  const defaultYaw = 0.42;
  const defaultPitch = 0.56;
  const defaultDist = 1180;
  const minDist = 220;
  const maxDist = 2600;

  let yaw = defaultYaw;
  let pitch = defaultPitch;
  let dist = defaultDist;
  let lookX = 0;
  let lookY = 0;
  let lookZ = 0;
  let panX = 0;
  let panY = 0;

  let targetYaw = defaultYaw;
  let targetPitch = defaultPitch;
  let targetDist = defaultDist;
  let targetLookX = 0;
  let targetLookY = 0;
  let targetLookZ = 0;
  let targetPanX = 0;
  let targetPanY = 0;

  let velYaw = 0;
  let velPitch = 0;

  // Cluster / node lock state + smooth fan-out progress (0 = galaxy rest, 1 = fanned cluster).
  let lockedClusterId: string | null = null;
  let lockedNodeId: string | null = null;
  let fanClusterId: string | null = null;
  let fanProgress = 0;
  let targetFan = 0;

  // Interaction state.
  let dragging = false;
  let didMove = false;
  let panMode = false;
  let activePointerId = -1;
  let lastX = 0;
  let lastY = 0;
  let startX = 0;
  let startY = 0;

  let hoveredNode: GalaxyNode | null = null;
  let lastScreenNodes: Array<{ node: GalaxyNode; p: ProjectedPoint; hitR: number; isLockedMember: boolean }> = [];

  // Double-click detection (works identically for mouse & trackpad clicks).
  let lastClickTime = 0;
  let lastClickNodeId = '';

  let rafId = 0;
  let disposed = false;

  const scheduleRender = (): void => {
    if (disposed || rafId) return;
    rafId = window.requestAnimationFrame(renderFrame);
  };

  const updateLockHud = (): void => {
    const lockedNode = lockedNodeId ? scene.nodeById.get(lockedNodeId) ?? null : null;
    if (!lockedNode) {
      if (lockPill) lockPill.hidden = true;
      if (hintPill) hintPill.hidden = false;
      return;
    }
    if (hintPill) hintPill.hidden = true;
    if (lockPill) lockPill.hidden = false;
    if (lockText) {
      const name = truncateLabel(lockedNode.title, 26);
      lockText.innerHTML = `Locked: <strong>${escXml(name)}</strong> <span class="dr-cosmos-lock-sub">· Double-click to open · Esc to unlock</span>`;
    }
  };

  const lockOntoNode = (node: GalaxyNode): void => {
    if (node.kind === 'project') {
      lockedClusterId = node.id;
      lockedNodeId = node.id;
      fanClusterId = node.id;
      targetFan = 1;
      targetLookX = node.pos.x;
      targetLookY = node.pos.y;
      targetLookZ = node.pos.z;
      targetPanX = 0;
      targetPanY = 0;
      targetDist = Math.min(targetDist, 450);
      velYaw = 0;
      velPitch = 0;
    } else {
      lockedNodeId = node.id;
      if (node.parentProjectId) {
        const alreadySameCluster = lockedClusterId === node.parentProjectId;
        lockedClusterId = node.parentProjectId;
        fanClusterId = node.parentProjectId;
        targetFan = 1;
        if (!alreadySameCluster) {
          const parentProj = scene.nodeById.get(node.parentProjectId);
          if (parentProj) {
            targetLookX = parentProj.pos.x;
            targetLookY = parentProj.pos.y;
            targetLookZ = parentProj.pos.z;
            targetPanX = 0;
            targetPanY = 0;
            targetDist = Math.min(targetDist, 460);
          }
        }
      } else {
        lockedClusterId = null;
        targetFan = 0;
        targetLookX = node.pos.x;
        targetLookY = node.pos.y;
        targetLookZ = node.pos.z;
        targetPanX = 0;
        targetPanY = 0;
        targetDist = Math.min(targetDist, 520);
      }
      velYaw = 0;
      velPitch = 0;
    }
    updateLockHud();
    scheduleRender();
  };

  const unlockAndRestore = (resetOrientation = false): void => {
    const hadLock = Boolean(lockedClusterId || lockedNodeId);
    lockedClusterId = null;
    lockedNodeId = null;
    targetFan = 0;
    targetLookX = 0;
    targetLookY = 0;
    targetLookZ = 0;
    targetPanX = 0;
    targetPanY = 0;
    targetDist = defaultDist;
    if (resetOrientation) {
      targetYaw = defaultYaw;
      targetPitch = defaultPitch;
    }
    velYaw = 0;
    velPitch = 0;
    updateLockHud();
    if (hadLock || resetOrientation) {
      scheduleRender();
    }
  };

  const updateZoomLabel = (): void => {
    if (zoomLabel) {
      const pct = Math.round((defaultDist / dist) * 100);
      zoomLabel.textContent = `${pct}%`;
    }
  };

  const hideTooltip = (): void => {
    if (!tooltip) return;
    tooltip.classList.remove('is-visible');
    tooltip.hidden = true;
  };

  const positionTooltip = (localX: number, localY: number): void => {
    if (!tooltip || tooltip.hidden) return;
    const tipRect = tooltip.getBoundingClientRect();
    const pad = 10;
    let left = localX + 16;
    let top = localY - tipRect.height - 14;
    if (left + tipRect.width > cssW - pad) {
      left = localX - tipRect.width - 16;
    }
    if (left < pad) left = pad;
    if (top < pad) top = localY + 18;
    if (top + tipRect.height > cssH - pad) {
      top = Math.max(pad, cssH - tipRect.height - pad);
    }
    tooltip.style.left = `${Math.round(left)}px`;
    tooltip.style.top = `${Math.round(top)}px`;
  };

  const showTooltip = (node: GalaxyNode, localX: number, localY: number): void => {
    if (!tooltip || dragging) return;
    const kindLabel = KIND_LABELS[node.kind] || node.kind;
    tooltip.innerHTML = `
      <div class="dr-graph-tip-head">
        <span class="dr-graph-tip-kind" data-kind="${escXml(node.kind)}">${escXml(kindLabel)}</span>
        <span class="dr-graph-tip-title">${escXml(node.title)}</span>
      </div>
      ${node.summary ? `<div class="dr-graph-tip-summary">${escXml(node.summary)}</div>` : ''}
      ${node.meta ? `<div class="dr-graph-tip-meta">${escXml(node.meta)}</div>` : ''}
    `;
    tooltip.hidden = false;
    tooltip.classList.add('is-visible');
    positionTooltip(localX, localY);
  };

  // Hit-testing with elevated priority for locked-cluster members so background stars never steal clicks!
  const hitTest = (localX: number, localY: number): GalaxyNode | null => {
    let bestLocked: GalaxyNode | null = null;
    let bestLockedScore = Infinity;
    let bestAny: GalaxyNode | null = null;
    let bestAnyScore = Infinity;

    for (const item of lastScreenNodes) {
      const dx = localX - item.p.sx;
      const dy = localY - item.p.sy;
      const d = Math.hypot(dx, dy);
      const effectiveR = item.isLockedMember ? item.hitR + 4 : item.hitR;
      if (d <= effectiveR) {
        const score = d + item.p.depth * 0.002;
        if (item.isLockedMember) {
          if (score < bestLockedScore) {
            bestLockedScore = score;
            bestLocked = item.node;
          }
        } else if (score < bestAnyScore) {
          bestAnyScore = score;
          bestAny = item.node;
        }
      }
    }
    return bestLocked ?? bestAny;
  };

  // Bottom lock pill buttons (stop propagation so clicks never hit viewport drag/unlock).
  lockPill?.addEventListener('pointerdown', (ev) => ev.stopPropagation(), { signal });
  openBtn?.addEventListener(
    'click',
    (ev) => {
      ev.stopPropagation();
      const target = lockedNodeId ? scene.nodeById.get(lockedNodeId) : null;
      if (target) onSelect(target.kind, target.id);
    },
    { signal }
  );
  unlockBtn?.addEventListener(
    'click',
    (ev) => {
      ev.stopPropagation();
      unlockAndRestore(false);
    },
    { signal }
  );

  // Escape key unlocks cleanly.
  window.addEventListener(
    'keydown',
    (ev: KeyboardEvent) => {
      if (ev.key === 'Escape' && (lockedClusterId || lockedNodeId)) {
        unlockAndRestore(false);
      }
    },
    { signal }
  );

  // Floating HUD buttons (+, -, Reset).
  container.querySelectorAll<HTMLButtonElement>('[data-graph-action]').forEach((btn) => {
    btn.addEventListener(
      'click',
      () => {
        const action = btn.dataset.graphAction;
        if (action === 'zoom-in') {
          targetDist = Math.max(minDist, targetDist * 0.76);
          scheduleRender();
        } else if (action === 'zoom-out') {
          targetDist = Math.min(maxDist, targetDist * 1.32);
          scheduleRender();
        } else if (action === 'reset') {
          unlockAndRestore(true);
        }
      },
      { signal }
    );
  });

  viewport.addEventListener('contextmenu', (ev) => ev.preventDefault(), { signal });

  // Smooth exponential wheel zoom.
  viewport.addEventListener(
    'wheel',
    (ev: WheelEvent) => {
      ev.preventDefault();
      const delta = Math.max(-140, Math.min(140, ev.deltaY));
      const factor = Math.exp(delta * 0.0012);
      targetDist = Math.max(minDist, Math.min(maxDist, targetDist * factor));
      scheduleRender();
    },
    { passive: false, signal }
  );

  // Manual 3D trackball orbit (left-drag) + camera-plane pan (Shift-drag or right-drag).
  viewport.addEventListener(
    'pointerdown',
    (ev: PointerEvent) => {
      if (ev.button !== 0 && ev.button !== 2) return;
      dragging = true;
      didMove = false;
      panMode = ev.shiftKey || ev.button === 2;
      activePointerId = ev.pointerId;
      startX = lastX = ev.clientX;
      startY = lastY = ev.clientY;
      velYaw = 0;
      velPitch = 0;
      try {
        viewport.setPointerCapture(ev.pointerId);
      } catch {
        // Ignore
      }
    },
    { signal }
  );

  viewport.addEventListener(
    'pointermove',
    (ev: PointerEvent) => {
      const rect = viewport.getBoundingClientRect();
      const localX = ev.clientX - rect.left;
      const localY = ev.clientY - rect.top;

      if (dragging && ev.pointerId === activePointerId) {
        const dx = ev.clientX - lastX;
        const dy = ev.clientY - lastY;
        lastX = ev.clientX;
        lastY = ev.clientY;

        if (!didMove && Math.hypot(ev.clientX - startX, ev.clientY - startY) > 4) {
          didMove = true;
          viewport.classList.add('is-dragging');
          hideTooltip();
        }
        if (didMove) {
          if (panMode || ev.shiftKey) {
            const panScale = dist / Math.max(360, Math.min(cssW, cssH));
            targetPanX += dx * panScale;
            targetPanY += dy * panScale;
          } else {
            const rotSpeed = 0.0062;
            targetYaw += dx * rotSpeed;
            targetPitch = Math.max(-1.38, Math.min(1.38, targetPitch + dy * rotSpeed));
            velYaw = dx * rotSpeed * 0.55;
            velPitch = dy * rotSpeed * 0.55;
          }
          scheduleRender();
        }
        return;
      }

      const hit = hitTest(localX, localY);
      if (hit !== hoveredNode) {
        hoveredNode = hit;
        if (hit) {
          viewport.style.cursor = 'pointer';
          showTooltip(hit, localX, localY);
        } else {
          viewport.style.cursor = '';
          hideTooltip();
        }
        scheduleRender();
      } else if (hit) {
        positionTooltip(localX, localY);
      }
    },
    { signal }
  );

  const endPointer = (ev: PointerEvent): void => {
    if (!dragging || ev.pointerId !== activePointerId) return;
    dragging = false;
    viewport.classList.remove('is-dragging');
    try {
      if (viewport.hasPointerCapture(ev.pointerId)) {
        viewport.releasePointerCapture(ev.pointerId);
      }
    } catch {
      // Ignore
    }

    if (didMove) {
      // Let damping inertia glide to a complete stop.
      scheduleRender();
      return;
    }

    if (ev.button === 0) {
      const rect = viewport.getBoundingClientRect();
      const hit = hitTest(ev.clientX - rect.left, ev.clientY - rect.top);
      const now = performance.now();

      if (hit) {
        if (hit.id === lastClickNodeId && now - lastClickTime < 340) {
          // Double-click -> open Detail screen!
          lastClickTime = 0;
          lastClickNodeId = '';
          onSelect(hit.kind, hit.id);
        } else {
          // Single-click -> lock onto cluster / node!
          lastClickTime = now;
          lastClickNodeId = hit.id;
          lockOntoNode(hit);
        }
      } else {
        // Single-click empty space -> unlock and smoothly restore full galaxy!
        lastClickTime = 0;
        lastClickNodeId = '';
        if (lockedClusterId || lockedNodeId) {
          unlockAndRestore(false);
        }
      }
    }
  };

  viewport.addEventListener('pointerup', endPointer, { signal });
  viewport.addEventListener('pointercancel', endPointer, { signal });
  viewport.addEventListener(
    'pointerleave',
    () => {
      if (hoveredNode) {
        hoveredNode = null;
        viewport.style.cursor = '';
        hideTooltip();
        scheduleRender();
      }
    },
    { signal }
  );

  // Project 3D world coordinate relative to camera focus (lookX, lookY, lookZ) into 2D screen space.
  let cosY = 1;
  let sinY = 0;
  let cosP = 1;
  let sinP = 0;
  let fov = 700;

  const project = (v: Vec3): ProjectedPoint => {
    const rx = v.x - lookX;
    const ry = v.y - lookY;
    const rz = v.z - lookZ;

    const x1 = rx * cosY - rz * sinY;
    const z1 = rx * sinY + rz * cosY;
    const y2 = ry * cosP - z1 * sinP;
    const z2 = ry * sinP + z1 * cosP;

    const depth = dist - z2;
    if (depth < 40) {
      return { sx: 0, sy: 0, depth, scale: 0, visible: false };
    }
    const scale = fov / depth;
    const sx = cssW * 0.5 + (x1 + panX) * scale;
    const sy = cssH * 0.5 + (y2 + panY) * scale;
    return {
      sx,
      sy,
      depth,
      scale,
      visible: sx > -180 && sx < cssW + 180 && sy > -180 && sy < cssH + 180,
    };
  };

  const getActiveNodePos = (n: GalaxyNode): Vec3 => {
    if (fanProgress <= 0.001 || !fanClusterId || n.parentProjectId !== fanClusterId || n.kind === 'project') {
      return n.pos;
    }
    return {
      x: n.pos.x + (n.fannedPos.x - n.pos.x) * fanProgress,
      y: n.pos.y + (n.fannedPos.y - n.pos.y) * fanProgress,
      z: n.pos.z + (n.fannedPos.z - n.pos.z) * fanProgress,
    };
  };

  const drawDiffractionSpikes = (
    sx: number,
    sy: number,
    len: number,
    color: string,
    alpha: number
  ): void => {
    if (len < 3 || alpha <= 0.02) return;
    ctx.save();
    ctx.globalAlpha = alpha;
    const [r, g, b] = hexToRgb(color);
    const drawRay = (dx: number, dy: number): void => {
      const grad = ctx.createLinearGradient(sx - dx, sy - dy, sx + dx, sy + dy);
      grad.addColorStop(0, `rgba(${r},${g},${b},0)`);
      grad.addColorStop(0.5, `rgba(255,255,255,0.95)`);
      grad.addColorStop(1, `rgba(${r},${g},${b},0)`);
      ctx.strokeStyle = grad;
      ctx.lineWidth = Math.max(0.8, len * 0.055);
      ctx.beginPath();
      ctx.moveTo(sx - dx, sy - dy);
      ctx.lineTo(sx + dx, sy + dy);
      ctx.stroke();
    };
    drawRay(len, 0);
    drawRay(0, len);
    ctx.restore();
  };

  // Demand-driven 60 FPS render frame: settles to 0% idle CPU once camera & fan animations finish!
  const renderFrame = (): void => {
    rafId = 0;
    if (disposed || !canvas.isConnected) {
      cleanup();
      return;
    }

    // Apply post-drag spin inertia damping (decays cleanly to a full stop, zero idle rotation!).
    if (!dragging && (Math.abs(velYaw) > 0.0001 || Math.abs(velPitch) > 0.0001)) {
      targetYaw += velYaw;
      targetPitch = Math.max(-1.38, Math.min(1.38, targetPitch + velPitch));
      velYaw *= 0.88;
      velPitch *= 0.88;
      if (Math.abs(velYaw) <= 0.0001) velYaw = 0;
      if (Math.abs(velPitch) <= 0.0001) velPitch = 0;
    }

    // Smooth ease-out camera + fan-out interpolation (~350-420ms settle).
    const smooth = 0.16;
    yaw += (targetYaw - yaw) * smooth;
    pitch += (targetPitch - pitch) * smooth;
    dist += (targetDist - dist) * smooth;
    lookX += (targetLookX - lookX) * smooth;
    lookY += (targetLookY - lookY) * smooth;
    lookZ += (targetLookZ - lookZ) * smooth;
    panX += (targetPanX - panX) * smooth;
    panY += (targetPanY - panY) * smooth;
    fanProgress += (targetFan - fanProgress) * smooth;

    const settled =
      !dragging &&
      velYaw === 0 &&
      velPitch === 0 &&
      Math.abs(targetYaw - yaw) < 0.0004 &&
      Math.abs(targetPitch - pitch) < 0.0004 &&
      Math.abs(targetDist - dist) < 0.25 &&
      Math.abs(targetLookX - lookX) < 0.15 &&
      Math.abs(targetLookY - lookY) < 0.15 &&
      Math.abs(targetLookZ - lookZ) < 0.15 &&
      Math.abs(targetPanX - panX) < 0.15 &&
      Math.abs(targetPanY - panY) < 0.15 &&
      Math.abs(targetFan - fanProgress) < 0.003;

    if (settled) {
      yaw = targetYaw;
      pitch = targetPitch;
      dist = targetDist;
      lookX = targetLookX;
      lookY = targetLookY;
      lookZ = targetLookZ;
      panX = targetPanX;
      panY = targetPanY;
      fanProgress = targetFan;
      if (fanProgress === 0) fanClusterId = null;
    }

    updateZoomLabel();

    cosY = Math.cos(yaw);
    sinY = Math.sin(yaw);
    cosP = Math.cos(pitch);
    sinP = Math.sin(pitch);
    fov = Math.min(cssW, cssH) * 0.96;

    // Deep space backdrop (#050711 + subtle midnight depth vignette).
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.globalCompositeOperation = 'source-over';
    ctx.globalAlpha = 1;
    const bgGrad = ctx.createRadialGradient(
      cssW * 0.48,
      cssH * 0.48,
      20,
      cssW * 0.5,
      cssH * 0.5,
      Math.max(cssW, cssH) * 0.78
    );
    bgGrad.addColorStop(0, '#0a0f22');
    bgGrad.addColorStop(0.55, '#060916');
    bgGrad.addColorStop(1, '#04060e');
    ctx.fillStyle = bgGrad;
    ctx.fillRect(0, 0, cssW, cssH);

    // Build locked cluster & hover spotlight membership sets.
    const lockedMembers = new Set<string>();
    if (lockedClusterId) {
      const members = scene.clusterMembers.get(lockedClusterId);
      if (members) {
        for (const m of members) lockedMembers.add(m);
      }
      lockedMembers.add(lockedClusterId);
    }
    if (lockedNodeId) {
      lockedMembers.add(lockedNodeId);
      const ln = scene.nodeById.get(lockedNodeId);
      if (ln) {
        for (const l of ln.links) lockedMembers.add(l);
      }
    }
    const isLocked = lockedMembers.size > 0;

    const hoverRelated = new Set<string>();
    if (hoveredNode) {
      hoverRelated.add(hoveredNode.id);
      for (const l of hoveredNode.links) hoverRelated.add(l);
      for (const n of scene.nodes) {
        if (n.links.has(hoveredNode.id)) hoverRelated.add(n.id);
      }
    }
    const isHovering = Boolean(hoveredNode);

    const getNodeAlpha = (nodeId: string): number => {
      if (isLocked) {
        const inCluster = lockedMembers.has(nodeId);
        if (isHovering) {
          if (hoverRelated.has(nodeId)) return 1;
          return inCluster ? 0.55 : 0.14;
        }
        return inCluster ? 1 : 0.2;
      }
      if (isHovering) {
        return hoverRelated.has(nodeId) ? 1 : 0.16;
      }
      return 1;
    };

    // 1. Volumetric multi-layered nebula dust clouds (additive 'lighter').
    ctx.globalCompositeOperation = 'lighter';
    for (const cloud of scene.nebulaClouds) {
      const p = project(cloud.pos);
      if (!p.visible) continue;
      const r = cloud.radius * p.scale;
      if (r < 4) continue;
      ctx.globalAlpha = cloud.alpha * (isLocked || isHovering ? 0.62 : 1);
      ctx.drawImage(getSprite(cloud.spriteKey), p.sx - r, p.sy - r, r * 2, r * 2);
    }

    // 2. 1,200 background micro-stars (completely stationary — zero drift!).
    ctx.globalCompositeOperation = 'lighter';
    for (const st of scene.bgStars) {
      const p = project(st.pos);
      if (!p.visible) continue;
      const depthFade = Math.max(0.18, Math.min(1, 1450 / p.depth));
      const sz = Math.max(0.55, st.size * p.scale * 1.15);
      ctx.globalAlpha = st.alpha * depthFade * (isLocked || isHovering ? 0.45 : 1);
      ctx.fillStyle = st.color;
      ctx.beginPath();
      ctx.arc(p.sx, p.sy, Math.min(2.2, sz), 0, Math.PI * 2);
      ctx.fill();
    }

    // 3. Ultra-fine starlight threads connecting episodes & discoveries to their parent project stars.
    ctx.globalCompositeOperation = 'lighter';
    for (const th of scene.threads) {
      const pa = project(getActiveNodePos(th.aNode));
      const pb = project(getActiveNodePos(th.bNode));
      if (!pa.visible && !pb.visible) continue;
      const inLock = isLocked && lockedMembers.has(th.aId) && lockedMembers.has(th.bId);
      const inHover = isHovering && hoverRelated.has(th.aId) && hoverRelated.has(th.bId);

      if (inHover) {
        ctx.globalAlpha = 0.78;
        ctx.lineWidth = 1.15;
      } else if (inLock) {
        ctx.globalAlpha = 0.38;
        ctx.lineWidth = 0.75;
      } else if (isLocked || isHovering) {
        ctx.globalAlpha = 0.04;
        ctx.lineWidth = 0.5;
      } else {
        ctx.globalAlpha = 0.16;
        ctx.lineWidth = 0.55;
      }
      ctx.strokeStyle = th.color;
      ctx.beginPath();
      ctx.moveTo(pa.sx, pa.sy);
      ctx.lineTo(pb.sx, pb.sy);
      ctx.stroke();
    }

    // 4. Luminous 3D Schema Constellation Arcs.
    for (const arc of scene.schemaArcs) {
      const arcAlpha = getNodeAlpha(arc.nodeId);
      ctx.globalAlpha = arcAlpha * (arcAlpha > 0.7 ? 0.85 : 0.45);
      ctx.strokeStyle = arc.color;
      ctx.lineWidth = arcAlpha > 0.85 ? 1.65 : 1.05;
      ctx.setLineDash([5, 4]);
      for (const seg of arc.segments) {
        const p0 = project(seg.p0);
        const pc = project(seg.ctrl);
        const p1 = project(seg.p1);
        if (!p0.visible && !p1.visible) continue;
        ctx.beginPath();
        ctx.moveTo(p0.sx, p0.sy);
        ctx.quadraticCurveTo(pc.sx, pc.sy, p1.sx, p1.sy);
        ctx.stroke();
      }
      ctx.setLineDash([]);
    }

    // 5. Project & depth-sort all interactive celestial nodes (back-to-front painter's order).
    const projectedList: Array<{ node: GalaxyNode; p: ProjectedPoint; hitR: number; isLockedMember: boolean }> = [];
    for (const node of scene.nodes) {
      const p = project(getActiveNodePos(node));
      if (!p.visible) continue;
      const screenR = Math.max(1.8, node.baseRadius * p.scale * 1.35);
      const hitR = Math.max(9.5, screenR + 6);
      const isLockedMember = isLocked && lockedMembers.has(node.id);
      projectedList.push({ node, p, hitR, isLockedMember });
    }
    projectedList.sort((a, b) => b.p.depth - a.p.depth);
    lastScreenNodes = projectedList;

    // Draw interactive celestial nodes back-to-front.
    for (const item of projectedList) {
      const { node, p } = item;
      const isHovered = hoveredNode?.id === node.id;
      const isSelected = lockedNodeId === node.id;
      const alphaScale = getNodeAlpha(node.id);
      const depthFade = Math.max(0.32, Math.min(1, 1400 / p.depth));
      const r = Math.max(1.8, node.baseRadius * p.scale * 1.35);

      if (node.kind === 'project') {
        ctx.globalCompositeOperation = 'lighter';
        const coronaR = r * (isHovered || isSelected ? 5.2 : 3.9);
        ctx.globalAlpha = 0.72 * alphaScale * depthFade;
        ctx.drawImage(getSprite(node.color), p.sx - coronaR, p.sy - coronaR, coronaR * 2, coronaR * 2);

        const coreGlowR = r * 1.8;
        ctx.globalAlpha = 0.92 * alphaScale * depthFade;
        ctx.drawImage(getSprite('#ffffff'), p.sx - coreGlowR, p.sy - coreGlowR, coreGlowR * 2, coreGlowR * 2);

        drawDiffractionSpikes(p.sx, p.sy, r * (isHovered || isSelected ? 4.5 : 3.0), node.color, 0.78 * alphaScale * depthFade);

        ctx.globalAlpha = alphaScale * depthFade;
        ctx.fillStyle = '#ffffff';
        ctx.beginPath();
        ctx.arc(p.sx, p.sy, Math.max(2.1, r * 0.44), 0, Math.PI * 2);
        ctx.fill();
      } else if (node.kind === 'episode') {
        ctx.globalCompositeOperation = 'lighter';
        const glowR = r * (node.isLandmark || isSelected ? 3.9 : 2.9);
        ctx.globalAlpha = (node.isLandmark || isSelected ? 0.78 : 0.5) * alphaScale * depthFade;
        ctx.drawImage(getSprite(node.color), p.sx - glowR, p.sy - glowR, glowR * 2, glowR * 2);

        if (node.isLandmark || isHovered || isSelected) {
          drawDiffractionSpikes(p.sx, p.sy, r * 2.8, node.color, 0.72 * alphaScale * depthFade);
        }

        ctx.globalAlpha = 0.96 * alphaScale * depthFade;
        ctx.fillStyle = node.isLandmark || isSelected ? '#ffffff' : node.color;
        ctx.beginPath();
        ctx.arc(p.sx, p.sy, Math.max(1.5, Math.min(4.4, r * 0.72)), 0, Math.PI * 2);
        ctx.fill();
      } else if (node.kind === 'schema') {
        ctx.globalCompositeOperation = 'lighter';
        const glowR = r * 3.6;
        ctx.globalAlpha = 0.65 * alphaScale * depthFade;
        ctx.drawImage(getSprite(node.color), p.sx - glowR, p.sy - glowR, glowR * 2, glowR * 2);

        ctx.globalCompositeOperation = 'source-over';
        ctx.save();
        ctx.translate(p.sx, p.sy);
        ctx.rotate(Math.PI / 4);
        const s = Math.max(3.6, r * 0.85);
        ctx.globalAlpha = 0.95 * alphaScale * depthFade;
        ctx.fillStyle = '#070b18';
        ctx.strokeStyle = node.color;
        ctx.lineWidth = 1.4;
        ctx.fillRect(-s, -s, s * 2, s * 2);
        ctx.strokeRect(-s, -s, s * 2, s * 2);
        ctx.fillStyle = node.color;
        ctx.fillRect(-s * 0.4, -s * 0.4, s * 0.8, s * 0.8);
        ctx.restore();
      } else if (node.kind === 'skill') {
        ctx.globalCompositeOperation = 'lighter';
        const glowR = r * 3.8;
        ctx.globalAlpha = 0.78 * alphaScale * depthFade;
        ctx.drawImage(getSprite('#fef08a'), p.sx - glowR, p.sy - glowR, glowR * 2, glowR * 2);
        drawDiffractionSpikes(p.sx, p.sy, r * 3.8, '#fef08a', 0.92 * alphaScale * depthFade);

        ctx.globalAlpha = alphaScale * depthFade;
        ctx.fillStyle = '#ffffff';
        ctx.beginPath();
        ctx.arc(p.sx, p.sy, Math.max(2, r * 0.45), 0, Math.PI * 2);
        ctx.fill();
        if (!node.isDraft) {
          ctx.globalCompositeOperation = 'source-over';
          ctx.strokeStyle = '#fde047';
          ctx.lineWidth = 1;
          ctx.setLineDash([2.5, 2.5]);
          ctx.beginPath();
          ctx.arc(p.sx, p.sy, r * 1.45, 0, Math.PI * 2);
          ctx.stroke();
          ctx.setLineDash([]);
        }
      } else if (node.kind === 'discovery') {
        ctx.globalCompositeOperation = 'lighter';
        if (node.tailDir) {
          const curPos = getActiveNodePos(node);
          const tailEnd = project({
            x: curPos.x + node.tailDir.x,
            y: curPos.y + node.tailDir.y,
            z: curPos.z + node.tailDir.z,
          });
          if (tailEnd.visible) {
            const tailGrad = ctx.createLinearGradient(p.sx, p.sy, tailEnd.sx, tailEnd.sy);
            tailGrad.addColorStop(0, 'rgba(125, 211, 252, 0.78)');
            tailGrad.addColorStop(0.55, 'rgba(196, 181, 253, 0.25)');
            tailGrad.addColorStop(1, 'rgba(196, 181, 253, 0)');
            ctx.globalAlpha = alphaScale * depthFade;
            ctx.strokeStyle = tailGrad;
            ctx.lineWidth = Math.max(2, r * 0.95);
            ctx.lineCap = 'round';
            ctx.beginPath();
            ctx.moveTo(p.sx, p.sy);
            ctx.lineTo(tailEnd.sx, tailEnd.sy);
            ctx.stroke();
          }
        }
        const glowR = r * 3.6;
        ctx.globalAlpha = 0.8 * alphaScale * depthFade;
        ctx.drawImage(getSprite('#38bdf8'), p.sx - glowR, p.sy - glowR, glowR * 2, glowR * 2);
        ctx.globalAlpha = alphaScale * depthFade;
        ctx.fillStyle = '#fef9c3';
        ctx.beginPath();
        ctx.arc(p.sx, p.sy, Math.max(2.2, r * 0.6), 0, Math.PI * 2);
        ctx.fill();
      } else if (node.kind === 'graveyard') {
        ctx.globalCompositeOperation = 'lighter';
        const glowR = r * 2.6;
        ctx.globalAlpha = 0.36 * alphaScale * depthFade;
        ctx.drawImage(getSprite('#94a3b8'), p.sx - glowR, p.sy - glowR, glowR * 2, glowR * 2);
        ctx.globalAlpha = 0.78 * alphaScale * depthFade;
        ctx.fillStyle = '#94a3b8';
        ctx.beginPath();
        ctx.arc(p.sx, p.sy, Math.max(1.8, r * 0.65), 0, Math.PI * 2);
        ctx.fill();
      }

      // Crisp selection reticle halo on the locked/selected node!
      if (isSelected) {
        ctx.globalCompositeOperation = 'source-over';
        ctx.save();
        ctx.globalAlpha = 0.92;
        ctx.strokeStyle = node.kind === 'project' ? '#7dd3fc' : '#fef08a';
        ctx.lineWidth = 1.4;
        const ringR = Math.max(10, r * 1.9);
        ctx.beginPath();
        ctx.arc(p.sx, p.sy, ringR, 0, Math.PI * 2);
        ctx.stroke();
        ctx.globalAlpha = 0.45;
        ctx.setLineDash([3, 3]);
        ctx.beginPath();
        ctx.arc(p.sx, p.sy, ringR + 4.5, 0, Math.PI * 2);
        ctx.stroke();
        ctx.restore();
      }
    }

    // 6. Zero-clutter screen-space collision-tested crisp micro-labels.
    ctx.globalCompositeOperation = 'source-over';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'top';
    const occupied: Array<{ x1: number; y1: number; x2: number; y2: number }> = [];

    const tryDrawLabel = (
      text: string,
      sx: number,
      sy: number,
      font: string,
      color: string,
      alpha: number,
      force = false
    ): void => {
      if (alpha < 0.08) return;
      ctx.font = font;
      const metrics = ctx.measureText(text);
      const w = metrics.width + 12;
      const h = 15;
      const x1 = sx - w * 0.5;
      const y1 = sy - 1;
      const x2 = x1 + w;
      const y2 = y1 + h;

      if (!force) {
        for (const box of occupied) {
          if (x1 < box.x2 && x2 > box.x1 && y1 < box.y2 && y2 > box.y1) {
            return;
          }
        }
      }
      occupied.push({ x1, y1, x2, y2 });

      ctx.save();
      ctx.globalAlpha = alpha;
      ctx.lineWidth = 3.2;
      ctx.strokeStyle = 'rgba(5, 7, 17, 0.9)';
      ctx.lineJoin = 'round';
      ctx.strokeText(text, sx, sy);
      ctx.fillStyle = color;
      ctx.fillText(text, sx, sy);
      ctx.restore();
    };

    // Always pin the selected/locked node's label first with top priority!
    if (lockedNodeId) {
      const lockedItem = projectedList.find((item) => item.node.id === lockedNodeId);
      if (lockedItem) {
        const r = Math.max(4, lockedItem.node.baseRadius * lockedItem.p.scale * 1.35);
        tryDrawLabel(
          truncateLabel(lockedItem.node.title, 26),
          lockedItem.p.sx,
          lockedItem.p.sy + r + 10,
          '600 11px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
          '#ffffff',
          0.98,
          true
        );
      }
    }

    // When a cluster is locked, show crisp collision-avoided labels for its satellites (episodes, discoveries, skills, schemas)!
    if (lockedClusterId) {
      for (let i = projectedList.length - 1; i >= 0; i--) {
        const { node, p, isLockedMember } = projectedList[i];
        if (!isLockedMember || node.id === lockedNodeId) continue;
        const r = Math.max(3, node.baseRadius * p.scale * 1.35);
        if (node.kind === 'project') {
          tryDrawLabel(
            truncateLabel(node.title, 20),
            p.sx,
            p.sy + r + 8,
            '600 11px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
            '#f8fafc',
            0.96
          );
        } else {
          tryDrawLabel(
            truncateLabel(node.title, 22),
            p.sx,
            p.sy + r + 5,
            '500 9.5px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
            '#dbeafe',
            0.92
          );
        }
      }
    }

    // Project star labels across the galaxy (front-to-back priority, dimmed gently when another cluster is locked).
    for (let i = projectedList.length - 1; i >= 0; i--) {
      const { node, p } = projectedList[i];
      if (node.kind !== 'project' || node.id === lockedNodeId) continue;
      const alphaScale = getNodeAlpha(node.id);
      const depthAlpha = Math.max(0.28, Math.min(0.95, 1380 / p.depth));
      const screenR = Math.max(3, node.baseRadius * p.scale * 1.35);
      tryDrawLabel(
        truncateLabel(node.title, 18),
        p.sx,
        p.sy + screenR + 6,
        '500 10.5px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
        '#e2e8f0',
        depthAlpha * alphaScale
      );
    }

    // When unlocked and zoomed very close (dist < 500), reveal nearby episode labels (collision-culled).
    if (!lockedClusterId && dist < 500) {
      const zoomFade = Math.min(0.85, (500 - dist) / 170);
      for (let i = projectedList.length - 1; i >= 0; i--) {
        const { node, p } = projectedList[i];
        if (node.kind !== 'episode' || p.depth > 620) continue;
        const alpha = zoomFade * getNodeAlpha(node.id) * Math.max(0.3, Math.min(1, 560 / p.depth));
        tryDrawLabel(
          truncateLabel(node.title, 20),
          p.sx,
          p.sy + 7,
          '400 9px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
          '#cbd5e1',
          alpha
        );
      }
    }

    // Quiet coordinate watermark for projects_dir & Graveyard rim caption.
    ctx.save();
    ctx.globalAlpha = 0.52;
    ctx.font = '500 10px ui-monospace, SFMono-Regular, Menlo, monospace';
    ctx.textAlign = 'left';
    ctx.textBaseline = 'bottom';
    ctx.fillStyle = '#64748b';
    ctx.fillText(truncateLabel(data.projectsDir, 42), 14, cssH - 12);

    const graveMarker = project({ x: 740, y: 55, z: 0 });
    if (graveMarker.visible) {
      ctx.textAlign = 'center';
      ctx.font = '600 9px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif';
      ctx.fillStyle = '#64748b';
      ctx.fillText('GRAVEYARD', graveMarker.sx, graveMarker.sy);
    }
    ctx.restore();

    // Only request another frame if camera, inertia, or fan-out is still moving!
    if (!settled) {
      scheduleRender();
    }
  };

  const cleanup = (): void => {
    if (disposed) return;
    disposed = true;
    if (rafId) {
      window.cancelAnimationFrame(rafId);
      rafId = 0;
    }
    resizeObserver.disconnect();
    controller.abort();
    cosmosPayloadRegistry.delete(cosmosId);
    sprites.clear();
    canvas.width = 0;
    canvas.height = 0;
  };

  const resizeObserver = new ResizeObserver(() => resize());
  resizeObserver.observe(viewport);
  resize();

  return cleanup;
}
