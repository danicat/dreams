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

export function dreamsLogoSVG(filterId: string): string {
  return `<svg class="dr-logo" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128" fill="none" aria-hidden="true">
  <defs>
    <filter id="${filterId}" x="-20%" y="-20%" width="140%" height="140%">
      <feMorphology in="SourceAlpha" operator="dilate" radius="4" result="expanded"/>
      <feFlood flood-color="#FFFBF5" result="haloColor"/>
      <feComposite in="haloColor" in2="expanded" operator="in" result="whiteRim"/>
      <feMerge>
        <feMergeNode in="whiteRim"/>
        <feMergeNode in="SourceGraphic"/>
      </feMerge>
    </filter>
  </defs>
  <g filter="url(#${filterId})">
    <!-- 1. Diagonal Quilted Pillow -->
    <path d="M15 60 C14 57 18 56 21 57 C27 54 33 53 39 53 L86 90 C90 94 87 99 81 101 C68 106 51 106 38 99 C23 91 17 77 17 66 C15 64 15 62 15 60 Z" fill="#C7D2FE"/>
    <path d="M27 72 C35 66 46 67 54 74 L37 84 C31 80 28 76 27 72 Z" fill="#FFFBF5"/>
    <path d="M49 93 C58 89 70 89 79 95 C70 100 58 100 49 93 Z" fill="#FFFBF5"/>
    <path d="M17 65 C20 79 31 93 48 101 C58 105 69 105 79 101 L76 96 C65 99 54 97 44 91 C31 83 24 73 22 63 Z" fill="#FFFBF5"/>
    <path d="M23 64 C27 78 40 91 57 96 C65 98 73 98 80 95" stroke="#4A355E" stroke-width="3.0" stroke-linecap="round"/>
    <path d="M36 84 C46 75 62 75 75 84" stroke="#4A355E" stroke-width="3.0" stroke-linecap="round"/>
    <path d="M15 60 C14 57 18 56 21 57 C27 54 33 53 39 53 L86 90 C90 94 87 99 81 101 C68 106 51 106 38 99 C23 91 17 77 17 66 C15 64 15 62 15 60 Z" stroke="#4A355E" stroke-width="5.2" stroke-linejoin="round"/>

    <!-- 2. Sleeping Cat Body & Tail -->
    <path d="M63 66 L99 55 C110 64 114 80 110 93 C106 103 92 107 78 105 C70 104 67 99 69 95 C71 91 77 92 83 94 C91 97 100 94 103 88 C95 94 87 94 86 91 C82 84 72 78 62 74 Z" fill="#FFFBF5" stroke="#4A355E" stroke-width="4.4" stroke-linejoin="round"/>
    <path d="M99 55 C110 64 114 80 110 93 C106 103 92 107 78 105 C70 104 67 99 69 95" stroke="#4A355E" stroke-width="5.2" stroke-linecap="round" stroke-linejoin="round"/>
    <path d="M93 73 C84 77 83 86 88 93" stroke="#4A355E" stroke-width="3.6" stroke-linecap="round"/>

    <!-- Soft Front Arm Hugging Pillow -->
    <path d="M79 69 C74 78 66 84 59 82 C55 81 55 75 61 71 C66 68 73 67 79 69 Z" fill="#FFFBF5" stroke="#4A355E" stroke-width="4.4" stroke-linejoin="round"/>

    <!-- 3. Ruffled Periwinkle Night-Capelet -->
    <path d="M64 65 L86 49 C94 50 100 52 103 56 C104 60 99 63 96 62 C96 67 90 70 86 68 C84 72 77 74 73 71 C69 74 63 72 64 65 Z" fill="#C7D2FE" stroke="#4A355E" stroke-width="4.4" stroke-linejoin="round"/>
    <path d="M68 66 C78 66 88 61 94 54" stroke="#4A355E" stroke-width="2.8" stroke-linecap="round"/>

    <!-- Strawberry Bow at Throat -->
    <g transform="translate(61, 69) rotate(-14)">
      <path d="M-2 0 L-10 -5 C-12 -1.5 -12 2 -10 5 Z" fill="#FDA4AF" stroke="#4A355E" stroke-width="3.4" stroke-linejoin="round"/>
      <path d="M2 0 L10 -5 C12 -1.5 12 2 10 5 Z" fill="#FDA4AF" stroke="#4A355E" stroke-width="3.4" stroke-linejoin="round"/>
      <circle cx="0" cy="0" r="3.2" fill="#FDA4AF" stroke="#4A355E" stroke-width="3.4"/>
    </g>

    <!-- 4. Sleepy Suyaa Head Resting Cheek-Down -->
    <path d="M36 48 C31 42 30 34 32 31 C36 30 43 31 48 33 C52 31 56 30 60 29 C64 22 69 17 72 18 C76 20 79 28 79 35 C84 39 86 46 84 52 C81 61 70 66 57 66 C45 66 36 61 36 53 C36 51 36 49 36 48 Z" fill="#FFFBF5" stroke="#4A355E" stroke-width="5.2" stroke-linejoin="round"/>
    <path d="M35 35 L44 37 L38 45 Z" fill="#FDA4AF"/>
    <path d="M64 29 L71 22 L75 33 Z" fill="#FDA4AF"/>

    <!-- Tilted Lemon Princess Crown -->
    <path d="M46 33 L43 24 L49 26.5 L51.5 19 L55.5 25 L60 20.5 L60.5 30 C55.5 32 50 33 46 33 Z" fill="#FEF08A" stroke="#4A355E" stroke-width="3.8" stroke-linejoin="round"/>

    <!-- Rosy Cheeks -->
    <ellipse cx="44" cy="60" rx="4.8" ry="2.7" transform="rotate(-12 44 60)" fill="#FDA4AF"/>
    <ellipse cx="73" cy="52" rx="4.8" ry="2.7" transform="rotate(-12 73 52)" fill="#FDA4AF"/>

    <!-- Peaceful Closed Sleeping Eyes -->
    <path d="M43 56 C46 58.5 50 57.5 51.5 54" stroke="#4A355E" stroke-width="3.6" stroke-linecap="round"/>
    <path d="M63 51 C66.5 52.5 70.5 51 71.5 47.5" stroke="#4A355E" stroke-width="3.6" stroke-linecap="round"/>

    <!-- Tiny Strawberry Nose & ':3' Mouth -->
    <ellipse cx="56" cy="54.5" rx="2.5" ry="1.8" transform="rotate(-12 56 54.5)" fill="#FDA4AF"/>
    <path d="M52.5 59.5 C54.5 61 57 60 56.8 57.8 C57.5 59.8 60.2 59.8 61.5 57.5" stroke="#4A355E" stroke-width="3.2" stroke-linecap="round" stroke-linejoin="round"/>

    <!-- Whiskers -->
    <line x1="32" y1="56" x2="39" y2="56" stroke="#4A355E" stroke-width="3.0" stroke-linecap="round"/>
    <line x1="33" y1="60.5" x2="40" y2="59.5" stroke="#4A355E" stroke-width="3.0" stroke-linecap="round"/>
    <line x1="78" y1="47.5" x2="84" y2="45.5" stroke="#4A355E" stroke-width="3.0" stroke-linecap="round"/>
    <line x1="79" y1="51.5" x2="85" y2="51" stroke="#4A355E" stroke-width="3.0" stroke-linecap="round"/>

    <!-- 5. Floating Sleep Bubbles -->
    <circle cx="90" cy="46" r="3.6" fill="#C7D2FE" stroke="#4A355E" stroke-width="3.2"/>
    <circle cx="101" cy="34" r="7.2" fill="#C7D2FE" stroke="#4A355E" stroke-width="3.8"/>
    <circle cx="98.6" cy="31.6" r="2.2" fill="#FFFBF5"/>
  </g>
</svg>`;
}

export const ICON_REFRESH = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><polyline points="21 3 21 9 15 9"/></svg>`;

export const ICON_SETTINGS = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>`;

export const ICON_CLOSE = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg>`;

export const ICON_ATLAS = `<svg class="dr-inline-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polygon points="3 6 9 3 15 6 21 3 21 18 15 21 9 18 3 21"/><line x1="9" y1="3" x2="9" y2="18"/><line x1="15" y1="6" x2="15" y2="21"/></svg>`;

export const ICON_EPISODES = `<svg class="dr-inline-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z"/><path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z"/></svg>`;

export const ICON_INSIGHTS = `<svg class="dr-inline-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9 18h6"/><path d="M10 22h4"/><path d="M15.09 14c.18-.98.65-1.74 1.41-2.5A4.65 4.65 0 0 0 18 8 6 6 0 0 0 6 8c0 1 .23 2.23 1.5 3.5A4.61 4.61 0 0 1 8.91 14"/></svg>`;

export const ICON_GRAVEYARD = `<svg class="dr-inline-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="21 8 21 21 3 21 3 8"/><rect x="1" y="3" width="22" height="5"/><line x1="10" y1="12" x2="14" y2="12"/></svg>`;
