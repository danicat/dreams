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

function escapeHTML(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function renderInline(raw: string): string {
  // Escape HTML strictly first so raw tags can never execute.
  let out = escapeHTML(raw);

  // Extract inline code spans into placeholders so bold/italic don't mangle code.
  const codeSpans: string[] = [];
  out = out.replace(/`([^`]+)`/g, (_m, code: string) => {
    const idx = codeSpans.push(`<code>${code}</code>`) - 1;
    return `\u0000CODE${idx}\u0000`;
  });

  // Safe http(s) markdown links only.
  out = out.replace(
    /\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g,
    (_m, label: string, url: string) =>
      `<a href="${url}" target="_blank" rel="noopener noreferrer">${label}</a>`,
  );

  // Bold then italic.
  out = out.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
  out = out.replace(/(^|[^*])\*([^*\n]+)\*/g, '$1<em>$2</em>');

  // Restore inline code spans.
  out = out.replace(/\u0000CODE(\d+)\u0000/g, (_m, idx: string) => codeSpans[Number(idx)] || '');
  return out;
}

interface ParsedFrontmatter {
  fields: Record<string, string>;
  body: string;
}

function parseLeadingFrontmatter(raw: string): ParsedFrontmatter | null {
  const norm = raw.replace(/\r\n/g, '\n');
  if (!norm.startsWith('---\n')) return null;
  const endIdx = norm.indexOf('\n---', 4);
  if (endIdx === -1) return null;
  const afterEnd = endIdx + 4;
  if (afterEnd < norm.length && norm[afterEnd] !== '\n') return null;

  const fmText = norm.slice(4, endIdx);
  const body = norm.slice(afterEnd).replace(/^\n+/, '');
  const fields: Record<string, string> = {};
  const lines = fmText.split('\n');

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const m = line.match(/^\s*([A-Za-z0-9_-]+)\s*:\s*(.*)$/);
    if (!m) continue;
    const key = m[1].toLowerCase();
    const val = m[2].trim();
    if (key === 'metadata' && val === '') {
      continue;
    }
    if (val === '>' || val === '>-' || val === '|' || val === '|-' || val === '') {
      const folded: string[] = [];
      const baseIndent = line.search(/\S/);
      while (i + 1 < lines.length) {
        const nxt = lines[i + 1];
        if (nxt.trim() === '') {
          i++;
          continue;
        }
        const nxtIndent = nxt.search(/\S/);
        if (nxtIndent <= baseIndent) break;
        const t = nxt.trim();
        if (t.startsWith('- ')) {
          folded.push(t.slice(2).replace(/^["']|["']$/g, ''));
        } else {
          folded.push(t);
        }
        i++;
      }
      if (folded.length > 0) {
        fields[key] = folded.join(key === 'tags' ? ', ' : ' ');
      }
    } else {
      fields[key] = val.replace(/^["']|["']$/g, '');
    }
  }

  return { fields, body };
}

function renderFrontmatterCard(fields: Record<string, string>): string {
  const pills: string[] = [];
  const name = fields.name || fields.title;
  if (name) pills.push(`<span class="dr-fm-pill strong">${escapeHTML(name)}</span>`);
  if (fields.category) pills.push(`<span class="dr-fm-pill">${escapeHTML(fields.category)}</span>`);
  if (fields.license) pills.push(`<span class="dr-fm-pill">${escapeHTML(fields.license)}</span>`);
  if (fields.version) pills.push(`<span class="dr-fm-pill">v${escapeHTML(fields.version)}</span>`);

  const tags = (fields.tags || '')
    .split(',')
    .map((t) => t.trim())
    .filter(Boolean);
  const tagsHtml =
    tags.length > 0
      ? `<div class="dr-fm-tags">${tags.map((t) => `<span class="dr-fm-tag">${escapeHTML(t)}</span>`).join('')}</div>`
      : '';

  const descHtml = fields.description
    ? `<p class="dr-fm-desc">${escapeHTML(fields.description)}</p>`
    : '';

  if (pills.length === 0 && !descHtml && !tagsHtml) {
    return '';
  }

  return `
    <div class="dr-fm-card">
      ${pills.length > 0 ? `<div class="dr-fm-pills">${pills.join('')}</div>` : ''}
      ${descHtml}
      ${tagsHtml}
    </div>
  `;
}

/**
 * Renders Markdown prose into XSS-safe HTML (all raw HTML is escaped before
 * formatting rules are applied). Leading YAML frontmatter is parsed into a
 * structured metadata card above the rendered body.
 */
export function renderMarkdown(md: string): string {
  const raw = md || '';
  const fm = parseLeadingFrontmatter(raw);
  const fmHtml = fm ? renderFrontmatterCard(fm.fields) : '';
  const bodySource = fm ? fm.body : raw;

  const lines = bodySource.replace(/\r\n/g, '\n').split('\n');
  const html: string[] = [];
  if (fmHtml) {
    html.push(fmHtml);
  }
  let inCode = false;
  let codeLines: string[] = [];
  let listType: 'ul' | 'ol' | null = null;
  let paraLines: string[] = [];

  const flushPara = () => {
    if (paraLines.length > 0) {
      html.push(`<p>${renderInline(paraLines.join(' '))}</p>`);
      paraLines = [];
    }
  };

  const closeList = () => {
    if (listType) {
      html.push(`</${listType}>`);
      listType = null;
    }
  };

  for (const line of lines) {
    const trimmed = line.trim();

    if (trimmed.startsWith('```')) {
      flushPara();
      closeList();
      if (!inCode) {
        inCode = true;
        codeLines = [];
      } else {
        html.push(`<pre class="dr-md-pre"><code>${escapeHTML(codeLines.join('\n'))}</code></pre>`);
        inCode = false;
        codeLines = [];
      }
      continue;
    }

    if (inCode) {
      codeLines.push(line);
      continue;
    }

    if (trimmed === '') {
      flushPara();
      closeList();
      continue;
    }

    if (/^(?:---|\*\*\*|___)$/.test(trimmed)) {
      flushPara();
      closeList();
      html.push('<hr />');
      continue;
    }

    const heading = trimmed.match(/^(#{1,4})\s+(.+)$/);
    if (heading) {
      flushPara();
      closeList();
      const level = heading[1].length;
      html.push(`<h${level}>${renderInline(heading[2])}</h${level}>`);
      continue;
    }

    if (trimmed.startsWith('> ')) {
      flushPara();
      closeList();
      html.push(`<blockquote>${renderInline(trimmed.slice(2))}</blockquote>`);
      continue;
    }

    const ulMatch = trimmed.match(/^[-*]\s+(.+)$/);
    if (ulMatch) {
      flushPara();
      if (listType !== 'ul') {
        closeList();
        listType = 'ul';
        html.push('<ul>');
      }
      html.push(`<li>${renderInline(ulMatch[1])}</li>`);
      continue;
    }

    const olMatch = trimmed.match(/^\d+\.\s+(.+)$/);
    if (olMatch) {
      flushPara();
      if (listType !== 'ol') {
        closeList();
        listType = 'ol';
        html.push('<ol>');
      }
      html.push(`<li>${renderInline(olMatch[1])}</li>`);
      continue;
    }

    closeList();
    paraLines.push(trimmed);
  }

  if (inCode) {
    html.push(`<pre class="dr-md-pre"><code>${escapeHTML(codeLines.join('\n'))}</code></pre>`);
  }
  flushPara();
  closeList();
  return html.join('\n');
}
