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

import '@danicat/mcp-app-kit-ui/tokens.css';
import '@danicat/mcp-app-kit-ui/primitives.css';
import './styles.css';
import { App } from '@modelcontextprotocol/ext-apps';
import {
  AuthSetupController,
  applyThemePreference as applyKitThemePreference,
  connectAndBindTheme,
  createConfigureAISupportDialog,
  createInlineNoticeBanner,
  createModelSelector,
  createSettingsDialog,
  getDefaultModalStack,
  initKitTooltips,
  showToast as showKitToast,
  type AuthBackend,
  type AuthStatusSnapshot,
  type HostContextLike,
  type InlineNoticeBannerHandle,
  type ModelTestResult,
  type ThemeBindingHandle,
  type ThemeMode,
  type ThemePreference,
  type ToastTone,
} from '@danicat/mcp-app-kit-ui';
import {
  dreamsLogoSVG,
  ICON_GRAVEYARD,
  ICON_INSIGHTS,
  ICON_REFRESH,
  ICON_SETTINGS,
} from './icons';
import { renderMarkdown } from './markdown';
import type { MemoryGraphData } from './graph_types';
import { attachGraphInteractions, renderGardenGraph } from './graph_garden';
import { renderCosmosGraph } from './graph_cosmos';

// ---------------------------------------------------------------------------
// Types matching Go backend JSON contracts
// ---------------------------------------------------------------------------

interface StepLastRun {
  at?: string;
  duration_ms?: number;
  status?: string;
  summary?: string;
  error?: string;
}

interface HousekeepingItem {
  id: string;
  enabled: boolean;
}

interface StepConfig {
  id: string;
  enabled: boolean;
  days: string[];
  model?: string;
  thinking_level?: string;
  workers?: number;
  cap?: number;
  prompt?: string;
  target_roots?: string[];
  items?: HousekeepingItem[];
  last_run?: StepLastRun;
}

interface PipelineConfig {
  version: number;
  steps: StepConfig[];
}

interface RunState {
  run_id?: string;
  step?: string;
  status?: string;
  current?: number;
  total?: number;
  message?: string;
  started_at?: string;
  finished_at?: string;
  error?: string;
  logs?: string[];
}

interface JobLogEntry {
  timestamp?: string;
  message?: string;
}

interface JobMeta {
  current?: number;
  total?: number;
  message?: string;
  result_path?: string;
  step?: string;
}

interface JobSnapshot {
  id: string;
  kind?: string;
  state: 'running' | 'succeeded' | 'failed' | 'cancelled' | string;
  stage?: string;
  progress?: number;
  meta?: JobMeta;
  started_at?: string;
  finished_at?: string;
  error?: string;
  result?: unknown;
  logs?: JobLogEntry[];
  dropped_logs?: number;
}

interface RunStepResponse {
  run_id?: string;
  step?: string;
  status?: string;
  message?: string;
  started_at?: string;
  job?: JobSnapshot;
}

interface ToolResultLike {
  isError?: boolean;
  content?: Array<{ type?: string; text?: string }>;
  structuredContent?: Record<string, unknown>;
}

interface ServerAuthStatus {
  configured?: boolean;
  backend?: string;
  source?: string;
  project?: string;
  location?: string;
  detail?: string;
}

interface ServerSettingsPayload {
  env_path?: string;
  env_exists?: boolean;
  auth?: ServerAuthStatus;
}

interface ModelInfo {
  id: string;
  display_name?: string;
  description?: string;
}

interface PromotionNote {
  title?: string;
  target_type?: string;
  target_location?: string;
  rationale?: string;
  proposed_change?: string;
}

interface SupportingEpisode {
  slug: string;
  rel_path: string;
  title: string;
  date?: string;
  evidence?: string;
  takeaway?: string;
  exists?: boolean;
}

interface CardSummary {
  slug: string;
  kind: string;
  origin?: string;
  rel_path: string;
  title: string;
  description?: string;
  status?: string;
  score?: number;
  proof_tier?: string;
  territories?: string[];
  tags?: string[];
  promotion_eligible?: boolean;
  promotion_note?: PromotionNote;
  generated_at?: string;
  updated_at?: string;
  episode_count?: number;
  supporting_episodes?: SupportingEpisode[];
}

interface CardDetail {
  rel_path: string;
  abs_path?: string;
  title?: string;
  description?: string;
  kind?: string;
  slug?: string;
  body?: string;
  raw?: string;
  meta?: Record<string, unknown>;
  generated_at?: string;
  updated_at?: string;
  supporting_episodes?: SupportingEpisode[];
}

interface StatsSummary {
  window_days?: number;
  impressions?: {
    total?: number;
    engaged_sessions?: number;
    session_pull_rate_pct?: number | null;
  };
  reads?: { total?: number; pull_rate?: number };
  top_cards?: Array<{ card?: string; reads?: number }>;
  cards?: Array<{ card?: string; reads?: number }>;
  unpulled_cards?: Array<string | { card?: string }>;
  recall?: { zero_hit_queries?: Array<{ name?: string; count?: number }> };
}

interface SkillDraft {
  slug: string;
  schema_slug?: string;
  skill_name: string;
  summary?: string;
  skill_markdown: string;
  status?: string;
  promoted_at?: string;
  installed_path?: string;
  updated_at?: string;
}

interface SkillDraftsPayload {
  drafts?: SkillDraft[];
  candidates?: CardSummary[];
  prompt?: string;
  default_prompt?: string;
}

interface RuntimeConfigInfo {
  default_model?: string;
  nap_model?: string;
  default_thinking_level?: string;
  nap_thinking_level?: string;
  deep_research_agent?: string;
  projects_dir?: string;
  skill_preview_prompt?: string;
}

interface AppConfigInfo {
  ok?: boolean;
  auth?: { configured?: boolean; backend?: string };
  okf_dir?: string;
  brain_dir?: string;
  brain_dir_exists?: boolean;
  manifest_exists?: boolean;
  schedule_configured?: boolean;
  schedule_hour?: number;
  schedule_minute?: number;
  schedule_status?: string;
  schedule_backend?: string;
  schedule_path?: string;
  schedule_healthy?: boolean;
  schedule_exit_code?: number;
  schedule_needs_repair?: boolean;
  schedule_health_detail?: string;
  last_run_at?: string;
  last_run_status?: string;
  last_run_step?: string;
  last_run_summary?: string;
  theme_preference?: ThemePreference | '';
  settings_path?: string;
  config?: RuntimeConfigInfo;
  go_version?: string;
  bin_path?: string;
}

interface SetScheduleResult {
  schedule_configured?: boolean;
  schedule_hour?: number;
  schedule_minute?: number;
  detail?: string;
  message?: string;
  schedule_status?: string;
  schedule_backend?: string;
  schedule_path?: string;
  schedule_healthy?: boolean;
  schedule_exit_code?: number;
  schedule_needs_repair?: boolean;
  schedule_health_detail?: string;
  last_run_at?: string;
  last_run_status?: string;
  last_run_step?: string;
  last_run_summary?: string;
  theme_preference?: ThemePreference | '';
  settings_path?: string;
}

type ActiveTab = 'insights' | 'episodes' | 'atlas' | 'skills' | 'routine';
type MemoryKind = 'insights' | 'episodes' | 'atlas' | 'graveyard';
type MemoryViewMode = 'list' | 'garden' | 'cosmos';

interface DetailReturnEntry {
  relPath: string;
  title: string;
  tab: ActiveTab;
}

const THINKING_LEVELS: Array<{ value: string; label: string }> = [
  { value: '', label: 'Default' },
  { value: 'low', label: 'Low' },
  { value: 'medium', label: 'Medium' },
  { value: 'high', label: 'High' },
  { value: 'xhigh', label: 'XHigh' },
];

const WEEKDAYS: Array<{ key: string; label: string }> = [
  { key: 'Mon', label: 'M' },
  { key: 'Tue', label: 'T' },
  { key: 'Wed', label: 'W' },
  { key: 'Thu', label: 'T' },
  { key: 'Fri', label: 'F' },
  { key: 'Sat', label: 'S' },
  { key: 'Sun', label: 'S' },
];

interface StepMetaDef {
  group: string;
  title: string;
  shortTitle: string;
  layer: string;
  desc: string;
  showModel?: boolean;
  showThinking?: boolean;
  isAgent?: boolean;
  showWorkers?: boolean;
  showCap?: boolean;
  capLabel?: string;
  capMin?: number;
  capMax?: number;
  capDefault?: number;
  hasPrompt?: boolean;
}

const STEP_META: Record<string, StepMetaDef> = {
  map: {
    group: 'Diamond 1 · Memory',
    title: 'Map Episodes',
    shortTitle: 'Map',
    layer: 'episodes/',
    desc: 'Extract non-obvious bugs, decisions, and human corrections from new root transcripts.',
    showModel: true,
    showThinking: true,
    showWorkers: true,
    hasPrompt: true,
  },
  spatial: {
    group: 'Diamond 1 · Memory',
    title: 'Spatial Atlas',
    shortTitle: 'Spatial',
    layer: 'atlas/',
    desc: 'Consolidate repository guides with live architecture invariants and traps.',
    showModel: true,
    showThinking: true,
    showWorkers: true,
    hasPrompt: true,
  },
  associative: {
    group: 'Diamond 1 · Memory',
    title: 'Associative Insights',
    shortTitle: 'Associative',
    layer: 'insights/',
    desc: 'Synthesize closed-loop cross-project insights, apply 8-day decay, and flag promotion-ready insights.',
    showModel: true,
    showThinking: true,
    hasPrompt: true,
  },
  research_gate: {
    group: 'Diamond 1 · Memory',
    title: 'Research Gate',
    shortTitle: 'Research Gate',
    layer: '0–3 leads',
    desc: 'End-of-Diamond-1 gate that picks high-leverage external research leads or skips quietly on routine days.',
    showModel: true,
    showThinking: true,
    showCap: true,
    capLabel: 'Max leads',
    capMin: 1,
    capMax: 5,
    capDefault: 3,
    hasPrompt: true,
  },
  research_search: {
    group: 'Diamond 2 · Research',
    title: 'Google Search',
    shortTitle: 'Google Search',
    layer: 'search + url',
    desc: 'Fast grounded search and URL context verification of official docs, releases, and upstream fixes.',
    showModel: true,
    showThinking: true,
    showWorkers: true,
    hasPrompt: true,
  },
  research_deep: {
    group: 'Diamond 2 · Research',
    title: 'Deep Research',
    shortTitle: 'Deep Research',
    layer: 'agent',
    desc: 'Multi-source comparative investigation using the Deep Research agent for deeper architectural questions.',
    showModel: true,
    isAgent: true,
    showCap: true,
    capLabel: 'Max deep runs',
    capMin: 0,
    capMax: 5,
    capDefault: 2,
    hasPrompt: true,
  },
  consolidate: {
    group: 'Diamond 2 · Research',
    title: 'Final Consolidation',
    shortTitle: 'Consolidation',
    layer: 'insights/',
    desc: 'Synthesize staged findings into verified external insight cards and rebuild the memory index, even when external research is skipped.',
    showModel: true,
    showThinking: true,
    hasPrompt: true,
  },
};

// ---------------------------------------------------------------------------
// Application State (in-memory only; zero localStorage)
// ---------------------------------------------------------------------------

const state = {
  tab: 'insights' as ActiveTab,
  graveyardMode: false,
  editingStepId: '',
  stagePromptDraft: '',
  defaultPrompts: {} as Record<string, string>,
  liveModels: [] as ModelInfo[],
  pipeline: null as PipelineConfig | null,
  runState: null as RunState | null,
  activeJobId: '',
  activeJobKind: '',
  pollInFlight: false,
  memoryViewMode: 'list' as MemoryViewMode,
  memoryGraph: null as MemoryGraphData | null,
  graphLoading: false,
  selectedCardPaths: [] as string[],
  combineGuidance: '',
  combineRunning: false,
  memoryFilter: '',
  territoryFilter: '',
  pendingCard: '',
  cards: [] as CardSummary[],
  cardsByKind: {} as Partial<Record<MemoryKind, CardSummary[]>>,
  cardsTerritoryKey: '',
  statsLoaded: false,
  skillDraftsLoaded: false,
  selectedCard: null as CardDetail | null,
  selectedRelPath: '',
  detailReturnStack: [] as DetailReturnEntry[],
  cardLoading: false,
  digDeeperOpen: false,
  digDeeperFocus: '',
  digDeeperModel: '',
  digDeeperThinking: 'high',
  digDeeperResultPath: '',
  confirmDeleteRel: '',
  confirmDeleteAllKind: '',
  skillDrafts: [] as SkillDraft[],
  skillCandidates: [] as CardSummary[],
  selectedDraftSlug: '',
  skillDraftLoadingSlug: '',
  skillDraftRaw: false,
  skillFeedback: '',
  skillPromptCustom: '',
  skillPromptDefault: '',
  skillPromptEditor: '',
  skillPromptSaving: false,
  stats: null as StatsSummary | null,
  appConfig: null as AppConfigInfo | null,
  themePreference: 'system' as ThemePreference,
  hostTheme: undefined as ThemeMode | undefined,
  lastHostContext: undefined as HostContextLike | undefined,
  settingsDirty: false,
  settingsForm: {
    default_model: '',
    nap_model: '',
    default_thinking_level: '',
    nap_thinking_level: '',
    deep_research_agent: '',
    projects_dir: '',
  },
  settingsSaving: false,
  scheduleHour: 3,
  scheduleMinute: 0,
  scheduleBusy: false,
  loading: false,
  pollTimer: 0 as number | undefined,
  lastViewKey: '',
  lastOpenSignature: '',
  bootstrapped: false,
};

function isMemoryTab(tab: ActiveTab): boolean {
  return tab === 'insights' || tab === 'episodes' || tab === 'atlas';
}

function activeMemoryKind(): MemoryKind {
  if (state.graveyardMode) return 'graveyard';
  if (state.tab === 'episodes') return 'episodes';
  if (state.tab === 'atlas') return 'atlas';
  return 'insights';
}

declare const __APP_VERSION__: string;

const app = new App({ name: 'Dreams', version: __APP_VERSION__ }, {}, { autoResize: false });
const isHosted = window.parent !== null && window.parent !== window;
let connected = false;
let suppressAuthSync = false;

function requireEl<T extends HTMLElement>(id: string): T {
  const el = document.getElementById(id);
  if (!el) {
    throw new Error(`Missing required element #${id}`);
  }
  return el as T;
}

const headerEl = requireEl<HTMLElement>('dr-app-header');
const appMainEl = requireEl<HTMLDivElement>('dr-app-main');
const modelDatalistEl = requireEl<HTMLDataListElement>('dr-model-list');

// ---------------------------------------------------------------------------
// Defensive tool result & kit auth helpers
// ---------------------------------------------------------------------------

function extractToolText(result: ToolResultLike | undefined): string {
  if (!result || !Array.isArray(result.content)) {
    return '';
  }
  return result.content
    .filter((item) => item && item.type === 'text' && typeof item.text === 'string')
    .map((item) => item.text ?? '')
    .join('\n')
    .trim();
}

function extractPayload<T>(result: unknown): T | null {
  if (!result || typeof result !== 'object') return null;
  const r = result as ToolResultLike;
  if (r.isError) {
    const msg = extractToolText(r) || 'Tool call failed';
    throw new Error(msg);
  }
  if (r.structuredContent && typeof r.structuredContent === 'object') {
    return r.structuredContent as T;
  }
  const text = r.content?.find((c) => c.type === 'text' && c.text)?.text;
  if (text) {
    try {
      return JSON.parse(text) as T;
    } catch {
      return null;
    }
  }
  return null;
}

async function callAppTool(
  name: string,
  args: Record<string, unknown> = {},
): Promise<ToolResultLike> {
  if (!connected) {
    throw new Error('Host connection is unavailable outside an MCP Apps host.');
  }
  return (await app.callServerTool({ name, arguments: args })) as ToolResultLike;
}

async function callTool<T>(name: string, args: Record<string, unknown> = {}): Promise<T | null> {
  const res = await callAppTool(name, args);
  return extractPayload<T>(res);
}

function isAuthBackend(value: unknown): value is AuthBackend {
  return value === 'gemini_enterprise' || value === 'gemini_api' || value === 'none';
}

function toAuthStatusSnapshot(
  payload: ServerSettingsPayload | undefined,
  fallback: AuthStatusSnapshot,
): AuthStatusSnapshot {
  if (!payload || typeof payload !== 'object') {
    return fallback;
  }
  const auth = payload.auth ?? {};
  const backend: AuthBackend = isAuthBackend(auth.backend) ? auth.backend : fallback.backend;
  return {
    configured: Boolean(auth.configured),
    backend,
    envPath:
      typeof payload.env_path === 'string' && payload.env_path.length > 0
        ? payload.env_path
        : fallback.envPath,
    envExists: typeof payload.env_exists === 'boolean' ? payload.env_exists : fallback.envExists,
    source: typeof auth.source === 'string' ? auth.source : undefined,
    project: typeof auth.project === 'string' ? auth.project : fallback.project,
    location:
      typeof auth.location === 'string' && auth.location.length > 0
        ? auth.location
        : (fallback.location ?? 'global'),
    detail:
      typeof auth.detail === 'string' && auth.detail.length > 0
        ? auth.detail
        : fallback.detail,
  };
}

function inferToastTone(msg: string): ToastTone {
  if (/\b(fail|failed|error|unavailable|could not)\b/i.test(msg)) {
    return 'danger';
  }
  if (/\b(saved|completed|combined|revived|copied|enabled|repaired|recorded|revised)\b/i.test(msg)) {
    return 'success';
  }
  return 'info';
}

function showToast(msg: string, tone?: ToastTone, title?: string): void {
  const trimmed = msg.trim();
  if (!trimmed) return;
  showKitToast({
    tone: tone ?? inferToastTone(trimmed),
    title,
    message: trimmed,
  });
}

function updateModelDatalist(): void {
  modelDatalistEl.innerHTML = state.liveModels
    .map((m) => `<option value="${esc(m.id)}">${esc(m.display_name || m.id)}</option>`)
    .join('');
}

// ---------------------------------------------------------------------------
// Kit Auth Setup Controller & Settings Dialog
// ---------------------------------------------------------------------------

const initialAuthStatus: AuthStatusSnapshot = {
  configured: false,
  backend: 'none',
  envPath: isHosted
    ? '~/.gemini/antigravity/plugin_data/dreams/.env'
    : '~/.gemini/antigravity/plugin_data/dreams/.env',
  envExists: false,
  project: '',
  location: 'global',
  detail: 'App AI authentication is not configured.',
};

const authController: AuthSetupController = new AuthSetupController({
  status: initialAuthStatus,
  open: false,
  allowDismiss: true,
  bridge: {
    configureEnterpriseAuth: async ({ project, location }) => {
      const result = await callAppTool('app_configure_enterprise_auth', {
        project,
        location,
      });
      if (result.isError) {
        throw new Error(extractToolText(result) || 'Could not save Enterprise settings.');
      }
      const status = toAuthStatusSnapshot(
        extractPayload<ServerSettingsPayload>(result) ?? undefined,
        authController.getSnapshot().status,
      );
      return {
        status,
        message: 'Saved project and location. Select Test to verify access.',
      };
    },
    refreshAuth: async ({ expected_backend }) => {
      const result = await callAppTool('app_refresh_auth', {
        expected_backend,
      });
      if (result.isError) {
        const message = extractToolText(result) || 'Authentication verification failed.';
        let latest: AuthStatusSnapshot = authController.getSnapshot().status;
        try {
          const settingsRes = await callAppTool('app_get_settings');
          if (!settingsRes.isError) {
            const payload = extractPayload<ServerSettingsPayload>(settingsRes);
            if (payload) {
              latest = toAuthStatusSnapshot(payload, latest);
            }
          }
        } catch {
          // Keep last known status when follow-up settings fetch fails.
        }
        return {
          ok: false,
          status: latest,
          message,
        };
      }
      const status = toAuthStatusSnapshot(
        extractPayload<ServerSettingsPayload>(result) ?? undefined,
        authController.getSnapshot().status,
      );
      const ok = Boolean(status.configured && status.backend === expected_backend);
      if (ok && connected) {
        void loadLiveModels();
      }
      return {
        ok,
        status,
        message: ok
          ? expected_backend === 'gemini_enterprise'
            ? 'Connection verified. Select Continue to proceed.'
            : 'API key verified. Select Continue to proceed.'
          : status.detail || 'Authentication verification failed.',
      };
    },
  },
  onContinue: () => {
    syncShell();
    if (connected) {
      void loadLiveModels();
      void hydrateWorkspaceData();
    }
  },
  onDismiss: () => {
    syncShell();
  },
});

const authDialog = createConfigureAISupportDialog({
  controller: authController,
  mountParent: document.body,
});

function openConfigureAppAI(reason?: string): Promise<AuthStatusSnapshot | null> {
  const current = authController.getSnapshot().status;
  return authDialog.openConfigureAISupport({
    tab: current.backend === 'gemini_api' ? 'api_key' : 'enterprise',
    reason,
  });
}

async function requireAppAIAuth(reason: string): Promise<boolean> {
  const status = await authDialog.ensureAIAuth({ reason });
  return Boolean(status?.configured);
}

const DEFAULT_CONSOLIDATION_MODEL = 'gemini-4-neon';

const settingsDialog = createSettingsDialog({
  title: 'Settings',
  mountParent: document.body,
  modalStack: getDefaultModalStack(),
  onConfigureAuth: () => {
    void openConfigureAppAI();
  },
  onOpen: () => {
    state.settingsDirty = false;
    if (state.appConfig) {
      syncAppConfigToState(state.appConfig, false);
    }
    renderSettingsPrefs();
    if (connected) {
      void Promise.all([
        loadAppConfig(),
        refreshAuthSettingsSilent(),
        isAuthGreen() ? loadLiveModels() : Promise.resolve(),
      ]);
    }
  },
});

const modelSelector = createModelSelector({
  title: 'App AI Model',
  defaultModel: DEFAULT_CONSOLIDATION_MODEL,
  description:
    'Select a preset or enter any custom model ID for consolidation. Test checks the exact ID with zero fallback.',
  presets: [
    {
      id: 'gemini-4-neon',
      label: 'gemini-4-neon',
      description: 'Default Dreams consolidation model',
    },
    {
      id: 'gemini-4-hydrogen',
      label: 'gemini-4-hydrogen',
      description: 'Fast model for naps and light passes',
    },
    {
      id: 'gemini-2.5-flash',
      label: 'gemini-2.5-flash',
      description: 'Fast general-purpose Gemini Flash model',
    },
    {
      id: 'gemini-2.5-pro',
      label: 'gemini-2.5-pro',
      description: 'Higher-reasoning Gemini Pro model',
    },
  ],
  scope: 'global',
  onSave: async (modelId: string) => {
    const updated = await callTool<AppConfigInfo>('app_save_settings', {
      default_model: modelId,
    });
    if (updated) {
      state.appConfig = {
        ...updated,
        config: {
          ...(updated.config ?? {}),
          default_model: updated.config?.default_model || modelId,
        },
      };
    } else if (state.appConfig) {
      state.appConfig = {
        ...state.appConfig,
        config: {
          ...(state.appConfig.config ?? {}),
          default_model: modelId,
        },
      };
    }
    state.settingsForm.default_model = modelId;
    modelSelector.setSnapshot({
      defaultModel: DEFAULT_CONSOLIDATION_MODEL,
      globalModel: modelId,
    });
    showKitToast({
      id: 'model-saved',
      tone: 'success',
      title: 'App AI model saved',
      message: `Saved ${modelId} for General settings.`,
    });
  },
  onTest: async (modelId: string): Promise<ModelTestResult> => {
    const res = await callAppTool('app_test_model', { model: modelId });
    if (res.isError) {
      return {
        ok: false,
        message: extractToolText(res) || `Model test failed for ${modelId}.`,
      };
    }
    const out = extractPayload<{
      ok?: boolean;
      model?: string;
      latency_ms?: number;
      message?: string;
    }>(res);
    return {
      ok: Boolean(out?.ok),
      latencyMs: typeof out?.latency_ms === 'number' ? out.latency_ms : undefined,
      message: out?.message || extractToolText(res) || `Verified ${modelId}.`,
    };
  },
});
settingsDialog.body.appendChild(modelSelector.element);

const settingsPrefsEl = document.createElement('div');
settingsPrefsEl.className = 'dr-settings-prefs';
settingsDialog.body.appendChild(settingsPrefsEl);

const schedHealthBanner: InlineNoticeBannerHandle = createInlineNoticeBanner();
const standaloneBanner: InlineNoticeBannerHandle = createInlineNoticeBanner();
let themeBinding: ThemeBindingHandle | null = null;

function applyServerSettings(payload: ServerSettingsPayload | undefined): void {
  if (!payload || typeof payload !== 'object') {
    return;
  }
  const prev = authController.getSnapshot();
  const nextStatus = toAuthStatusSnapshot(payload, prev.status);
  suppressAuthSync = true;
  try {
    authController.receiveStatusUpdate(nextStatus);
  } finally {
    suppressAuthSync = false;
  }
  syncShell();
}

function isAuthGreen(): boolean {
  return Boolean(authController.getSnapshot().status.configured);
}

authController.subscribe(() => {
  if (!suppressAuthSync) {
    syncShell();
  }
});

function applyThemePreference(pref: ThemePreference): void {
  state.themePreference = pref;
  if (themeBinding) {
    themeBinding.setPreference(pref);
    return;
  }
  applyKitThemePreference(pref, {
    hostContext: state.lastHostContext ?? (state.hostTheme ? { theme: state.hostTheme } : undefined),
  });
}

async function setThemePreference(pref: ThemePreference): Promise<void> {
  applyThemePreference(pref);
  renderSettingsPrefs();
  if (!connected) return;
  try {
    const updated = await callTool<AppConfigInfo>('app_save_settings', {
      theme_preference: pref,
    });
    if (updated) {
      syncAppConfigToState(updated, true);
    }
  } catch (err) {
    showToast(`Could not save theme preference: ${errorText(err)}`);
  }
}

// ---------------------------------------------------------------------------
// Data loaders & mutations
// ---------------------------------------------------------------------------

function isSettingsFormFocused(): boolean {
  return Boolean(document.activeElement && settingsDialog.body.contains(document.activeElement));
}

function settingsConfigChanged(prev: AppConfigInfo | null, next: AppConfigInfo): boolean {
  if (!prev) return true;
  const pc = prev.config;
  const nc = next.config;
  return (
    (prev.okf_dir || '') !== (next.okf_dir || '') ||
    (prev.brain_dir || '') !== (next.brain_dir || '') ||
    (prev.settings_path || '') !== (next.settings_path || '') ||
    (prev.theme_preference || '') !== (next.theme_preference || '') ||
    (pc?.default_model || '') !== (nc?.default_model || '') ||
    (pc?.nap_model || '') !== (nc?.nap_model || '') ||
    (pc?.default_thinking_level || '') !== (nc?.default_thinking_level || '') ||
    (pc?.nap_thinking_level || '') !== (nc?.nap_thinking_level || '') ||
    (pc?.deep_research_agent || '') !== (nc?.deep_research_agent || '') ||
    (pc?.projects_dir || '') !== (nc?.projects_dir || '')
  );
}

function syncAppConfigToState(cfg: AppConfigInfo | null, preserveForm = false): void {
  if (!cfg) return;
  state.appConfig = cfg;
  if (typeof cfg.schedule_hour === 'number' && cfg.schedule_hour >= 0 && cfg.schedule_hour <= 23) {
    state.scheduleHour = cfg.schedule_hour;
  }
  if (
    typeof cfg.schedule_minute === 'number' &&
    cfg.schedule_minute >= 0 &&
    cfg.schedule_minute <= 59
  ) {
    state.scheduleMinute = cfg.schedule_minute;
  }
  if (
    cfg.theme_preference === 'light' ||
    cfg.theme_preference === 'dark' ||
    cfg.theme_preference === 'system'
  ) {
    if (cfg.theme_preference !== state.themePreference) {
      applyThemePreference(cfg.theme_preference);
    }
  }
  const c = cfg.config;
  if (!preserveForm) {
    if (c) {
      state.settingsForm = {
        default_model: c.default_model || '',
        nap_model: c.nap_model || '',
        default_thinking_level: c.default_thinking_level || '',
        nap_thinking_level: c.nap_thinking_level || '',
        deep_research_agent: c.deep_research_agent || '',
        projects_dir: c.projects_dir || '',
      };
    }
    modelSelector.setSnapshot({
      defaultModel: DEFAULT_CONSOLIDATION_MODEL,
      globalModel: c?.default_model || '',
    });
  }
}

async function refreshAuthSettingsSilent(): Promise<void> {
  if (!connected) return;
  try {
    const res = await callAppTool('app_get_settings');
    if (!res.isError) {
      const payload = extractPayload<ServerSettingsPayload>(res);
      if (payload) {
        applyServerSettings(payload);
      }
    }
  } catch {
    // Keep existing auth status if silent refresh fails.
  }
}

async function loadAppConfig(): Promise<void> {
  try {
    const prevCfg = state.appConfig;
    const cfg = await callTool<AppConfigInfo>('app_get_app_config');
    if (cfg) {
      const preserveForm =
        settingsDialog.dialog.open && (state.settingsDirty || isSettingsFormFocused());
      const changed = settingsConfigChanged(prevCfg, cfg);
      syncAppConfigToState(cfg, preserveForm);
      if (!preserveForm && changed) {
        renderSettingsPrefs();
      }
    }
  } catch (err) {
    showToast(`App config check failed: ${errorText(err)}`);
  }
  render();
}

async function loadLiveModels(): Promise<void> {
  try {
    const res = await callTool<{ models?: ModelInfo[] }>('app_list_models');
    if (res?.models) {
      state.liveModels = res.models;
      updateModelDatalist();
    }
  } catch {
    // Offline or unauthenticated: free-text model inputs continue working cleanly.
  }
}

let activeGraphDispose: (() => void) | null = null;
let graphLoadSeq = 0;
let memoryLoadSeq = 0;

function invalidateMemoryCaches(): void {
  state.cardsByKind = {};
  state.memoryGraph = null;
  state.statsLoaded = false;
}

function disposeActiveGraph(): void {
  if (activeGraphDispose) {
    const dispose = activeGraphDispose;
    activeGraphDispose = null;
    dispose();
  }
}

function isAtlasGraphView(): boolean {
  return (
    state.tab === 'atlas' &&
    !state.graveyardMode &&
    !state.selectedRelPath &&
    state.memoryViewMode !== 'list'
  );
}

async function loadMemoryGraph(opts?: { force?: boolean }): Promise<void> {
  if (!connected || !isAtlasGraphView()) return;
  if (!opts?.force && state.memoryGraph) {
    state.graphLoading = false;
    render();
    return;
  }
  const reqSeq = ++graphLoadSeq;
  state.graphLoading = true;
  render();
  try {
    const data = await callTool<MemoryGraphData>('app_get_memory_graph');
    if (reqSeq !== graphLoadSeq || !isAtlasGraphView()) return;
    state.memoryGraph = data;
  } catch (err) {
    if (reqSeq === graphLoadSeq && isAtlasGraphView()) {
      showToast(`Failed to load memory graph: ${errorText(err)}`);
    }
  } finally {
    if (reqSeq === graphLoadSeq) {
      state.graphLoading = false;
      if (isAtlasGraphView()) {
        render();
      }
    }
  }
}

function formatJobLogs(logs: JobLogEntry[] | undefined, dropped?: number): string[] {
  const out: string[] = [];
  if (dropped && dropped > 0) {
    out.push(`... (${dropped} earlier log lines omitted)`);
  }
  if (Array.isArray(logs)) {
    for (const entry of logs) {
      if (typeof entry === 'string') {
        out.push(entry);
      } else if (entry && typeof entry === 'object') {
        const msg = entry.message ?? '';
        if (entry.timestamp) {
          const d = new Date(entry.timestamp);
          const ts = Number.isNaN(d.getTime())
            ? entry.timestamp
            : `${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`;
          out.push(`[${ts}] ${msg}`);
        } else {
          out.push(msg);
        }
      }
    }
  }
  return out;
}

function jobSnapshotToRunState(
  job: JobSnapshot,
  fallbackStep = '',
  fallbackMessage = '',
): RunState {
  const meta = job.meta;
  const step = job.stage || meta?.step || job.kind || fallbackStep || 'routine';
  const status = job.state === 'succeeded' ? 'completed' : job.state;
  const progressText =
    typeof meta?.current === 'number' && typeof meta?.total === 'number' && meta.total > 0
      ? `${meta.current}/${meta.total}`
      : '';
  const message =
    meta?.message ||
    progressText ||
    job.error ||
    (status === 'running' ? fallbackMessage || 'in progress...' : status);
  return {
    run_id: job.id,
    step,
    status,
    current: meta?.current,
    total: meta?.total,
    message,
    started_at: job.started_at,
    finished_at: job.finished_at,
    error: job.error,
    logs: formatJobLogs(job.logs, job.dropped_logs),
  };
}

function extractDigResultPath(job?: JobSnapshot): string {
  if (job?.meta?.result_path) return job.meta.result_path;
  if (job?.result && typeof job.result === 'object') {
    const r = job.result as { target_rel_path?: string; result_path?: string };
    if (r.target_rel_path) return r.target_rel_path;
    if (r.result_path) return r.result_path;
  }
  return '';
}

async function startDigDeeper(relPath: string): Promise<void> {
  if (!(await requireAppAIAuth('Configure App AI to run a grounded deep dive.'))) {
    return;
  }
  try {
    const args: Record<string, unknown> = {
      rel_path: relPath,
      thinking_level: state.digDeeperThinking || 'high',
    };
    if (state.digDeeperModel.trim()) args.model = state.digDeeperModel.trim();
    if (state.digDeeperFocus.trim()) args.focus = state.digDeeperFocus.trim();
    const res = await callTool<RunStepResponse>('app_dig_deeper', args);
    const fallbackMessage = res?.message || 'Digging deeper...';
    state.activeJobId = res?.job?.id || res?.run_id || '';
    state.activeJobKind = res?.job?.kind || 'dig_deeper';
    state.digDeeperResultPath = extractDigResultPath(res?.job);
    state.runState = res?.job
      ? jobSnapshotToRunState(res.job, res.step || 'dig_deeper', fallbackMessage)
      : {
          run_id: res?.run_id || '',
          step: res?.step || 'dig_deeper',
          status: res?.status || 'running',
          message: fallbackMessage,
          started_at: res?.started_at || new Date().toISOString(),
          logs: [],
        };
    startRunPolling();
    showToast('Started deep dive');
  } catch (err) {
    showToast(`Dig deeper failed: ${errorText(err)}`);
  }
  render();
}

function hasManifest(cfg: AppConfigInfo | null): boolean {
  if (!cfg) return true;
  return Boolean(cfg.manifest_exists);
}

function isScheduleEnabled(cfg: AppConfigInfo | null): boolean {
  if (!cfg) return false;
  if (typeof cfg.schedule_configured === 'boolean') {
    return cfg.schedule_configured;
  }
  const st = (cfg.schedule_status || '').toLowerCase();
  if (st.includes('not installed') || st.includes('not configured')) {
    return false;
  }
  return st.includes('configured') || st.includes('installed');
}

async function setNightlySchedule(enabled: boolean): Promise<void> {
  if (
    enabled &&
    !(await requireAppAIAuth('Configure App AI before enabling the nightly consolidation schedule.'))
  ) {
    render();
    return;
  }
  state.scheduleBusy = true;
  render();
  try {
    const res = await callTool<SetScheduleResult>('app_set_schedule', {
      enabled,
      hour: state.scheduleHour,
      minute: state.scheduleMinute,
    });
    const nextConfigured =
      typeof res?.schedule_configured === 'boolean' ? res.schedule_configured : enabled;
    if (state.appConfig) {
      state.appConfig.schedule_configured = nextConfigured;
      state.appConfig.schedule_hour = res?.schedule_hour ?? state.scheduleHour;
      state.appConfig.schedule_minute = res?.schedule_minute ?? state.scheduleMinute;
      if (res?.schedule_status !== undefined) state.appConfig.schedule_status = res.schedule_status;
      if (res?.schedule_backend !== undefined) state.appConfig.schedule_backend = res.schedule_backend;
      if (res?.schedule_path !== undefined) state.appConfig.schedule_path = res.schedule_path;
      state.appConfig.schedule_healthy = res?.schedule_healthy ?? nextConfigured;
      state.appConfig.schedule_exit_code = res?.schedule_exit_code ?? 0;
      state.appConfig.schedule_needs_repair = Boolean(res?.schedule_needs_repair);
      state.appConfig.schedule_health_detail = res?.schedule_health_detail ?? '';
    }
    await loadAppConfig();
    showToast(
      res?.message ||
        (nextConfigured
          ? `Nightly schedule enabled (${pad2(state.scheduleHour)}:${pad2(state.scheduleMinute)})`
          : 'Nightly schedule disabled'),
    );
  } catch (err) {
    showToast(`Schedule update failed: ${errorText(err)}`);
  } finally {
    state.scheduleBusy = false;
    render();
  }
}

async function repairNightlySchedule(): Promise<void> {
  await setNightlySchedule(true);
}

async function saveSettings(overrideSkillPrompt?: string): Promise<void> {
  state.settingsSaving = true;
  renderSettingsPrefs();
  try {
    const skillPrompt =
      overrideSkillPrompt !== undefined ? overrideSkillPrompt : state.skillPromptCustom;
    const activeDefaultModel =
      modelSelector.getModelId() || state.settingsForm.default_model.trim();
    const updated = await callTool<AppConfigInfo>('app_save_settings', {
      default_model: activeDefaultModel,
      nap_model: state.settingsForm.nap_model.trim(),
      default_thinking_level: state.settingsForm.default_thinking_level,
      nap_thinking_level: state.settingsForm.nap_thinking_level,
      deep_research_agent: state.settingsForm.deep_research_agent.trim(),
      projects_dir: state.settingsForm.projects_dir.trim(),
      skill_preview_prompt: skillPrompt,
    });
    state.settingsDirty = false;
    if (updated) {
      syncAppConfigToState(updated, false);
    } else {
      await loadAppConfig();
    }
    if (overrideSkillPrompt === undefined) {
      showToast('Settings saved and applied');
    }
  } catch (err) {
    showToast(`Save settings failed: ${errorText(err)}`);
  } finally {
    state.settingsSaving = false;
    renderSettingsPrefs();
    render();
  }
}

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

async function loadRoutine(opts?: { background?: boolean }): Promise<void> {
  if (!connected) return;
  const background = Boolean(opts?.background);
  try {
    const needDrafts = !background && !state.skillDraftsLoaded;
    const [routineData, appCfgData, draftsData] = await Promise.all([
      callTool<{
        pipeline?: PipelineConfig;
        run_state?: RunState;
        default_prompts?: Record<string, string>;
      }>('app_get_routine').catch((err) => {
        if (!background) showToast(`Failed to load routine: ${errorText(err)}`);
        return null;
      }),
      callTool<AppConfigInfo>('app_get_app_config').catch((err) => {
        if (!background) showToast(`Failed to load app config: ${errorText(err)}`);
        return null;
      }),
      needDrafts
        ? callTool<SkillDraftsPayload>('app_list_skill_drafts').catch(() => null)
        : Promise.resolve(null),
      pollRunStatusOnce(!state.activeJobId || state.runState?.status !== 'running'),
    ]);
    if (routineData?.pipeline) {
      state.pipeline = routineData.pipeline;
    }
    if (routineData?.default_prompts) {
      state.defaultPrompts = routineData.default_prompts;
    }
    if (routineData?.run_state && !state.activeJobId) {
      state.runState = routineData.run_state;
    }
    if (appCfgData && !settingsDialog.dialog.open) {
      syncAppConfigToState(appCfgData);
      renderSettingsPrefs();
    }
    if (draftsData) {
      applySkillDraftsPayload(draftsData);
    }
  } catch (err) {
    if (!background) showToast(`Failed to load routine: ${errorText(err)}`);
  }
  if (state.tab === 'routine') {
    render();
  } else {
    renderHeader();
    syncScheduleBanners(appMainEl);
  }
}

async function hydrateWorkspaceData(): Promise<void> {
  if (!connected) return;
  if (isMemoryTab(state.tab)) {
    const primary = isAtlasGraphView() ? loadMemoryGraph() : loadMemoryAndStats();
    const bgDrafts = loadSkillDrafts();
    const bgRoutine = loadRoutine({ background: true });
    await primary;
    if (state.pendingCard) {
      const cardPath = state.pendingCard;
      state.pendingCard = '';
      await openCard(cardPath);
    }
    void Promise.all([bgDrafts, bgRoutine]);
  } else if (state.tab === 'skills') {
    const primary = loadSkillDrafts();
    void loadRoutine({ background: true });
    await primary;
  } else {
    await loadRoutine();
  }
}

async function bootHydration(): Promise<void> {
  if (!connected) return;
  if (!state.bootstrapped) {
    state.bootstrapped = true;
    state.lastOpenSignature = `${state.tab}|${state.graveyardMode ? 'gy' : ''}|${state.territoryFilter}|${state.pendingCard}`;
  }
  await Promise.all([refreshAuthSettingsSilent(), hydrateWorkspaceData()]);
}

function applySkillDraftsPayload(data: SkillDraftsPayload): void {
  state.skillDrafts = data.drafts || [];
  state.skillCandidates = data.candidates || [];
  state.skillPromptCustom = data.prompt || '';
  state.skillPromptDefault = data.default_prompt || '';
  state.skillPromptEditor = state.skillPromptCustom || state.skillPromptDefault;
  state.skillDraftsLoaded = true;
}

async function loadSkillDrafts(): Promise<void> {
  try {
    const data = await callTool<SkillDraftsPayload>('app_list_skill_drafts');
    if (data) {
      applySkillDraftsPayload(data);
    }
  } catch (err) {
    showToast(`Failed to load skill drafts: ${errorText(err)}`);
  }
  if (state.tab === 'skills') {
    render();
  } else {
    renderHeader();
  }
}

async function saveRoutineEager(): Promise<void> {
  if (!state.pipeline) return;
  try {
    const res = await callTool<{ pipeline?: PipelineConfig }>('app_save_routine', {
      pipeline: state.pipeline,
    });
    if (res?.pipeline) {
      state.pipeline = res.pipeline;
    }
  } catch (err) {
    showToast(`Save failed: ${errorText(err)}`);
  }
  render();
}

async function runStep(stepId: string): Promise<void> {
  if (!(await requireAppAIAuth('Configure App AI to run Dreams consolidation.'))) {
    return;
  }
  // Optimistically clear stale errors and last_run immediately on click
  // so old red error banners vanish before the async RPC returns.
  if (state.pipeline) {
    const napSteps = new Set(['map', 'spatial', 'associative', 'consolidate']);
    const researchSteps = new Set([
      'research_gate',
      'research_search',
      'research_deep',
      'consolidate',
    ]);
    for (const s of state.pipeline.steps) {
      if (stepId === 'all') {
        if (s.enabled) s.last_run = undefined;
      } else if (stepId === 'nap') {
        if (napSteps.has(s.id)) s.last_run = undefined;
      } else if (stepId === 'research') {
        if (researchSteps.has(s.id)) s.last_run = undefined;
      } else if (s.id === stepId) {
        s.last_run = undefined;
      }
    }
  }
  const optimisticStart = new Date().toISOString();
  state.activeJobId = '';
  state.activeJobKind = stepId;
  state.runState = {
    run_id: '',
    step: stepId,
    status: 'running',
    message: `Starting ${stepId}...`,
    started_at: optimisticStart,
    error: undefined,
    logs: [],
  };
  render();

  try {
    const res = await callTool<RunStepResponse>('app_run_step', { step: stepId });
    const fallbackMessage = res?.message || state.runState?.message || `Starting ${stepId}...`;
    state.activeJobId = res?.job?.id || res?.run_id || '';
    state.activeJobKind = res?.job?.kind || stepId;
    state.runState = res?.job
      ? jobSnapshotToRunState(res.job, res.step || stepId, fallbackMessage)
      : {
          run_id: res?.run_id || '',
          step: res?.step || stepId,
          status: res?.status || 'running',
          message: fallbackMessage,
          started_at: res?.started_at || optimisticStart,
          error: undefined,
          logs: [],
        };
    startRunPolling();
    showToast(
      stepId === 'all'
        ? 'Started full Dream routine'
        : stepId === 'nap'
          ? 'Started initial nap'
          : `Started ${stepId}`,
    );
  } catch (err) {
    state.runState = {
      status: 'failed',
      step: stepId,
      error: errorText(err),
    };
    showToast(`Could not start run: ${errorText(err)}`);
  }
  render();
}

async function cancelRun(): Promise<void> {
  try {
    let jobId = state.activeJobId || state.runState?.run_id || '';
    if (!jobId) {
      const listRes = await callTool<{ jobs?: JobSnapshot[] }>('app_list_jobs');
      const jobs = Array.isArray(listRes?.jobs) ? listRes.jobs : [];
      jobId = jobs.find((j) => j.state === 'running')?.id || '';
    }
    if (!jobId) {
      showToast('No active job to cancel');
      return;
    }
    state.activeJobId = jobId;
    const snap = await callTool<JobSnapshot>('app_cancel_job', { id: jobId });
    if (snap && typeof snap.id === 'string') {
      state.runState = jobSnapshotToRunState(snap, state.runState?.step || '');
    }
    showToast('Cancellation requested');
    await pollRunStatusOnce();
  } catch (err) {
    showToast(`Cancel failed: ${errorText(err)}`);
  }
}

function startRunPolling(): void {
  if (state.pollTimer) return;
  state.pollTimer = window.setInterval(() => {
    void pollRunStatusOnce();
  }, 1500);
}

function stopRunPolling(): void {
  if (state.pollTimer) {
    window.clearInterval(state.pollTimer);
    state.pollTimer = undefined;
  }
}

async function pollRunStatusOnce(discover = false): Promise<void> {
  if (!connected || state.pollInFlight) return;
  state.pollInFlight = true;
  try {
    const wasRunning = state.runState?.status === 'running';
    const prevStep = state.runState?.step || '';

    let targetJobId = state.activeJobId;
    if (!targetJobId || discover) {
      const listRes = await callTool<{ jobs?: JobSnapshot[] }>('app_list_jobs');
      const jobs = Array.isArray(listRes?.jobs) ? listRes.jobs : [];
      const runningJob = jobs.find((j) => j.state === 'running');
      if (runningJob) {
        targetJobId = runningJob.id;
      } else if (targetJobId && jobs.some((j) => j.id === targetJobId)) {
        // Keep tracking the known terminal job while it remains in the registry.
      } else if (jobs.length > 0) {
        targetJobId = jobs[0].id;
      } else {
        state.activeJobId = '';
        stopRunPolling();
        return;
      }
    }

    state.activeJobId = targetJobId;
    const snap = await callTool<JobSnapshot>('app_job_status', { id: targetJobId });
    if (!snap || typeof snap.id !== 'string') return;

    if (snap.kind) state.activeJobKind = snap.kind;
    const resultPath = extractDigResultPath(snap);
    if (resultPath) state.digDeeperResultPath = resultPath;

    const nextStep = snap.stage || snap.meta?.step || snap.kind || prevStep;
    const prevMsg =
      wasRunning && nextStep === prevStep ? (state.runState?.message || '') : '';
    const st = jobSnapshotToRunState(snap, prevStep, prevMsg);
    state.runState = st;

    if (st.status !== 'running') {
      stopRunPolling();
      if (wasRunning) {
        invalidateMemoryCaches();
        await loadRoutine();
        if (isMemoryTab(state.tab)) {
          await loadMemoryAndStats({ forceStats: true });
        }
      } else {
        render();
      }
      return;
    }

    startRunPolling();

    // Whenever the active step transitions (e.g. map -> spatial), silently
    // refresh pipeline.steps in-place so completed stages turn green right away
    // without rewriting innerHTML or disturbing scroll/focus.
    if ((st.step || '') !== prevStep) {
      try {
        const routineData = await callTool<{ pipeline?: PipelineConfig }>('app_get_routine');
        if (routineData?.pipeline) {
          state.pipeline = routineData.pipeline;
        }
      } catch {
        // Keep existing pipeline snapshot if transient refresh fails.
      }
    }
    // While running: patch live banner + diagram nodes/edges in-place without
    // clobbering innerHTML, scroll position, or active form focus.
    const bannerMounted = Boolean(document.getElementById('dr-run-banner'));
    if (!wasRunning || (state.tab === 'routine' && !bannerMounted)) {
      render();
      return;
    }
    patchLiveRunDOM();
  } catch {
    stopRunPolling();
  } finally {
    state.pollInFlight = false;
  }
}

function patchLiveRunDOM(): void {
  const isRunning = state.runState?.status === 'running';
  const stepEl = document.getElementById('dr-run-banner-step');
  if (stepEl) {
    stepEl.textContent = state.runState?.step || 'routine';
  }
  const msgEl = document.getElementById('dr-run-banner-msg');
  if (msgEl) {
    msgEl.textContent = state.runState?.message || 'in progress...';
  }

  const logsEl = document.getElementById('dr-live-logs');
  if (logsEl && state.runState?.logs) {
    const nearBottom = logsEl.scrollHeight - logsEl.scrollTop - logsEl.clientHeight < 40;
    logsEl.textContent = state.runState.logs.join('\n');
    if (nearBottom) {
      logsEl.scrollTop = logsEl.scrollHeight;
    }
  }

  const stageErrEl = document.getElementById('dr-stage-error-wrap');
  const stagePillEl = document.getElementById('dr-stage-last-run-pill');
  if (state.editingStepId) {
    const activeStep = stepById(state.editingStepId);
    if (activeStep) {
      const status = renderStageLastRun(activeStep, isRunning);
      if (stageErrEl) stageErrEl.innerHTML = status.errorBanner;
      if (stagePillEl) stagePillEl.innerHTML = status.pill;
    }
  }

  document.querySelectorAll<HTMLElement>('.dr-node[data-step]').forEach((node) => {
    const stepId = node.dataset.step || '';
    const dot = node.querySelector<HTMLElement>('.dr-dot');
    if (!dot || !stepId) return;
    const cls = nodeStatusDotClass(stepById(stepId), isRunning);
    dot.className = cls ? `dr-dot ${cls}` : 'dr-dot';
  });

  const edgeStates = computeEdgeStates(isRunning);
  document.querySelectorAll<SVGPathElement>('.dr-edge[data-edge]').forEach((edge) => {
    const id = edge.dataset.edge || '';
    if (id && edgeStates[id]) {
      edge.setAttribute('class', edgeStates[id]);
    }
  });
}

async function loadMemoryAndStats(opts?: {
  silent?: boolean;
  forceStats?: boolean;
}): Promise<void> {
  if (!connected) return;
  const kind = activeMemoryKind();
  const territory = state.territoryFilter;
  if (state.cardsTerritoryKey !== territory) {
    state.cardsByKind = {};
    state.cardsTerritoryKey = territory;
  }
  const reqSeq = ++memoryLoadSeq;
  const silent = Boolean(opts?.silent);
  if (!silent) {
    state.loading = true;
    render();
  }
  try {
    const needStats = !state.statsLoaded || Boolean(opts?.forceStats);
    const [memRes, statsRes] = await Promise.all([
      callTool<{ cards?: CardSummary[] }>('app_list_memory', {
        kind,
        territory,
        limit: 100,
      }),
      needStats
        ? callTool<StatsSummary>('app_get_stats', { days: 30, harvest: false })
        : Promise.resolve(null),
    ]);
    const loadedCards = memRes?.cards || [];
    if (state.cardsTerritoryKey === territory) {
      state.cardsByKind[kind] = loadedCards;
    }
    if (needStats && statsRes) {
      state.stats = statsRes;
      state.statsLoaded = true;
    }
    if (reqSeq === memoryLoadSeq && activeMemoryKind() === kind) {
      state.cards = loadedCards;
    }
  } catch (err) {
    if (reqSeq === memoryLoadSeq) {
      showToast(`Failed to load memory: ${errorText(err)}`);
    }
  } finally {
    if (reqSeq === memoryLoadSeq) {
      state.loading = false;
      render();
    }
  }
}

async function openCard(relPath: string): Promise<void> {
  state.selectedRelPath = relPath;
  state.selectedCard = null;
  state.cardLoading = true;
  render();
  try {
    const detail = await callTool<CardDetail>('app_read_card', { rel_path: relPath });
    if (state.selectedRelPath === relPath) {
      state.selectedCard = detail;
    }
  } catch (err) {
    showToast(`Read card failed: ${errorText(err)}`);
  } finally {
    state.cardLoading = false;
    render();
  }
}

async function combineSelectedInsights(): Promise<void> {
  const insightPaths = state.selectedCardPaths.filter((p) => p.startsWith('insights/'));
  if (state.combineRunning || insightPaths.length < 2) return;
  if (!(await requireAppAIAuth('Configure App AI to combine insights.'))) {
    return;
  }
  state.combineRunning = true;
  render();
  try {
    const res = await callTool<{
      slug?: string;
      rel_path?: string;
      title?: string;
      archived_slugs?: string[];
    }>('app_combine_cards', {
      rel_paths: insightPaths,
      guidance: state.combineGuidance.trim(),
    });
    const archivedCount = res?.archived_slugs?.length ?? insightPaths.length;
    state.selectedCardPaths = [];
    state.combineGuidance = '';
    showToast(
      `Combined into "${res?.title || res?.slug || 'new insight'}" (${archivedCount} moved to Graveyard)`,
    );
    invalidateMemoryCaches();
    await loadMemoryAndStats({ forceStats: true });
    if (res?.rel_path) {
      await openCard(res.rel_path);
    }
  } catch (err) {
    showToast(`Combine failed: ${errorText(err)}`);
  } finally {
    state.combineRunning = false;
    render();
  }
}

async function generateOrReviseSkill(
  slug: string,
  feedback = '',
  previousDraft = '',
  switchToSkills = false,
): Promise<void> {
  if (!(await requireAppAIAuth('Configure App AI to draft or revise an Agent Skill.'))) {
    return;
  }
  state.skillDraftLoadingSlug = slug;
  render();
  try {
    const args: Record<string, unknown> = { slug };
    if (feedback.trim()) args.feedback = feedback.trim();
    if (previousDraft.trim()) args.previous_draft = previousDraft;
    await callTool<SkillDraft>('app_preview_skill', args);
    await loadSkillDrafts();
    state.selectedDraftSlug = slug;
    state.skillFeedback = '';
    state.skillDraftRaw = false;
    if (switchToSkills) {
      state.tab = 'skills';
    }
    showToast(feedback.trim() ? 'Skill draft revised' : 'Skill draft saved');
  } catch (err) {
    showToast(`Skill draft failed: ${errorText(err)}`);
  } finally {
    state.skillDraftLoadingSlug = '';
    render();
  }
}

async function discardSkillDraft(slug: string): Promise<void> {
  try {
    await callTool('app_discard_skill_draft', { slug });
    if (state.selectedDraftSlug === slug) {
      state.selectedDraftSlug = '';
      state.skillFeedback = '';
    }
    await loadSkillDrafts();
    showToast(`Discarded draft ${slug}`);
  } catch (err) {
    showToast(`Discard failed: ${errorText(err)}`);
  }
}

async function markDraftPromoted(slug: string): Promise<void> {
  try {
    await callTool('app_mark_skill_promoted', { slug });
    await loadSkillDrafts();
    showToast(`Recorded ${slug} under Created Skills`);
  } catch (err) {
    showToast(`Mark promoted failed: ${errorText(err)}`);
  }
}

async function saveSkillPrompt(customText: string): Promise<void> {
  state.skillPromptSaving = true;
  render();
  try {
    const trimmed = customText.trim();
    const toSave = trimmed === state.skillPromptDefault.trim() ? '' : trimmed;
    state.skillPromptCustom = toSave;
    await saveSettings(toSave);
    await loadSkillDrafts();
    showToast(toSave ? 'Custom skill prompt saved' : 'Reset skill prompt to default');
  } finally {
    state.skillPromptSaving = false;
    render();
  }
}

async function reviveCard(slug: string): Promise<void> {
  try {
    await callTool('app_revive_card', { slug });
    showToast(`Revived ${slug}`);
    state.selectedCard = null;
    state.selectedRelPath = '';
    state.confirmDeleteRel = '';
    invalidateMemoryCaches();
    await loadMemoryAndStats({ forceStats: true });
  } catch (err) {
    showToast(`Revive failed: ${errorText(err)}`);
  }
}

async function deleteCard(relPath: string): Promise<void> {
  const isGraveyard = state.graveyardMode || relPath.startsWith('graveyard/');
  try {
    await callTool('app_delete_card', { rel_path: relPath });
    if (state.selectedRelPath === relPath) {
      state.selectedRelPath = '';
      state.selectedCard = null;
      state.detailReturnStack = [];
    }
    state.confirmDeleteRel = '';
    showToast(isGraveyard ? 'Deleted forever' : 'Moved to graveyard');
    invalidateMemoryCaches();
    await loadMemoryAndStats({ forceStats: true });
  } catch (err) {
    showToast(`Delete failed: ${errorText(err)}`);
  }
}

async function deleteAllInCurrentLayer(): Promise<void> {
  const kind = activeMemoryKind();
  try {
    await callTool('app_delete_all', { kind });
    state.selectedRelPath = '';
    state.selectedCard = null;
    state.detailReturnStack = [];
    state.confirmDeleteAllKind = '';
    showToast(kind === 'graveyard' ? 'Graveyard emptied' : `Moved all ${kind} to graveyard`);
    invalidateMemoryCaches();
    await loadMemoryAndStats({ forceStats: true });
  } catch (err) {
    showToast(`Delete all failed: ${errorText(err)}`);
  }
}

// ---------------------------------------------------------------------------
// Idempotent open handler (guards ontoolinput / ontoolresult double-open race)
// ---------------------------------------------------------------------------

function applyInitialOpenArgs(args: Record<string, unknown> | undefined): void {
  const rawTab = typeof args?.tab === 'string' ? args.tab.trim().toLowerCase() : '';
  const rawView = typeof args?.view === 'string' ? args.view.trim().toLowerCase() : '';
  const territory = typeof args?.territory === 'string' ? args.territory.trim() : '';
  const card = typeof args?.card === 'string' ? args.card.trim() : '';

  let tab: ActiveTab = 'insights';
  let graveyard = false;
  let viewMode: MemoryViewMode | '' =
    rawView === 'tree' || rawView === 'garden'
      ? 'garden'
      : rawView === 'list' || rawView === 'cosmos'
        ? rawView
        : '';

  if (card) {
    if (card.startsWith('episodes/')) {
      tab = 'episodes';
    } else if (card.startsWith('atlas/')) {
      tab = 'atlas';
    } else if (card.startsWith('graveyard/')) {
      tab = 'insights';
      graveyard = true;
    } else {
      tab = 'insights';
    }
  } else if (rawTab === 'graveyard') {
    tab = 'insights';
    graveyard = true;
  } else if (
    rawTab === 'insights' ||
    rawTab === 'episodes' ||
    rawTab === 'atlas' ||
    rawTab === 'skills' ||
    rawTab === 'routine'
  ) {
    tab = rawTab;
  } else if (viewMode === 'garden' || viewMode === 'cosmos') {
    tab = 'atlas';
  } else if (rawTab === 'memory' || rawTab === 'triage' || Boolean(territory)) {
    tab = 'insights';
  }

  if (tab !== 'atlas' || graveyard) {
    viewMode = '';
  }

  const sig = `${tab}|${viewMode}|${graveyard ? 'gy' : ''}|${territory}|${card}`;

  if (state.bootstrapped && sig === state.lastOpenSignature) {
    return;
  }
  state.lastOpenSignature = sig;
  state.bootstrapped = true;

  state.tab = tab;
  state.graveyardMode = graveyard;
  if (tab === 'atlas' && viewMode) {
    state.memoryViewMode = viewMode;
  } else if (tab !== 'atlas' || graveyard) {
    disposeActiveGraph();
    state.memoryViewMode = 'list';
  }
  state.detailReturnStack = [];
  if (territory) {
    state.territoryFilter = territory;
  }
  if (card) {
    state.pendingCard = card;
  }

  render();
  if (connected) {
    void hydrateWorkspaceData();
  }
}

// ---------------------------------------------------------------------------
// ext-apps v2 wiring (register handlers BEFORE connectAndBindTheme!)
// ---------------------------------------------------------------------------

app.addEventListener('toolinput', ({ arguments: args }) => {
  applyInitialOpenArgs(args as Record<string, unknown> | undefined);
});

app.addEventListener('toolresult', (result) => {
  try {
    const payload = extractPayload<{ tab?: string; view?: string; territory?: string; card?: string }>(result);
    if (payload) {
      applyInitialOpenArgs(payload as Record<string, unknown>);
    } else if (!state.bootstrapped) {
      applyInitialOpenArgs({});
    }
  } catch {
    if (!state.bootstrapped) {
      applyInitialOpenArgs({});
    }
  }
});

// ---------------------------------------------------------------------------
// Rendering
// ---------------------------------------------------------------------------

function esc(s: unknown): string {
  return String(s ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

const SHORT_MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

function formatFreshness(iso?: string): { relative: string; shortDate: string; exact: string } | null {
  if (!iso || typeof iso !== 'string') return null;
  const trimmed = iso.trim();
  if (!trimmed) return null;
  const d = new Date(trimmed);
  if (Number.isNaN(d.getTime())) return null;

  const mon = SHORT_MONTHS[d.getMonth()];
  const day = d.getDate();
  const year = d.getFullYear();
  const shortDate = `${mon} ${day}, ${year}`;
  const exact = `${shortDate}, ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;

  const diffSec = Math.floor((Date.now() - d.getTime()) / 1000);
  let relative: string;
  if (diffSec < 60) {
    relative = 'just now';
  } else if (diffSec < 3600) {
    relative = `${Math.floor(diffSec / 60)}m ago`;
  } else if (diffSec < 86400) {
    relative = `${Math.floor(diffSec / 3600)}h ago`;
  } else if (diffSec < 30 * 86400) {
    relative = `${Math.floor(diffSec / 86400)}d ago`;
  } else {
    relative = shortDate;
  }
  return { relative, shortDate, exact };
}

function renderFreshnessBadge(iso?: string, prefix = 'Updated'): string {
  const f = formatFreshness(iso);
  if (!f) return '';
  const text =
    f.relative === f.shortDate
      ? `${prefix} ${f.shortDate}`
      : `${prefix} ${f.relative} · ${f.shortDate}`;
  return `<span class="dr-freshness" title="${esc(prefix)} ${esc(f.exact)}">${esc(text)}</span>`;
}

function cardTimestamp(card: {
  updated_at?: string;
  generated_at?: string;
  meta?: Record<string, unknown>;
}): string | undefined {
  if (card.updated_at) return card.updated_at;
  if (card.generated_at) return card.generated_at;
  const m = card.meta;
  if (m && typeof m === 'object') {
    if (typeof m.updated_at === 'string' && m.updated_at) return m.updated_at;
    if (typeof m.generated_at === 'string' && m.generated_at) return m.generated_at;
    if (typeof m.date === 'string' && m.date) return m.date;
  }
  return undefined;
}

function resolveSupportingEpisodes(card: CardDetail, summary?: CardSummary): SupportingEpisode[] {
  if (Array.isArray(card.supporting_episodes) && card.supporting_episodes.length > 0) {
    return card.supporting_episodes;
  }
  if (Array.isArray(summary?.supporting_episodes) && summary.supporting_episodes.length > 0) {
    return summary.supporting_episodes;
  }
  const meta = card.meta;
  if (!meta || typeof meta !== 'object') return [];
  const out: SupportingEpisode[] = [];
  const seen = new Set<string>();
  const addRef = (raw: unknown) => {
    if (typeof raw === 'string') {
      const clean = raw.trim();
      if (!clean.includes('episodes/')) return;
      const rel = clean.slice(clean.indexOf('episodes/')).replace(/[^a-zA-Z0-9._/-]+$/, '');
      const normalizedRel = rel.endsWith('.md') ? rel : `${rel}.md`;
      if (seen.has(normalizedRel)) return;
      seen.add(normalizedRel);
      const slug = normalizedRel.replace(/^episodes\//, '').replace(/\.md$/, '');
      out.push({ slug, rel_path: normalizedRel, title: slug, exists: true });
    } else if (raw && typeof raw === 'object') {
      const obj = raw as Record<string, unknown>;
      const epRef = String(obj.rel_path || obj.episode || obj.source || obj.path || obj.slug || '').trim();
      if (!epRef) return;
      if (!epRef.includes('episodes/') && !obj.episode && !obj.slug) return;
      const normalizedRel = epRef.startsWith('episodes/')
        ? epRef.endsWith('.md')
          ? epRef
          : `${epRef}.md`
        : `episodes/${epRef.replace(/\.md$/, '')}.md`;
      if (seen.has(normalizedRel)) return;
      seen.add(normalizedRel);
      const slug = normalizedRel.replace(/^episodes\//, '').replace(/\.md$/, '');
      out.push({
        slug,
        rel_path: normalizedRel,
        title: typeof obj.title === 'string' && obj.title.trim() ? obj.title.trim() : slug,
        date: typeof obj.date === 'string' ? obj.date : undefined,
        evidence:
          typeof obj.evidence === 'string'
            ? obj.evidence
            : typeof obj.type === 'string'
              ? obj.type
              : undefined,
        takeaway:
          typeof obj.takeaway === 'string'
            ? obj.takeaway
            : typeof obj.summary === 'string'
              ? obj.summary
              : undefined,
        exists: obj.exists !== false,
      });
    }
  };
  if (Array.isArray(meta.evidence_events)) {
    for (const item of meta.evidence_events) addRef(item);
  }
  if (Array.isArray(meta.sources)) {
    for (const item of meta.sources) addRef(item);
  }
  return out;
}

const TAB_DEFS: Array<{ id: ActiveTab; label: string; action: string }> = [
  { id: 'insights', label: 'Insights', action: 'tab-insights' },
  { id: 'episodes', label: 'Episodes', action: 'tab-episodes' },
  { id: 'atlas', label: 'Atlas', action: 'tab-atlas' },
  { id: 'skills', label: 'Skills', action: 'tab-skills' },
  { id: 'routine', label: 'Routine', action: 'tab-routine' },
];

let headerInitialized = false;
const tabButtonMap = new Map<ActiveTab, HTMLButtonElement>();
let skillsBadgeEl: HTMLSpanElement | null = null;

function switchTab(nextTab: ActiveTab): void {
  const wasSame = state.tab === nextTab;
  if (nextTab !== 'atlas' || !wasSame) {
    graphLoadSeq++;
    state.graphLoading = false;
    disposeActiveGraph();
  }
  if (isMemoryTab(nextTab)) {
    state.graveyardMode = false;
    state.selectedRelPath = '';
    state.selectedCard = null;
    state.detailReturnStack = [];
    state.selectedCardPaths = [];
    state.confirmDeleteRel = '';
    state.confirmDeleteAllKind = '';
    state.digDeeperOpen = false;
    state.digDeeperResultPath = '';
  } else if (!wasSame) {
    state.selectedRelPath = '';
    state.selectedCard = null;
    state.detailReturnStack = [];
    state.digDeeperOpen = false;
    state.digDeeperResultPath = '';
  }
  state.tab = nextTab;
  const cachedMemory =
    isMemoryTab(nextTab) &&
    !isAtlasGraphView() &&
    state.cardsTerritoryKey === state.territoryFilter
      ? state.cardsByKind[activeMemoryKind()]
      : undefined;
  if (cachedMemory) {
    state.cards = cachedMemory;
    state.loading = false;
  } else if (isMemoryTab(nextTab) && !isAtlasGraphView()) {
    state.cards = [];
  }
  render();
  if (!connected) return;
  if (isMemoryTab(nextTab)) {
    if (isAtlasGraphView()) {
      void loadMemoryGraph();
    } else {
      void loadMemoryAndStats({ silent: Boolean(cachedMemory) });
    }
    if (!state.skillDraftsLoaded) {
      void loadSkillDrafts();
    }
  } else if (nextTab === 'skills') {
    void loadSkillDrafts();
  } else {
    void loadRoutine();
  }
}

function initHeader(): void {
  if (headerInitialized) return;
  headerInitialized = true;

  headerEl.innerHTML = `
    <div class="dr-brand">
      ${dreamsLogoSVG('dr-sticker-halo-top')}
      <span class="dr-title">Dreams</span>
    </div>
    <div class="dr-tabs" role="tablist" aria-label="Dreams sections">
      ${TAB_DEFS.map(
        (t) =>
          `<button id="dr-tab-${t.id}" type="button" class="dr-tab" role="tab" data-action="${t.action}" aria-controls="dr-app-main" aria-selected="${state.tab === t.id}">${t.label}${t.id === 'skills' ? '<span id="dr-skills-badge" class="dr-tab-badge" hidden></span>' : ''}</button>`,
      ).join('')}
    </div>
    <div class="dr-header-actions">
      <button type="button" class="dr-icon-btn" data-action="refresh" aria-label="Refresh" data-kit-tooltip="Refresh">
        ${ICON_REFRESH}
      </button>
      <button type="button" class="dr-icon-btn" data-action="settings" aria-label="Settings" data-kit-tooltip="Settings" data-kit-tooltip-kbd="⌘,">
        ${ICON_SETTINGS}
      </button>
    </div>
  `;

  for (const t of TAB_DEFS) {
    const btn = headerEl.querySelector<HTMLButtonElement>(`[data-action="${t.action}"]`);
    if (btn) {
      tabButtonMap.set(t.id, btn);
      btn.addEventListener('click', () => {
        switchTab(t.id);
      });
    }
  }
  skillsBadgeEl = headerEl.querySelector<HTMLSpanElement>('#dr-skills-badge');

  headerEl.querySelector('[data-action="refresh"]')?.addEventListener('click', () => {
    if (!connected) {
      render();
      return;
    }
    invalidateMemoryCaches();
    if (state.tab === 'routine') {
      void loadRoutine();
    } else if (isMemoryTab(state.tab)) {
      if (isAtlasGraphView()) void loadMemoryGraph({ force: true });
      else void loadMemoryAndStats({ forceStats: true });
      void loadSkillDrafts();
    } else {
      void loadSkillDrafts();
    }
  });

  headerEl.querySelector('[data-action="settings"]')?.addEventListener('click', () => {
    settingsDialog.open();
  });
}

function renderHeader(): void {
  initHeader();
  const skillCount = state.skillDrafts.length + state.skillCandidates.length;
  for (const t of TAB_DEFS) {
    const btn = tabButtonMap.get(t.id);
    if (btn) {
      btn.setAttribute('aria-selected', String(state.tab === t.id));
    }
  }
  if (skillsBadgeEl) {
    skillsBadgeEl.hidden = skillCount <= 0;
    skillsBadgeEl.textContent = skillCount > 0 ? String(skillCount) : '';
  }
  appMainEl.setAttribute('aria-labelledby', `dr-tab-${state.tab}`);
}

function syncShell(): void {
  const snap = authController.getSnapshot();
  renderHeader();
  settingsDialog.setAuthStatus(snap.status, () => {
    void openConfigureAppAI();
  });
  renderMain();
}

function render(): void {
  renderHeader();
  renderMain();
}

function renderMain(): void {
  disposeActiveGraph();
  const atlasGraph = isAtlasGraphView();
  const viewKey = `${state.tab}|${state.graveyardMode ? 'gy' : ''}|${state.editingStepId}|${state.selectedRelPath}|${state.selectedDraftSlug}|${state.tab === 'atlas' ? state.memoryViewMode : 'list'}`;
  const prevCanvas = appMainEl.querySelector<HTMLElement>('.dr-canvas');
  const prevScrollTop = prevCanvas ? prevCanvas.scrollTop : 0;
  const sameView = state.lastViewKey === viewKey;
  state.lastViewKey = viewKey;

  const isRunning = state.runState?.status === 'running';

  appMainEl.innerHTML = `
    <div id="dr-standalone-banner-slot" class="dr-standalone-banner-slot" hidden></div>
    ${renderStrip(isRunning)}

    <main class="dr-canvas ${atlasGraph ? 'is-graph' : ''}">
      ${
        state.tab === 'routine'
          ? renderRoutineTab(isRunning)
          : state.tab === 'skills'
            ? renderSkillsTab()
            : renderMemoryTab()
      }
    </main>

    ${renderSelectionBar()}
  `;

  bindEvents(appMainEl);
  syncStandaloneBanner(appMainEl);
  syncScheduleBanners(appMainEl);

  if (sameView && prevScrollTop > 0) {
    const nextCanvas = appMainEl.querySelector<HTMLElement>('.dr-canvas');
    if (nextCanvas) {
      nextCanvas.scrollTop = prevScrollTop;
    }
  }
}

function renderStrip(isRunning: boolean): string {
  if (state.tab === 'routine') {
    if (!isRunning) {
      return '';
    }
    return `
      <div class="dr-strip">
        <div id="dr-run-banner" class="dr-run-banner">
          <span>Running <strong id="dr-run-banner-step">${esc(state.runState?.step || 'routine')}</strong>: <span id="dr-run-banner-msg">${esc(state.runState?.message || 'in progress...')}</span></span>
          <button type="button" class="dr-btn dr-btn-danger" data-action="cancel-run">Cancel</button>
        </div>
      </div>
    `;
  }

  if (state.tab === 'skills') {
    return '';
  }

  if (state.selectedRelPath) {
    return '';
  }

  const kind = activeMemoryKind();
  const isGraveyard = state.graveyardMode;
  const confirmingAll = state.confirmDeleteAllKind === kind;
  const deleteAllLabel = isGraveyard
    ? confirmingAll
      ? 'Confirm empty?'
      : 'Empty graveyard'
    : confirmingAll
      ? 'Confirm move all?'
      : 'Move all to graveyard';

  const isAtlasTab = state.tab === 'atlas';
  const viewSwitcher = isAtlasTab
    ? `
    <div class="dr-tabs" role="group" aria-label="Atlas view mode">
      <button type="button" class="dr-tab" data-action="view-mode" data-mode="list" aria-pressed="${!isGraveyard && state.memoryViewMode === 'list'}">List</button>
      <button type="button" class="dr-tab" data-action="view-mode" data-mode="garden" aria-pressed="${!isGraveyard && state.memoryViewMode === 'garden'}">Tree</button>
      <button type="button" class="dr-tab" data-action="view-mode" data-mode="cosmos" aria-pressed="${!isGraveyard && state.memoryViewMode === 'cosmos'}">Cosmos</button>
    </div>
  `
    : '';

  if (isAtlasGraphView()) {
    return `
      <div class="dr-strip">
        ${viewSwitcher}
        <span class="dr-card-desc">Click any element to open its card.</span>
      </div>
    `;
  }

  return `
    <div class="dr-strip">
      <div class="dr-filter-group">
        ${viewSwitcher}
        <button type="button" class="dr-chip" data-action="toggle-graveyard" aria-pressed="${isGraveyard}">${ICON_GRAVEYARD} Graveyard</button>
      </div>
      <div class="dr-filter-group">
        <input class="dr-search" type="search" id="dr-memory-search" aria-label="Filter cards" placeholder="Filter cards..." value="${esc(state.memoryFilter)}" />
        ${
          state.cards.length > 0
            ? `<button type="button" class="dr-btn ${confirmingAll ? 'dr-btn-danger' : ''}" data-action="delete-all">${esc(deleteAllLabel)}</button>`
            : ''
        }
      </div>
    </div>
  `;
}

function renderOnboardingBanner(isRunning: boolean): string {
  const cfg = state.appConfig;
  if (!cfg) return '';
  if (!isAuthGreen()) return '';
  if (hasManifest(cfg)) return '';

  return `
    <section class="dr-card dr-onboarding">
      <div class="dr-card-head">
        <div>
          <h3 class="dr-card-title">Initialize your memory bundle</h3>
          <p class="dr-card-desc">Run an initial nap to map recent sessions and build your first project atlas.</p>
        </div>
        <button type="button" class="dr-btn dr-btn-primary" data-action="run-nap" ${isRunning ? 'disabled' : ''}>Run initial nap</button>
      </div>
    </section>
  `;
}

function resolveLastRunSummary(cfg: AppConfigInfo | null): {
  at?: string;
  status?: string;
} {
  if (cfg?.last_run_at) {
    return {
      at: cfg.last_run_at,
      status: cfg.last_run_status,
    };
  }
  const steps = state.pipeline?.steps || [];
  let latestAt = '';
  let latestStatus = '';
  let latestMs = 0;
  for (const s of steps) {
    if (s.last_run?.at) {
      const t = Date.parse(s.last_run.at);
      if (!Number.isNaN(t) && t >= latestMs) {
        latestMs = t;
        latestAt = s.last_run.at;
        latestStatus = s.last_run.status || '';
      }
    }
  }
  return latestAt ? { at: latestAt, status: latestStatus } : {};
}

function syncStandaloneBanner(root: HTMLElement): void {
  const slot = root.querySelector<HTMLElement>('#dr-standalone-banner-slot');
  if (!slot) {
    standaloneBanner.hide();
    return;
  }
  slot.appendChild(standaloneBanner.element);
  if (!isHosted) {
    standaloneBanner.show({
      tone: 'info',
      dismissible: false,
      message:
        'Standalone preview: open Dreams inside Antigravity to load your memory cards, routine, and skills.',
    });
  } else {
    standaloneBanner.hide();
  }
  slot.hidden = !standaloneBanner.isVisible();
}

function syncScheduleBanners(root: HTMLElement): void {
  const slot = root.querySelector<HTMLElement>('#dr-sched-banners-slot');
  if (!slot) {
    schedHealthBanner.hide();
    return;
  }
  slot.appendChild(schedHealthBanner.element);

  const cfg = state.appConfig;
  const scheduled = isScheduleEnabled(cfg);
  const unhealthy =
    scheduled && (cfg?.schedule_healthy === false || cfg?.schedule_needs_repair === true);

  if (unhealthy) {
    const detail =
      cfg?.schedule_health_detail ||
      (typeof cfg?.schedule_exit_code === 'number' && cfg.schedule_exit_code !== 0
        ? `Nightly scheduler exited with code ${cfg.schedule_exit_code}.`
        : 'Nightly scheduler health check failed.');
    const exitTag =
      typeof cfg?.schedule_exit_code === 'number' && cfg.schedule_exit_code !== 0
        ? ` (Exit ${cfg.schedule_exit_code})`
        : '';
    schedHealthBanner.show({
      tone: 'danger',
      dismissible: false,
      message: `Nightly scheduler needs repair${exitTag}: ${detail}`,
      actions: [
        {
          label: state.scheduleBusy ? 'Repairing...' : 'Repair schedule',
          variant: 'primary',
          onClick: () => {
            if (!state.scheduleBusy) {
              void repairNightlySchedule();
            }
          },
        },
      ],
    });
  } else {
    schedHealthBanner.hide();
  }

  slot.hidden = !schedHealthBanner.isVisible();
}

function renderNightlyScheduleBar(isRunning: boolean): string {
  const cfg = state.appConfig;
  const scheduled = isScheduleEnabled(cfg);
  const unhealthy =
    scheduled && (cfg?.schedule_healthy === false || cfg?.schedule_needs_repair === true);
  const statusPill = unhealthy
    ? `<span class="dr-pill dr-pill-err">Schedule error</span>`
    : scheduled
      ? `<span class="dr-pill dr-pill-ok" title="Scheduler healthy">Scheduled</span>`
      : `<span class="dr-pill">Off</span>`;
  const timeVal = `${pad2(state.scheduleHour)}:${pad2(state.scheduleMinute)}`;

  const lastRun = resolveLastRunSummary(cfg);
  const lastRunFresh = formatFreshness(lastRun.at);
  const lastRunStatusLower = (lastRun.status || '').toLowerCase();
  const lastRunDotClass =
    lastRunStatusLower === 'ok' ||
    lastRunStatusLower === 'completed' ||
    lastRunStatusLower === 'succeeded'
      ? 'ok'
      : lastRunStatusLower === 'error' || lastRunStatusLower === 'failed'
        ? 'error'
        : '';
  const lastRunText = lastRunFresh
    ? lastRunFresh.relative === lastRunFresh.shortDate
      ? `Last run ${lastRunFresh.exact}`
      : `Last run ${lastRunFresh.relative} · ${lastRunFresh.exact}`
    : 'No runs yet';

  return `
    <div class="dr-sched-wrap">
      <div class="dr-sched-bar">
        <div class="dr-sched-left">
          <label class="dr-switch" aria-label="Enable nightly schedule">
            <input type="checkbox" data-action="toggle-schedule" ${scheduled ? 'checked' : ''} ${state.scheduleBusy ? 'disabled' : ''} />
            <span class="dr-slider"></span>
          </label>
          <span class="dr-sched-label">Nightly</span>
          <input
            type="time"
            class="dr-time-input"
            data-action="set-schedule-time"
            aria-label="Nightly schedule time"
            value="${timeVal}"
            ${state.scheduleBusy ? 'disabled' : ''}
          />
          ${scheduled ? `<button type="button" class="dr-btn" data-action="apply-schedule-time" ${state.scheduleBusy ? 'disabled' : ''}>Save time</button>` : ''}
          ${statusPill}
        </div>
        <div class="dr-sched-right">
          <span class="dr-last-run-badge" ${lastRunFresh ? `title="Last run ${esc(lastRunFresh.exact)}"` : ''}>
            <span class="dr-dot ${lastRunDotClass}"></span>
            <span>${esc(lastRunText)}</span>
          </span>
          <button type="button" class="dr-btn dr-btn-primary" data-action="run-all" ${isRunning ? 'disabled' : ''}>Run routine</button>
        </div>
      </div>
      <div id="dr-sched-banners-slot" class="dr-sched-banners-slot"></div>
    </div>
  `;
}

function stepById(id: string): StepConfig | undefined {
  return state.pipeline?.steps.find((s) => s.id === id);
}

function isStepRunning(stepId: string, isRunning: boolean): boolean {
  if (!isRunning) return false;
  const cur = state.runState?.step || '';
  if (cur === stepId) return true;
  if ((cur === 'all' || cur === 'nap') && stepId === 'map') return true;
  return false;
}

function nodeStatusDotClass(step: StepConfig | undefined, isRunning: boolean): string {
  if (!step) return '';
  if (isStepRunning(step.id, isRunning)) return 'running';
  if (!step.last_run || !step.last_run.status) return '';
  if (step.last_run.status === 'ok') return 'ok';
  if (step.last_run.status === 'error') return 'error';
  return '';
}

function daysBadgeText(step: StepConfig | undefined): string {
  if (!step || !step.enabled) return 'Off';
  const n = (step.days || []).length;
  if (n === 0 || n === 7) return 'Daily';
  return `${n}d/wk`;
}

function edgeClass(enabled: boolean, running: boolean): string {
  if (running) return 'dr-edge running';
  if (!enabled) return 'dr-edge off';
  return 'dr-edge active';
}

function computeEdgeStates(isRunning: boolean): Record<string, string> {
  const mapOn = Boolean(stepById('map')?.enabled);
  const spOn = Boolean(stepById('spatial')?.enabled);
  const asOn = Boolean(stepById('associative')?.enabled);
  const gateOn = Boolean(stepById('research_gate')?.enabled);
  const searchOn = Boolean(stepById('research_search')?.enabled);
  const deepOn = Boolean(stepById('research_deep')?.enabled);
  const consOn = Boolean(stepById('consolidate')?.enabled);

  const mapRun = isStepRunning('map', isRunning);
  const spRun = isStepRunning('spatial', isRunning);
  const asRun = isStepRunning('associative', isRunning);
  const gateRun = isStepRunning('research_gate', isRunning);
  const searchRun = isStepRunning('research_search', isRunning);
  const deepRun = isStepRunning('research_deep', isRunning);
  const consRun = isStepRunning('consolidate', isRunning);

  // Only animate edges leading INTO the currently running stage.
  return {
    'sessions-map': edgeClass(mapOn, mapRun),
    'map-spatial': edgeClass(mapOn && spOn, spRun),
    'map-associative': edgeClass(mapOn && asOn, asRun),
    'spatial-gate': edgeClass(spOn && gateOn, gateRun),
    'associative-gate': edgeClass(asOn && gateOn, gateRun),
    'gate-search': edgeClass(gateOn && searchOn, searchRun),
    'gate-deep': edgeClass(gateOn && deepOn, deepRun),
    'search-consolidate': edgeClass(searchOn && consOn, consRun),
    'deep-consolidate': edgeClass(deepOn && consOn, consRun),
  };
}

function renderFlowNode(stepId: string, isRunning: boolean, extraClass = ''): string {
  const step = stepById(stepId);
  const info = STEP_META[stepId] || { shortTitle: stepId, layer: '', title: stepId, desc: '', group: '' };
  const enabled = Boolean(step?.enabled);
  const dotCls = nodeStatusDotClass(step, isRunning);
  const daysText = daysBadgeText(step);

  const metaBits: string[] = [];
  if (step?.workers && step.workers > 1 && info.showWorkers) {
    metaBits.push(`${step.workers}w`);
  }
  if (info.showCap && typeof step?.cap === 'number') {
    metaBits.push(`cap ${step.cap}`);
  }
  if (step?.prompt && step.prompt.trim()) {
    metaBits.push('custom');
  }
  const extraChip = metaBits.length > 0 ? `<span class="dr-days-mini">${esc(metaBits.join(' · '))}</span>` : '';

  const isActive = state.editingStepId === stepId;

  return `
    <button
      type="button"
      class="dr-node ${extraClass} ${enabled ? '' : 'off'} ${isActive ? 'is-active' : ''}"
      data-action="open-stage"
      data-step="${esc(stepId)}"
    >
      <div class="dr-node-top">
        <span class="dr-node-name">
          <span class="dr-dot ${dotCls}"></span>
          <span>${esc(info.shortTitle)}</span>
        </span>
        <span class="dr-days-mini">${esc(daysText)}</span>
      </div>
      <div class="dr-node-meta">
        <span class="dr-layer-chip">${esc(info.layer)}</span>
        ${extraChip}
      </div>
    </button>
  `;
}

function renderDoubleDiamondDiagram(isRunning: boolean): string {
  const edges = computeEdgeStates(isRunning);

  return `
    <div class="dr-flow">
      <!-- Diamond 1: Memory -->
      <section class="dr-diamond-frame d1" aria-label="Diamond 1 Memory">
        <div class="dr-diamond-head">
          <span class="dr-diamond-tag">Diamond 1 · Memory</span>
          <span class="dr-input-chip">Root Sessions</span>
        </div>

        <svg class="dr-connector" viewBox="0 0 200 24" preserveAspectRatio="none" aria-hidden="true">
          <path data-edge="sessions-map" class="${edges['sessions-map']}" d="M 100 0 L 100 22" />
        </svg>

        ${renderFlowNode('map', isRunning, 'narrow')}

        <svg class="dr-connector tall" viewBox="0 0 200 30" preserveAspectRatio="none" aria-hidden="true">
          <path data-edge="map-spatial" class="${edges['map-spatial']}" d="M 100 0 C 100 15, 50 13, 50 30" />
          <path data-edge="map-associative" class="${edges['map-associative']}" d="M 100 0 C 100 15, 150 13, 150 30" />
        </svg>

        <div class="dr-node-grid-2">
          ${renderFlowNode('spatial', isRunning)}
          ${renderFlowNode('associative', isRunning)}
        </div>

        <svg class="dr-connector tall" viewBox="0 0 200 30" preserveAspectRatio="none" aria-hidden="true">
          <path data-edge="spatial-gate" class="${edges['spatial-gate']}" d="M 50 0 C 50 16, 100 14, 100 30" />
          <path data-edge="associative-gate" class="${edges['associative-gate']}" d="M 150 0 C 150 16, 100 14, 100 30" />
        </svg>

        ${renderFlowNode('research_gate', isRunning, 'narrow')}
      </section>

      <!-- Bridge Diamond 1 -> Diamond 2 -->
      <svg class="dr-connector tall" viewBox="0 0 200 30" preserveAspectRatio="none" aria-hidden="true">
        <path data-edge="gate-search" class="${edges['gate-search']}" d="M 100 0 C 100 15, 50 13, 50 30" />
        <path data-edge="gate-deep" class="${edges['gate-deep']}" d="M 100 0 C 100 15, 150 13, 150 30" />
      </svg>

      <!-- Diamond 2: Research -->
      <section class="dr-diamond-frame d2" aria-label="Diamond 2 Research">
        <div class="dr-diamond-head">
          <span class="dr-diamond-tag">Diamond 2 · Research</span>
          <span class="dr-days-mini">Outward Discovery</span>
        </div>

        <div class="dr-node-grid-2">
          ${renderFlowNode('research_search', isRunning)}
          ${renderFlowNode('research_deep', isRunning)}
        </div>

        <svg class="dr-connector tall" viewBox="0 0 200 30" preserveAspectRatio="none" aria-hidden="true">
          <path data-edge="search-consolidate" class="${edges['search-consolidate']}" d="M 50 0 C 50 16, 100 14, 100 30" />
          <path data-edge="deep-consolidate" class="${edges['deep-consolidate']}" d="M 150 0 C 150 16, 100 14, 100 30" />
        </svg>

        ${renderFlowNode('consolidate', isRunning, 'narrow')}
      </section>
    </div>
  `;
}

function renderStageEditorPage(isRunning: boolean): string {
  const step = stepById(state.editingStepId);
  if (!step) {
    state.editingStepId = '';
    return renderRoutineTab(isRunning);
  }
  const info = STEP_META[step.id] || {
    group: 'Stage',
    title: step.id,
    shortTitle: step.id,
    layer: '',
    desc: '',
  };
  const lastRunStatus = renderStageLastRun(step, isRunning);
  const daysHtml = WEEKDAYS.map((d) => {
    const active = (step.days || []).includes(d.key);
    return `<button class="dr-day-pill" data-action="toggle-day" data-step="${esc(step.id)}" data-day="${d.key}" aria-pressed="${active}" title="${d.key}">${d.label}</button>`;
  }).join('');

  const defaultPrompt = state.defaultPrompts[step.id] || '';
  const hasCustomPrompt = Boolean((step.prompt || '').trim());

  const capDefault = info.capDefault ?? 2;

  return `
    <div class="dr-stage-backbar">
      <button class="dr-btn" data-action="back-to-routine">← Back to Routine</button>
      <span class="dr-days-mini">${esc(info.group)}</span>
    </div>

    <section class="dr-card">
      <div class="dr-card-head">
        <div>
          <div class="dr-filter-group" style="margin-bottom:2px;">
            <h3 class="dr-card-title">${esc(info.title)}</h3>
            <span class="dr-layer-chip">${esc(info.layer)}</span>
          </div>
          <p class="dr-card-desc">${esc(info.desc)}</p>
        </div>
        <label class="dr-switch" aria-label="Enable ${esc(info.title)}">
          <input type="checkbox" data-action="toggle-step" data-step="${esc(step.id)}" ${step.enabled ? 'checked' : ''} />
          <span class="dr-slider"></span>
        </label>
      </div>

      <div class="dr-field">
        <span class="dr-field-label">Active Days</span>
        <div class="dr-days">${daysHtml}</div>
      </div>

      ${
        info.showModel || info.showThinking || info.showWorkers || info.showCap
          ? `<div class="dr-field-row">
              ${
                info.showModel
                  ? `<div class="dr-field">
                      <label class="dr-field-label" for="dr-stage-model">${info.isAgent ? 'Deep Research Agent' : 'Model'}</label>
                      <input
                        id="dr-stage-model"
                        class="dr-input"
                        type="text"
                        ${info.isAgent ? '' : 'list="dr-model-list"'}
                        data-action="set-model"
                        data-step="${esc(step.id)}"
                        value="${esc(step.model || '')}"
                        placeholder="${info.isAgent ? 'deep-research-preview-04-2026' : 'Default (gemini-4-neon)'}"
                      />
                    </div>`
                  : ''
              }
              ${
                info.showThinking
                  ? `<div class="dr-field">
                      <label class="dr-field-label" for="dr-stage-thinking">Thinking Level</label>
                      <select id="dr-stage-thinking" class="dr-input" data-action="set-thinking" data-step="${esc(step.id)}">
                        ${THINKING_LEVELS.map(
                          (tl) => `<option value="${tl.value}" ${(step.thinking_level || '') === tl.value ? 'selected' : ''}>${tl.label}</option>`,
                        ).join('')}
                      </select>
                    </div>`
                  : ''
              }
              ${
                info.showWorkers
                  ? `<div class="dr-field">
                      <label class="dr-field-label" for="dr-stage-workers">Parallelism (Workers)</label>
                      <input
                        id="dr-stage-workers"
                        class="dr-input"
                        type="number"
                        min="1"
                        max="16"
                        step="1"
                        data-action="set-workers"
                        data-step="${esc(step.id)}"
                        value="${step.workers || 4}"
                      />
                    </div>`
                  : ''
              }
              ${
                info.showCap
                  ? `<div class="dr-field">
                      <label class="dr-field-label" for="dr-stage-cap">${esc(info.capLabel || 'Cap')}</label>
                      <input
                        id="dr-stage-cap"
                        class="dr-input"
                        type="number"
                        min="0"
                        max="20"
                        step="1"
                        data-action="set-cap"
                        data-step="${esc(step.id)}"
                        value="${step.cap ?? capDefault}"
                      />
                    </div>`
                  : ''
              }
            </div>`
          : ''
      }

      ${
        info.hasPrompt
          ? `<div class="dr-field">
              <div class="dr-item-top">
                <label class="dr-field-label" for="dr-stage-prompt">Stage Prompt</label>
                <span class="dr-pill ${hasCustomPrompt ? 'dr-pill-warn' : ''}">${hasCustomPrompt ? 'Custom' : 'Default'}</span>
              </div>
              <textarea id="dr-stage-prompt" rows="16" class="dr-textarea dr-stage-prompt-area">${esc(state.stagePromptDraft || step.prompt || defaultPrompt)}</textarea>
              <div class="dr-card-foot" style="border-top:none;padding-top:4px;">
                <button class="dr-btn" data-action="reset-stage-prompt" data-step="${esc(step.id)}">Reset prompt to default</button>
                <button class="dr-btn dr-btn-primary" data-action="save-stage-prompt" data-step="${esc(step.id)}">Save step</button>
              </div>
            </div>`
          : ''
      }

      <div id="dr-stage-error-wrap">${lastRunStatus.errorBanner}</div>

      <div class="dr-card-foot">
        <div id="dr-stage-last-run-pill">${lastRunStatus.pill}</div>
        <div class="dr-filter-group">
          ${isRunning ? `<button class="dr-btn dr-btn-danger" data-action="cancel-run">Cancel run</button>` : ''}
          <button class="dr-btn dr-btn-primary" data-action="run-step" data-step="${esc(step.id)}" ${isRunning ? 'disabled' : ''}>Run this step</button>
        </div>
      </div>

      ${renderLiveLogsSection(isRunning)}
    </section>
  `;
}

function renderLiveLogsSection(isRunning: boolean): string {
  const logs = state.runState?.logs || [];
  if (!isRunning && logs.length === 0) return '';
  return `
    <div class="dr-logs-box">
      <div class="dr-item-top">
        <span class="dr-field-label">Live Logs</span>
        ${isRunning ? `<span class="dr-pill dr-pill-ok">Running</span>` : `<span class="dr-pill">${esc(state.runState?.status || 'idle')}</span>`}
      </div>
      <pre id="dr-live-logs" class="dr-logs-pre">${esc(logs.join('\n') || 'Waiting for output...')}</pre>
    </div>
  `;
}

function renderRoutineTab(isRunning: boolean): string {
  if (state.pipeline && state.editingStepId && stepById(state.editingStepId)) {
    return renderStageEditorPage(isRunning);
  }
  const showLogs = isRunning || Boolean(state.runState?.logs && state.runState.logs.length > 0);
  const pipelineHtml = state.pipeline
    ? renderDoubleDiamondDiagram(isRunning)
    : connected
      ? `<div class="dr-empty">Loading routine schedule...</div>`
      : renderDoubleDiamondDiagram(isRunning);

  return `
    ${renderOnboardingBanner(isRunning)}
    ${renderNightlyScheduleBar(isRunning)}
    ${pipelineHtml}
    ${showLogs ? `<section class="dr-card">${renderLiveLogsSection(isRunning)}</section>` : ''}
  `;
}

function formatDuration(ms?: number): string {
  if (!ms || ms <= 0) return '';
  if (ms < 1000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`;
  const totalSec = Math.floor(ms / 1000);
  const hours = Math.floor(totalSec / 3600);
  const mins = Math.floor((totalSec % 3600) / 60);
  const secs = totalSec % 60;
  if (hours > 0) return `${hours}h ${mins}m`;
  return `${mins}m ${secs}s`;
}

function renderStageLastRun(
  step: StepConfig,
  isRunning: boolean,
): { errorBanner: string; pill: string } {
  if (isStepRunning(step.id, isRunning)) {
    return {
      errorBanner: '',
      pill: `<span class="dr-pill dr-pill-ok">Running now</span>`,
    };
  }
  const lr = step.last_run;
  if (!lr || !lr.status) {
    return {
      errorBanner: '',
      pill: isRunning
        ? `<span class="dr-pill">Pending</span>`
        : `<span class="dr-pill">Never run</span>`,
    };
  }
  const durText = formatDuration(lr.duration_ms);
  if (lr.status === 'error' || lr.error) {
    const summary = lr.error || lr.summary || 'Run failed';
    return {
      errorBanner: `
        <div class="dr-stage-error-card" role="alert" title="${esc(lr.at || '')}">
          <div class="dr-stage-error-head">
            <strong>Last run failed</strong>
            ${durText ? `<span class="dr-stage-error-dur">${esc(durText)}</span>` : ''}
          </div>
          <div class="dr-stage-error-body">${esc(summary)}</div>
        </div>
      `,
      pill: `<span class="dr-pill dr-pill-err" title="${esc(lr.at || '')}">Failed${durText ? ` · ${esc(durText)}` : ''}</span>`,
    };
  }
  const summary = lr.summary || lr.status;
  return {
    errorBanner: '',
    pill: `<span class="dr-pill dr-pill-ok" title="${esc(lr.at || '')}">${esc(summary)}${durText ? ` · ${esc(durText)}` : ''}</span>`,
  };
}

function renderMemoryTab(): string {
  if (state.selectedRelPath) {
    return renderCardDetailScreen();
  }

  if (isAtlasGraphView()) {
    if (state.graphLoading || !state.memoryGraph) {
      const label = state.memoryViewMode === 'garden' ? 'tree' : 'cosmos';
      return `<div class="dr-empty">${connected ? `Loading ${label} view...` : `Open Dreams inside an MCP host to view the memory ${label}.`}</div>`;
    }
    const isTree = state.memoryViewMode === 'garden';
    const svgHtml = isTree
      ? renderGardenGraph(state.memoryGraph)
      : renderCosmosGraph(state.memoryGraph);
    return `<div id="dr-graph-host" class="dr-graph-host ${isTree ? 'is-tree' : 'is-cosmos'}">${svgHtml}</div>`;
  }

  const kind = activeMemoryKind();
  const statsHtml = renderStatsBar();
  const q = state.memoryFilter.trim().toLowerCase();
  const filtered = state.cards.filter((c) => {
    if (!q) return true;
    return (
      c.title.toLowerCase().includes(q) ||
      c.slug.toLowerCase().includes(q) ||
      (c.description || '').toLowerCase().includes(q) ||
      (c.territories || []).some((t) => t.toLowerCase().includes(q))
    );
  });

  const emptyMessage = !connected
    ? `No ${esc(kind)} cards loaded yet.`
    : `No ${esc(kind)} cards found.`;

  const listHtml = state.loading
    ? `<div class="dr-empty">Loading cards...</div>`
    : filtered.length === 0
      ? `<div class="dr-empty">${emptyMessage}</div>`
      : `<div class="dr-list">
          ${filtered
            .map((c) => {
              const isInsight = c.kind === 'insights' || c.rel_path.startsWith('insights/');
              const origin = (c.origin || '').toLowerCase();
              const originLabel =
                origin === 'external'
                  ? 'External'
                  : origin === 'merged'
                    ? 'Merged'
                    : origin === 'internal'
                      ? 'Internal'
                      : '';
              const originPill =
                isInsight && originLabel
                  ? `<span class="dr-pill ${origin === 'external' ? 'dr-pill-insight' : ''}">${originLabel}${c.proof_tier ? ` · ${esc(c.proof_tier)}` : ''}</span>`
                  : '';
              const epCount = c.episode_count ?? c.supporting_episodes?.length ?? 0;
              const episodesPill =
                isInsight && epCount > 0
                  ? `<span class="dr-pill">${epCount} ${epCount === 1 ? 'episode' : 'episodes'}</span>`
                  : '';
              const scorePill =
                typeof c.score === 'number' && c.score > 0
                  ? `<span class="dr-pill ${c.promotion_eligible ? 'dr-pill-ok' : ''}">${c.score} pts</span>`
                  : '';
              const promoPill = c.promotion_eligible
                ? `<span class="dr-pill dr-pill-warn">Promotion ready</span>`
                : '';
              const isGraveyardCard = state.graveyardMode || c.rel_path.startsWith('graveyard/');
              const reviveBtn = isGraveyardCard
                ? `<button type="button" class="dr-btn" data-action="revive" data-slug="${esc(c.slug)}">Revive</button>`
                : '';
              const confirmingDel = state.confirmDeleteRel === c.rel_path;
              const deleteBtn = isGraveyardCard
                ? `<button type="button" class="dr-btn ${confirmingDel ? 'dr-btn-danger' : ''}" data-action="delete-card" data-rel="${esc(c.rel_path)}">${confirmingDel ? 'Confirm delete?' : 'Delete forever'}</button>`
                : `<button type="button" class="dr-btn" data-action="delete-card" data-rel="${esc(c.rel_path)}">Delete</button>`;
              const isSelected = state.selectedCardPaths.includes(c.rel_path);
              const isOpen = state.selectedRelPath === c.rel_path;
              const showCheckbox = isInsight && !state.graveyardMode;
              const checkboxHtml = showCheckbox
                ? `<input type="checkbox" class="dr-card-check" data-action="toggle-select-card" data-rel="${esc(c.rel_path)}" ${isSelected ? 'checked' : ''} aria-label="Select ${esc(c.title || c.slug)}" style="margin-right:6px;accent-color:var(--dr-accent);cursor:pointer;flex-shrink:0;" />`
                : '';
              const freshnessHtml = renderFreshnessBadge(cardTimestamp(c));
              return `
                <div class="dr-list-item ${isSelected ? 'is-selected' : ''} ${isOpen ? 'selected' : ''}" data-action="select-card" data-rel="${esc(c.rel_path)}" role="button" tabindex="0">
                  <div class="dr-item-top">
                    <div class="dr-filter-group" style="gap:4px;align-items:flex-start;">
                      ${checkboxHtml}
                      <strong>${esc(c.title || c.slug)}</strong>
                    </div>
                    <div class="dr-filter-group">
                      ${originPill}
                      ${episodesPill}
                      ${scorePill}
                      ${promoPill}
                      ${reviveBtn}
                      ${deleteBtn}
                    </div>
                  </div>
                  ${c.description ? `<div class="dr-card-desc">${esc(c.description)}</div>` : ''}
                  ${
                    (c.territories && c.territories.length > 0) || freshnessHtml
                      ? `<div class="dr-item-foot">
                          <div class="dr-item-meta">
                            ${(c.territories || []).map((t) => `<span class="dr-pill">${esc(t)}</span>`).join('')}
                          </div>
                          ${freshnessHtml}
                        </div>`
                      : ''
                  }
                </div>
              `;
            })
            .join('')}
        </div>`;

  return `
    ${statsHtml}
    ${listHtml}
  `;
}

function computePullRatePercent(s: StatsSummary): number {
  const impTotal = s.impressions?.total ?? 0;
  if (typeof s.impressions?.session_pull_rate_pct === 'number' && Number.isFinite(s.impressions.session_pull_rate_pct)) {
    return Math.min(100, Math.max(0, Math.round(s.impressions.session_pull_rate_pct)));
  }
  const engaged = s.impressions?.engaged_sessions ?? 0;
  if (impTotal <= 0) return 0;
  return Math.min(100, Math.max(0, Math.round((engaged / impTotal) * 100)));
}

function cleanCardName(raw: string): string {
  if (!raw) return 'None yet';
  return raw
    .replace(/^(?:atlas|insights|graveyard|episodes)\//, '')
    .replace(/\.md$/i, '');
}

function renderStatTile(
  label: string,
  value: string,
  helpText: string,
  valueTitle = '',
  compactValue = false,
): string {
  return `
    <div class="dr-stat-tile">
      <div class="dr-stat-head">
        <span class="dr-stat-label">${esc(label)}</span>
        <button type="button" class="dr-help-badge" aria-label="About ${esc(label)}" data-kit-tooltip="${esc(helpText)}">?</button>
      </div>
      <div class="dr-stat-val" ${valueTitle ? `title="${esc(valueTitle)}"` : ''} ${compactValue ? 'style="font-size:12.5px;font-weight:650;"' : ''}>${esc(value)}</div>
    </div>
  `;
}

function renderStatsBar(): string {
  const s = state.stats;
  if (!s) return '';
  const pullRate = `${computePullRatePercent(s)}%`;
  const rawTop = s.top_cards?.[0]?.card || s.cards?.[0]?.card || '';
  const topLabel = cleanCardName(rawTop);
  const unpulled = s.unpulled_cards?.length ?? 0;
  const zeroHits = s.recall?.zero_hit_queries?.length ?? 0;

  return `
    <div class="dr-stats-bar">
      ${renderStatTile(
        'Memory Used (30d)',
        pullRate,
        'Share of sessions where an agent opened at least one suggested memory card. Higher means your triggers match real tasks.',
      )}
      ${renderStatTile(
        'Sessions / Reads',
        `${s.impressions?.total ?? 0} / ${s.reads?.total ?? 0}`,
        'Sessions that received memory suggestions vs. unique active memory card pulls (atlas and insights) over the last 30 days.',
      )}
      ${renderStatTile(
        'Most Opened',
        topLabel,
        'The memory card agents opened most often over the last 30 days.',
        rawTop,
        true,
      )}
      ${renderStatTile(
        'Ignored / Missed',
        `${unpulled} / ${zeroHits}`,
        'Cards offered repeatedly but never opened (left), and recall searches that returned zero matches (right).',
      )}
    </div>
  `;
}

function renderCardDetailScreen(): string {
  const summary =
    state.cards.find((c) => c.rel_path === state.selectedRelPath) ||
    state.skillCandidates.find(
      (c) => (c.rel_path || `insights/${c.slug}.md`) === state.selectedRelPath,
    );
  const returnEntry =
    state.detailReturnStack.length > 0
      ? state.detailReturnStack[state.detailReturnStack.length - 1]
      : null;
  const backLabel = returnEntry
    ? returnEntry.relPath.startsWith('insights/')
      ? '← Back to Insight'
      : `← Back to ${returnEntry.title}`
    : state.graveyardMode
      ? '← Back to Graveyard'
      : state.tab === 'skills'
        ? '← Back to Skills'
        : state.tab === 'episodes'
          ? '← Back to Episodes'
          : state.tab === 'atlas'
            ? '← Back to Atlas'
            : '← Back to Insights';
  const backBar = `
    <div class="dr-stage-backbar">
      <button type="button" class="dr-btn" data-action="close-detail" ${returnEntry ? `title="Back to ${esc(returnEntry.title)}"` : ''}>${esc(backLabel)}</button>
      <span class="dr-days-mini"><code>${esc(state.selectedRelPath)}</code></span>
    </div>
  `;

  if (state.cardLoading || !state.selectedCard || state.selectedCard.rel_path !== state.selectedRelPath) {
    return `${backBar}<section class="dr-card"><div class="dr-empty">Loading card...</div></section>`;
  }

  const card = state.selectedCard;
  const slug = summary?.slug || card.slug || '';
  const isInsight = summary?.kind === 'insights' || card.rel_path.startsWith('insights/');
  const isDiscovery =
    isInsight &&
    (summary?.origin || String(card.meta?.origin || '')).toLowerCase() === 'external';
  const isGraveyardCard = state.graveyardMode || card.rel_path.startsWith('graveyard/');
  const isSkillCandidate = state.skillCandidates.some((c) => c.slug === slug);
  const showSkillCta = isInsight && Boolean(summary?.promotion_eligible || isSkillCandidate);
  const existingDraft = state.skillDrafts.find((d) => d.slug === slug);
  const drafting = state.skillDraftLoadingSlug === slug;
  const confirmingDel = state.confirmDeleteRel === card.rel_path;

  const reviveBtn =
    isGraveyardCard && slug
      ? `<button type="button" class="dr-btn" data-action="revive" data-slug="${esc(slug)}">Revive</button>`
      : '';
  const deleteBtn = isGraveyardCard
    ? `<button type="button" class="dr-btn ${confirmingDel ? 'dr-btn-danger' : ''}" data-action="delete-card" data-rel="${esc(card.rel_path)}">${confirmingDel ? 'Confirm delete?' : 'Delete forever'}</button>`
    : `<button type="button" class="dr-btn" data-action="delete-card" data-rel="${esc(card.rel_path)}">Delete</button>`;

  const isRunning = state.runState?.status === 'running';
  const digRunning =
    isRunning && (state.runState?.step === 'dig_deeper' || state.activeJobKind === 'dig_deeper');

  const freshnessHtml = renderFreshnessBadge(
    cardTimestamp(card) || (summary ? cardTimestamp(summary) : undefined),
  );
  const supportingEpisodes = isInsight ? resolveSupportingEpisodes(card, summary) : [];
  const supportingHtml =
    supportingEpisodes.length > 0
      ? `
        <section class="dr-supporting-episodes" aria-label="Supporting episodes">
          <div class="dr-supporting-head">
            <h4 class="dr-supporting-title">Supporting Episodes</h4>
            <span class="dr-pill">${supportingEpisodes.length} ${supportingEpisodes.length === 1 ? 'episode' : 'episodes'}</span>
          </div>
          <div class="dr-supporting-list">
            ${supportingEpisodes
              .map((ep) => {
                const clickable = ep.exists !== false && Boolean(ep.rel_path);
                const evidencePill = ep.evidence
                  ? `<span class="dr-pill ${ep.evidence.toLowerCase() === 'corroborated' ? 'dr-pill-ok' : ''}">${esc(ep.evidence)}</span>`
                  : '';
                const datePill = ep.date ? `<span class="dr-freshness">${esc(ep.date)}</span>` : '';
                const missingPill = !clickable ? `<span class="dr-pill">Archived</span>` : '';
                const inner = `
                  <div class="dr-supporting-item-top">
                    <span class="dr-supporting-item-name">${esc(ep.title || ep.slug)}</span>
                    <div class="dr-filter-group">
                      ${evidencePill}
                      ${datePill}
                      ${missingPill}
                    </div>
                  </div>
                  ${ep.takeaway ? `<p class="dr-supporting-item-takeaway">${esc(ep.takeaway)}</p>` : ''}
                `;
                if (clickable) {
                  return `<button type="button" class="dr-supporting-item" data-action="open-supporting-episode" data-rel="${esc(ep.rel_path)}">${inner}</button>`;
                }
                return `<div class="dr-supporting-item is-missing">${inner}</div>`;
              })
              .join('')}
          </div>
        </section>
      `
      : '';

  return `
    ${backBar}
    <article class="dr-card">
      <div class="dr-card-head">
        <div>
          <div class="dr-filter-group" style="margin-bottom:2px;">
            <h3 class="dr-card-title">${esc(card.title || summary?.title || card.rel_path)}</h3>
            ${isDiscovery ? `<span class="dr-pill dr-pill-insight">${ICON_INSIGHTS} Insight</span>` : ''}
            ${typeof summary?.score === 'number' && summary.score > 0 ? `<span class="dr-pill ${summary.promotion_eligible ? 'dr-pill-ok' : ''}">${summary.score} pts</span>` : ''}
            ${freshnessHtml}
          </div>
          ${summary?.description || card.description ? `<p class="dr-card-desc">${esc(summary?.description || card.description)}</p>` : ''}
        </div>
        <div class="dr-filter-group">
          <button type="button" class="dr-btn" data-action="copy-card-md">Copy Markdown</button>
          <button type="button" class="dr-btn" data-action="toggle-dig-deeper">${state.digDeeperOpen ? 'Hide deep dive' : 'Dig deeper'}</button>
          ${reviveBtn}
          ${
            showSkillCta
              ? existingDraft
                ? `<button type="button" class="dr-btn dr-btn-primary" data-action="view-skill-draft" data-slug="${esc(slug)}">View skill draft</button>`
                : `<button type="button" class="dr-btn dr-btn-primary" data-action="draft-skill-from-memory" data-slug="${esc(slug)}" ${drafting ? 'disabled' : ''}>${drafting ? 'Drafting...' : 'Draft skill'}</button>`
              : ''
          }
          ${deleteBtn}
        </div>
      </div>

      ${
        state.digDeeperOpen
          ? `<section class="dr-dig-panel" aria-label="Dig deeper">
               <div class="dr-field">
                 <label class="dr-field-label" for="dr-dig-focus">Focus question (optional)</label>
                 <input id="dr-dig-focus" class="dr-input" type="text" placeholder="Ask about upstream fixes, alternatives, or edge cases..." value="${esc(state.digDeeperFocus)}" />
               </div>
               <div class="dr-field-row">
                 <div class="dr-field">
                   <label class="dr-field-label" for="dr-dig-model">Model</label>
                   <input id="dr-dig-model" class="dr-input" type="text" list="dr-model-list" placeholder="gemini-4-argon" value="${esc(state.digDeeperModel)}" />
                 </div>
                 <div class="dr-field">
                   <label class="dr-field-label" for="dr-dig-thinking">Thinking Level</label>
                   <select id="dr-dig-thinking" class="dr-input">
                     ${THINKING_LEVELS.filter((t) => t.value !== '')
                       .map((tl) => `<option value="${tl.value}" ${state.digDeeperThinking === tl.value ? 'selected' : ''}>${tl.label}</option>`)
                       .join('')}
                   </select>
                 </div>
               </div>
               <div class="dr-card-foot" style="border-top:none;padding-top:2px;">
                 ${
                   state.digDeeperResultPath && !digRunning
                     ? `<button type="button" class="dr-btn" data-action="open-dig-result" data-rel="${esc(state.digDeeperResultPath)}">Open new insight</button>`
                     : `<span class="dr-card-desc">Grounded web research saved to <code>insights/</code>.</span>`
                 }
                 <div class="dr-filter-group">
                   ${digRunning ? `<button type="button" class="dr-btn dr-btn-danger" data-action="cancel-run">Cancel</button>` : ''}
                   <button type="button" class="dr-btn dr-btn-primary" data-action="start-dig-deeper" data-rel="${esc(card.rel_path)}" ${isRunning ? 'disabled' : ''}>${digRunning ? 'Digging...' : 'Start deep dive'}</button>
                 </div>
               </div>
               ${digRunning || (state.runState?.step === 'dig_deeper' && (state.runState?.logs?.length ?? 0) > 0) ? renderLiveLogsSection(digRunning) : ''}
             </section>`
          : ''
      }

      ${supportingHtml}

      <div class="dr-md">${renderMarkdown((card.body || card.raw || '').replace(/^\s*#\s+[^\n]+\n+/, ''))}</div>
    </article>
  `;
}

function renderSkillDraftScreen(d: SkillDraft): string {
  const busy = state.skillDraftLoadingSlug === d.slug;

  return `
    <div class="dr-stage-backbar">
      <button class="dr-btn" data-action="back-to-skills">← Back to Skills</button>
      <span class="dr-pill">${esc(d.schema_slug || d.slug)}</span>
    </div>

    <article class="dr-card">
      <div class="dr-card-head">
        <div>
          <div class="dr-filter-group" style="margin-bottom:2px;">
            <h3 class="dr-card-title"><code>${esc(d.skill_name || d.slug)}</code></h3>
            ${d.status === 'promoted' ? `<span class="dr-pill dr-pill-ok">Created</span>` : ''}
          </div>
          ${d.summary ? `<p class="dr-card-desc">${esc(d.summary)}</p>` : ''}
          ${d.promoted_at ? `<p class="dr-card-desc" style="font-size:11px;">Created ${esc(d.promoted_at)}${d.installed_path ? ` · <code>${esc(d.installed_path)}</code>` : ''}</p>` : ''}
        </div>
        <div class="dr-filter-group">
          <button class="dr-btn" data-action="toggle-draft-raw">${state.skillDraftRaw ? 'Rendered' : 'Raw Markdown'}</button>
          <button class="dr-btn dr-btn-danger" data-action="discard-draft" data-slug="${esc(d.slug)}">${d.status === 'promoted' ? 'Remove record' : 'Discard'}</button>
        </div>
      </div>

      ${
        state.skillDraftRaw
          ? `<pre class="dr-detail-body">${esc(d.skill_markdown)}</pre>`
          : `<div class="dr-md">${renderMarkdown(d.skill_markdown)}</div>`
      }

      <div class="dr-field">
        <label class="dr-field-label" for="dr-skill-feedback">Requested changes</label>
        <textarea id="dr-skill-feedback" class="dr-textarea" placeholder="Ask to narrow triggers, tighten rules, or rename the skill...">${esc(state.skillFeedback)}</textarea>
      </div>

      <div class="dr-card-foot">
        <button class="dr-btn" data-action="revise-draft" data-slug="${esc(d.slug)}" ${busy ? 'disabled' : ''}>${busy ? 'Revising...' : 'Revise'}</button>
        <div class="dr-filter-group">
          <button class="dr-btn" data-action="copy-draft" data-slug="${esc(d.slug)}">Copy Markdown</button>
          ${
            d.status !== 'promoted'
              ? `<button class="dr-btn dr-btn-primary" data-action="mark-promoted" data-slug="${esc(d.slug)}">Mark as created</button>`
              : ''
          }
        </div>
      </div>
    </article>
  `;
}

function renderSkillsTab(): string {
  const activeDraft = state.selectedDraftSlug
    ? state.skillDrafts.find((d) => d.slug === state.selectedDraftSlug) || null
    : null;
  if (activeDraft) {
    return renderSkillDraftScreen(activeDraft);
  }
  if (state.selectedDraftSlug) {
    state.selectedDraftSlug = '';
  }
  if (state.selectedRelPath) {
    return renderCardDetailScreen();
  }

  const activeDrafts = state.skillDrafts.filter((d) => d.status !== 'promoted');
  const createdSkills = state.skillDrafts.filter((d) => d.status === 'promoted');

  const draftsHtml =
    activeDrafts.length === 0
      ? `<div class="dr-empty">No saved skill drafts yet.</div>`
      : `<div class="dr-list">
          ${activeDrafts
            .map((d) => {
              const isOpen = state.selectedDraftSlug === d.slug;
              return `
                <div class="dr-list-item ${isOpen ? 'selected' : ''}" data-action="open-draft" data-slug="${esc(d.slug)}" role="button" tabindex="0">
                  <div class="dr-item-top">
                    <strong>${esc(d.skill_name || d.slug)}</strong>
                    <span class="dr-pill">${esc(d.schema_slug || d.slug)}</span>
                  </div>
                  ${d.summary ? `<div class="dr-card-desc">${esc(d.summary)}</div>` : ''}
                  ${d.updated_at ? `<div class="dr-card-desc" style="font-size:11px;">Updated ${esc(d.updated_at)}</div>` : ''}
                </div>
              `;
            })
            .join('')}
        </div>`;

  const createdHtml =
    createdSkills.length === 0
      ? `<div class="dr-empty">No skills created from Dreams yet.</div>`
      : `<div class="dr-list">
          ${createdSkills
            .map((d) => {
              const isOpen = state.selectedDraftSlug === d.slug;
              return `
                <div class="dr-list-item ${isOpen ? 'selected' : ''}" data-action="open-draft" data-slug="${esc(d.slug)}" role="button" tabindex="0">
                  <div class="dr-item-top">
                    <strong>${esc(d.skill_name || d.slug)}</strong>
                    <div class="dr-filter-group">
                      <span class="dr-pill dr-pill-ok">Created</span>
                      <span class="dr-pill">${esc(d.schema_slug || d.slug)}</span>
                    </div>
                  </div>
                  ${d.summary ? `<div class="dr-card-desc">${esc(d.summary)}</div>` : ''}
                  ${d.promoted_at ? `<div class="dr-card-desc" style="font-size:11px;">Created ${esc(d.promoted_at)}${d.installed_path ? ` · ${esc(d.installed_path)}` : ''}</div>` : ''}
                </div>
              `;
            })
            .join('')}
        </div>`;

  const candidatesHtml =
    state.skillCandidates.length === 0
      ? `<div class="dr-empty">
          <span>No promotion-ready insights waiting for a draft.</span>
          <button type="button" class="dr-btn" data-action="go-insights">Browse Insights</button>
        </div>`
      : `<div class="dr-list">
          ${state.skillCandidates
            .map((c) => {
              const busy = state.skillDraftLoadingSlug === c.slug;
              const rel = c.rel_path || `insights/${c.slug}.md`;
              const isOpen = !activeDraft && state.selectedRelPath === rel;
              return `
                <div class="dr-list-item ${isOpen ? 'selected' : ''}" data-action="open-candidate" data-rel="${esc(rel)}" role="button" tabindex="0">
                  <div class="dr-card-head">
                    <div>
                      <div class="dr-filter-group" style="margin-bottom:2px;">
                        <h3 class="dr-card-title">${esc(c.title || c.slug)}</h3>
                        ${typeof c.score === 'number' && c.score > 0 ? `<span class="dr-pill dr-pill-ok">${c.score} pts</span>` : ''}
                      </div>
                      ${c.description ? `<p class="dr-card-desc">${esc(c.description)}</p>` : ''}
                    </div>
                    <button class="dr-btn dr-btn-primary" data-action="draft-candidate" data-slug="${esc(c.slug)}" ${busy ? 'disabled' : ''}>${busy ? 'Drafting...' : 'Draft skill'}</button>
                  </div>
                </div>
              `;
            })
            .join('')}
        </div>`;

  const isCustomPrompt = Boolean(state.skillPromptCustom.trim());
  return `
    <div class="dr-section-label">Saved Skill Drafts</div>
    ${draftsHtml}

    <div class="dr-section-label">Ready to Draft</div>
    ${candidatesHtml}

    <div class="dr-section-label">Created Skills</div>
    ${createdHtml}

    <details class="dr-card dr-details">
      <summary>
        <span>Skill Generation Prompt</span>
        <span class="dr-pill ${isCustomPrompt ? 'dr-pill-warn' : ''}">${isCustomPrompt ? 'Custom' : 'Default'}</span>
      </summary>
      <div class="dr-field">
        <textarea id="dr-skill-prompt-editor" rows="16" class="dr-textarea dr-prompt-area">${esc(state.skillPromptEditor)}</textarea>
      </div>
      <div class="dr-card-foot" style="margin-top:8px;">
        <button class="dr-btn" data-action="reset-skill-prompt" ${state.skillPromptSaving ? 'disabled' : ''}>Reset to default</button>
        <button class="dr-btn dr-btn-primary" data-action="save-skill-prompt" ${state.skillPromptSaving ? 'disabled' : ''}>${state.skillPromptSaving ? 'Saving...' : 'Save prompt'}</button>
      </div>
    </details>
  `;
}

function renderSelectionBar(): string {
  if (
    !isMemoryTab(state.tab) ||
    state.graveyardMode ||
    state.selectedRelPath ||
    isAtlasGraphView() ||
    state.selectedCardPaths.length === 0
  ) {
    return '';
  }
  const selCount = state.selectedCardPaths.length;
  const selectedInsights = state.selectedCardPaths.filter((p) => p.startsWith('insights/'));
  const canCombine = selectedInsights.length >= 2;

  return `
    <div class="dr-dock" role="region" aria-label="Selected cards actions">
      <div class="dr-dock-row" style="flex-wrap:wrap;gap:8px;">
        <span><strong>${selCount} card${selCount === 1 ? '' : 's'} selected</strong></span>
        ${
          canCombine
            ? `<input class="dr-dock-input" id="dr-combine-guidance" type="text" placeholder="Optional focus note for combining..." value="${esc(state.combineGuidance)}" style="min-width:180px;" />
               <button type="button" class="dr-btn dr-btn-primary" data-action="run-combine" ${state.combineRunning ? 'disabled' : ''}>${state.combineRunning ? 'Combining...' : `Combine (${selectedInsights.length})`}</button>`
            : ''
        }
        <button type="button" class="dr-btn" data-action="clear-selection" ${state.combineRunning ? 'disabled' : ''}>Clear</button>
      </div>
    </div>
  `;
}

function renderSettingsPrefs(): void {
  const cfg = state.appConfig;
  const f = state.settingsForm;
  const themePref = state.themePreference;

  settingsPrefsEl.innerHTML = `
    <section class="kit-settings-card" aria-label="Appearance">
      <div class="kit-settings-card-header">
        <h3 class="kit-settings-card-title">Appearance</h3>
      </div>
      <div class="pref-row">
        <div class="pref-label-stack">
          <span class="pref-label">Theme</span>
          <p class="pref-hint">Follow your system theme or force Light or Dark mode.</p>
        </div>
        <div class="pref-segmented" role="group" aria-label="Theme preference">
          <button type="button" class="pref-segment-btn" data-action="set-theme-pref" data-theme-pref="system" aria-pressed="${themePref === 'system'}">System</button>
          <button type="button" class="pref-segment-btn" data-action="set-theme-pref" data-theme-pref="light" aria-pressed="${themePref === 'light'}">Light</button>
          <button type="button" class="pref-segment-btn" data-action="set-theme-pref" data-theme-pref="dark" aria-pressed="${themePref === 'dark'}">Dark</button>
        </div>
      </div>
    </section>

    <section class="kit-settings-card" aria-label="Models and paths">
      <div class="kit-settings-card-header">
        <h3 class="kit-settings-card-title">Models &amp; Paths</h3>
      </div>

      <div class="kit-field">
        <label class="kit-label" for="dr-cfg-default-thinking">Default Thinking Level</label>
        <select id="dr-cfg-default-thinking" class="kit-input">
          ${THINKING_LEVELS.map(
            (tl) => `<option value="${tl.value}" ${f.default_thinking_level === tl.value ? 'selected' : ''}>${tl.label}</option>`,
          ).join('')}
        </select>
      </div>

      <div class="dr-field-row">
        <div class="kit-field">
          <label class="kit-label" for="dr-cfg-nap-model">Nap Model</label>
          <input id="dr-cfg-nap-model" class="kit-input" type="text" list="dr-model-list" placeholder="gemini-4-hydrogen" value="${esc(f.nap_model)}" />
        </div>
        <div class="kit-field">
          <label class="kit-label" for="dr-cfg-nap-thinking">Nap Thinking Level</label>
          <select id="dr-cfg-nap-thinking" class="kit-input">
            ${THINKING_LEVELS.map(
              (tl) => `<option value="${tl.value}" ${f.nap_thinking_level === tl.value ? 'selected' : ''}>${tl.label}</option>`,
            ).join('')}
          </select>
        </div>
      </div>

      <div class="kit-field">
        <label class="kit-label" for="dr-cfg-dr-agent">Deep Research Agent</label>
        <input id="dr-cfg-dr-agent" class="kit-input" type="text" placeholder="deep-research-preview-04-2026" value="${esc(f.deep_research_agent)}" />
      </div>

      <div class="kit-field">
        <label class="kit-label" for="dr-cfg-projects-dir">Projects folder</label>
        <input id="dr-cfg-projects-dir" class="kit-input" type="text" placeholder="/Users/you/projects" value="${esc(f.projects_dir)}" />
        <p class="kit-settings-card-detail">Root folder containing your code repositories, e.g. /Users/you/projects. Shown as the trunk in Memory Tree.</p>
      </div>

      <div class="dr-settings-actions">
        <button type="button" id="dr-save-settings-btn" class="kit-btn kit-btn-primary" ${state.settingsSaving ? 'disabled' : ''}>
          ${state.settingsSaving ? 'Saving...' : 'Save'}
        </button>
      </div>
    </section>

    <section class="kit-settings-card" aria-label="Storage">
      <div class="kit-settings-card-header">
        <h3 class="kit-settings-card-title">Storage</h3>
      </div>
      <code class="kit-code">${esc(cfg?.okf_dir || '~/.agents/dreams')}</code>
      ${cfg?.brain_dir ? `<p class="kit-settings-card-detail">Sessions: ${esc(cfg.brain_dir)}</p>` : ''}
      ${cfg?.settings_path ? `<p class="kit-settings-card-detail">Settings: ${esc(cfg.settings_path)}</p>` : ''}
    </section>
  `;

  settingsPrefsEl
    .querySelectorAll<HTMLButtonElement>('[data-action="set-theme-pref"]')
    .forEach((btn) => {
      btn.addEventListener('click', () => {
        const pref = (btn.dataset.themePref as ThemePreference) || 'system';
        void setThemePreference(pref);
      });
    });

  settingsPrefsEl
    .querySelector<HTMLSelectElement>('#dr-cfg-default-thinking')
    ?.addEventListener('change', (ev) => {
      state.settingsDirty = true;
      state.settingsForm.default_thinking_level = (ev.currentTarget as HTMLSelectElement).value;
    });
  settingsPrefsEl
    .querySelector<HTMLInputElement>('#dr-cfg-nap-model')
    ?.addEventListener('input', (ev) => {
      state.settingsDirty = true;
      state.settingsForm.nap_model = (ev.currentTarget as HTMLInputElement).value;
    });
  settingsPrefsEl
    .querySelector<HTMLSelectElement>('#dr-cfg-nap-thinking')
    ?.addEventListener('change', (ev) => {
      state.settingsDirty = true;
      state.settingsForm.nap_thinking_level = (ev.currentTarget as HTMLSelectElement).value;
    });
  settingsPrefsEl
    .querySelector<HTMLInputElement>('#dr-cfg-dr-agent')
    ?.addEventListener('input', (ev) => {
      state.settingsDirty = true;
      state.settingsForm.deep_research_agent = (ev.currentTarget as HTMLInputElement).value;
    });
  settingsPrefsEl
    .querySelector<HTMLInputElement>('#dr-cfg-projects-dir')
    ?.addEventListener('input', (ev) => {
      state.settingsDirty = true;
      state.settingsForm.projects_dir = (ev.currentTarget as HTMLInputElement).value;
    });
  settingsPrefsEl
    .querySelector<HTMLButtonElement>('#dr-save-settings-btn')
    ?.addEventListener('click', () => {
      void saveSettings();
    });
}

// ---------------------------------------------------------------------------
// Event Binding
// ---------------------------------------------------------------------------

function bindEvents(root: HTMLElement): void {
  root.querySelector('[data-action="go-insights"]')?.addEventListener('click', () => {
    switchTab('insights');
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="view-mode"]').forEach((el) => {
    el.addEventListener('click', () => {
      if (state.tab !== 'atlas') return;
      const mode = (el.dataset.mode as MemoryViewMode) || 'list';
      state.graveyardMode = false;
      state.memoryViewMode = mode;
      state.selectedRelPath = '';
      state.selectedCard = null;
      state.detailReturnStack = [];
      graphLoadSeq++;
      state.graphLoading = false;
      disposeActiveGraph();
      const cachedAtlas =
        mode === 'list' && state.cardsTerritoryKey === state.territoryFilter
          ? state.cardsByKind.atlas
          : undefined;
      if (cachedAtlas) {
        state.cards = cachedAtlas;
        state.loading = false;
      }
      render();
      if (!connected) return;
      if (mode !== 'list') {
        if (!state.memoryGraph) {
          void loadMemoryGraph();
        }
      } else {
        void loadMemoryAndStats({ silent: Boolean(cachedAtlas) });
      }
    });
  });

  const graphHost = root.querySelector<HTMLElement>('#dr-graph-host');
  if (graphHost && isAtlasGraphView()) {
    activeGraphDispose = attachGraphInteractions(graphHost, (kind, id) => {
      state.detailReturnStack = [];
      if (kind === 'skill') {
        const draft = state.skillDrafts.find((d) => d.slug === id || d.schema_slug === id);
        if (draft) {
          state.selectedDraftSlug = draft.slug;
          state.tab = 'skills';
          render();
          return;
        }
        void openCard(id.endsWith('.md') ? id : `insights/${id}.md`);
        return;
      }
      if (id) {
        void openCard(id);
      }
    });
  }

  root.querySelector('[data-action="run-all"]')?.addEventListener('click', () => {
    void runStep('all');
  });
  root.querySelector('[data-action="run-nap"]')?.addEventListener('click', () => {
    void runStep('nap');
  });
  root.querySelector<HTMLInputElement>('[data-action="toggle-schedule"]')?.addEventListener('change', (ev) => {
    const checked = (ev.currentTarget as HTMLInputElement).checked;
    void setNightlySchedule(checked);
  });
  root.querySelector<HTMLInputElement>('[data-action="set-schedule-time"]')?.addEventListener('change', (ev) => {
    const val = (ev.currentTarget as HTMLInputElement).value;
    const parts = val.split(':');
    if (parts.length === 2) {
      const h = Number(parts[0]);
      const m = Number(parts[1]);
      if (Number.isFinite(h) && h >= 0 && h <= 23) state.scheduleHour = h;
      if (Number.isFinite(m) && m >= 0 && m <= 59) state.scheduleMinute = m;
    }
  });
  root.querySelector('[data-action="apply-schedule-time"]')?.addEventListener('click', () => {
    void setNightlySchedule(true);
  });
  root.querySelector('[data-action="cancel-run"]')?.addEventListener('click', () => {
    void cancelRun();
  });

  root.querySelectorAll<HTMLInputElement>('[data-action="toggle-step"]').forEach((el) => {
    el.addEventListener('change', () => {
      const id = el.dataset.step;
      const step = state.pipeline?.steps.find((s) => s.id === id);
      if (!step) return;
      step.enabled = el.checked;
      void saveRoutineEager();
    });
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="toggle-day"]').forEach((el) => {
    el.addEventListener('click', () => {
      const id = el.dataset.step;
      const day = el.dataset.day;
      const step = state.pipeline?.steps.find((s) => s.id === id);
      if (!step || !day) return;
      const days = new Set(step.days || []);
      if (days.has(day)) days.delete(day);
      else days.add(day);
      step.days = WEEKDAYS.map((w) => w.key).filter((k) => days.has(k));
      void saveRoutineEager();
    });
  });

  root.querySelectorAll<HTMLInputElement>('[data-action="set-model"]').forEach((el) => {
    el.addEventListener('change', () => {
      const step = state.pipeline?.steps.find((s) => s.id === el.dataset.step);
      if (!step) return;
      step.model = el.value.trim();
      void saveRoutineEager();
    });
  });

  root.querySelectorAll<HTMLSelectElement>('[data-action="set-thinking"]').forEach((el) => {
    el.addEventListener('change', () => {
      const step = state.pipeline?.steps.find((s) => s.id === el.dataset.step);
      if (!step) return;
      step.thinking_level = el.value;
      void saveRoutineEager();
    });
  });

  root.querySelectorAll<HTMLInputElement>('[data-action="set-workers"]').forEach((el) => {
    el.addEventListener('change', () => {
      const step = state.pipeline?.steps.find((s) => s.id === el.dataset.step);
      if (!step) return;
      const n = Math.max(1, Math.min(16, Math.round(Number(el.value) || 1)));
      step.workers = n;
      void saveRoutineEager();
    });
  });

  root.querySelectorAll<HTMLInputElement>('[data-action="set-cap"]').forEach((el) => {
    el.addEventListener('change', () => {
      const step = state.pipeline?.steps.find((s) => s.id === el.dataset.step);
      if (!step) return;
      const n = Math.max(0, Math.min(20, Math.round(Number(el.value) || 0)));
      step.cap = n;
      void saveRoutineEager();
    });
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="open-stage"]').forEach((el) => {
    el.addEventListener('click', () => {
      const id = el.dataset.step;
      if (!id) return;
      const step = stepById(id);
      state.editingStepId = id;
      state.stagePromptDraft = step?.prompt || state.defaultPrompts[id] || '';
      if (connected && isAuthGreen() && state.liveModels.length === 0) {
        void loadLiveModels();
      }
      render();
    });
  });

  root.querySelector('[data-action="back-to-routine"]')?.addEventListener('click', () => {
    state.editingStepId = '';
    state.stagePromptDraft = '';
    render();
  });

  root.querySelector<HTMLTextAreaElement>('#dr-stage-prompt')?.addEventListener('input', (ev) => {
    state.stagePromptDraft = (ev.currentTarget as HTMLTextAreaElement).value;
  });

  root.querySelector<HTMLButtonElement>('[data-action="save-stage-prompt"]')?.addEventListener('click', (ev) => {
    const id = (ev.currentTarget as HTMLButtonElement).dataset.step;
    if (!id) return;
    const step = stepById(id);
    if (!step) return;
    const trimmed = state.stagePromptDraft.trim();
    const def = (state.defaultPrompts[id] || '').trim();
    step.prompt = trimmed === def ? '' : trimmed;
    void saveRoutineEager().then(() => showToast('Stage settings saved'));
  });

  root.querySelector<HTMLButtonElement>('[data-action="reset-stage-prompt"]')?.addEventListener('click', (ev) => {
    const id = (ev.currentTarget as HTMLButtonElement).dataset.step;
    if (!id) return;
    const step = stepById(id);
    if (!step) return;
    step.prompt = '';
    state.stagePromptDraft = state.defaultPrompts[id] || '';
    void saveRoutineEager().then(() => showToast('Reset prompt to default'));
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="run-step"]').forEach((el) => {
    el.addEventListener('click', () => {
      if (el.dataset.step) void runStep(el.dataset.step);
    });
  });

  root.querySelector<HTMLButtonElement>('[data-action="toggle-graveyard"]')?.addEventListener('click', () => {
    state.graveyardMode = !state.graveyardMode;
    state.selectedCard = null;
    state.selectedRelPath = '';
    state.detailReturnStack = [];
    state.selectedCardPaths = [];
    state.confirmDeleteRel = '';
    state.confirmDeleteAllKind = '';
    render();
    if (connected) {
      void loadMemoryAndStats();
    }
  });

  root.querySelector<HTMLButtonElement>('[data-action="clear-selection"]')?.addEventListener('click', () => {
    state.selectedCardPaths = [];
    state.combineGuidance = '';
    render();
  });

  root.querySelector<HTMLInputElement>('#dr-combine-guidance')?.addEventListener('input', (ev) => {
    state.combineGuidance = (ev.currentTarget as HTMLInputElement).value;
  });

  root.querySelector<HTMLButtonElement>('[data-action="run-combine"]')?.addEventListener('click', () => {
    void combineSelectedInsights();
  });

  root.querySelector('[data-action="delete-all"]')?.addEventListener('click', () => {
    const kind = activeMemoryKind();
    if (state.confirmDeleteAllKind === kind) {
      void deleteAllInCurrentLayer();
    } else {
      state.confirmDeleteAllKind = kind;
      render();
    }
  });

  const searchInput = document.getElementById('dr-memory-search') as HTMLInputElement | null;
  searchInput?.addEventListener('input', () => {
    state.memoryFilter = searchInput.value;
    render();
    const next = document.getElementById('dr-memory-search') as HTMLInputElement | null;
    if (next) {
      next.focus();
      next.setSelectionRange(next.value.length, next.value.length);
    }
  });

  root.querySelectorAll<HTMLInputElement>('[data-action="toggle-select-card"]').forEach((el) => {
    el.addEventListener('click', (ev) => {
      ev.stopPropagation();
      const rel = el.dataset.rel;
      if (!rel) return;
      const idx = state.selectedCardPaths.indexOf(rel);
      if (idx >= 0) {
        state.selectedCardPaths.splice(idx, 1);
      } else {
        state.selectedCardPaths.push(rel);
      }
      render();
    });
  });

  root.querySelectorAll<HTMLElement>('[data-action="select-card"]').forEach((el) => {
    const open = () => {
      const rel = el.dataset.rel;
      if (rel) {
        state.detailReturnStack = [];
        void openCard(rel);
      }
    };
    el.addEventListener('click', (ev) => {
      if ((ev.target as HTMLElement)?.closest('[data-action="revive"], [data-action="delete-card"], [data-action="toggle-select-card"]')) return;
      open();
    });
    el.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter' || ev.key === ' ') {
        ev.preventDefault();
        open();
      }
    });
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="open-supporting-episode"]').forEach((el) => {
    el.addEventListener('click', () => {
      const rel = el.dataset.rel || '';
      if (!rel) return;
      const curPath = state.selectedRelPath;
      if (curPath) {
        const curSummary = state.cards.find((c) => c.rel_path === curPath);
        const curTitle = state.selectedCard?.title || curSummary?.title || 'Insight';
        state.detailReturnStack.push({
          relPath: curPath,
          title: curTitle,
          tab: state.tab,
        });
      }
      state.digDeeperOpen = false;
      state.digDeeperResultPath = '';
      void openCard(rel);
    });
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="delete-card"]').forEach((el) => {
    el.addEventListener('click', (ev) => {
      ev.stopPropagation();
      const rel = el.dataset.rel || '';
      if (!rel) return;
      const isGraveyardCard = state.graveyardMode || rel.startsWith('graveyard/');
      if (isGraveyardCard && state.confirmDeleteRel !== rel) {
        state.confirmDeleteRel = rel;
        render();
        return;
      }
      void deleteCard(rel);
    });
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="revive"]').forEach((el) => {
    el.addEventListener('click', (ev) => {
      ev.stopPropagation();
      const slug = el.dataset.slug;
      if (slug) void reviveCard(slug);
    });
  });

  root.querySelector('[data-action="copy-card-md"]')?.addEventListener('click', () => {
    const md = state.selectedCard?.raw || state.selectedCard?.body || '';
    void navigator.clipboard
      .writeText(md)
      .then(() => showToast('Copied Markdown to clipboard'))
      .catch(() => showToast('Copy failed'));
  });

  root.querySelector('[data-action="close-detail"]')?.addEventListener('click', () => {
    state.digDeeperOpen = false;
    state.digDeeperResultPath = '';
    const prev = state.detailReturnStack.pop();
    if (prev) {
      void openCard(prev.relPath);
      return;
    }
    state.selectedCard = null;
    state.selectedRelPath = '';
    render();
  });

  root.querySelector('[data-action="toggle-dig-deeper"]')?.addEventListener('click', () => {
    state.digDeeperOpen = !state.digDeeperOpen;
    render();
  });

  root.querySelector<HTMLInputElement>('#dr-dig-focus')?.addEventListener('input', (ev) => {
    state.digDeeperFocus = (ev.currentTarget as HTMLInputElement).value;
  });

  root.querySelector<HTMLInputElement>('#dr-dig-model')?.addEventListener('input', (ev) => {
    state.digDeeperModel = (ev.currentTarget as HTMLInputElement).value;
  });

  root.querySelector<HTMLSelectElement>('#dr-dig-thinking')?.addEventListener('change', (ev) => {
    state.digDeeperThinking = (ev.currentTarget as HTMLSelectElement).value;
  });

  root.querySelector<HTMLButtonElement>('[data-action="start-dig-deeper"]')?.addEventListener('click', (ev) => {
    const rel = (ev.currentTarget as HTMLButtonElement).dataset.rel;
    if (rel) void startDigDeeper(rel);
  });

  root.querySelector<HTMLButtonElement>('[data-action="open-dig-result"]')?.addEventListener('click', (ev) => {
    const rel = (ev.currentTarget as HTMLButtonElement).dataset.rel;
    if (rel) {
      state.digDeeperOpen = false;
      state.digDeeperResultPath = '';
      void openCard(rel);
    }
  });

  root.querySelector<HTMLButtonElement>('[data-action="view-skill-draft"]')?.addEventListener('click', (ev) => {
    const slug = (ev.currentTarget as HTMLButtonElement).dataset.slug;
    if (slug) {
      state.selectedDraftSlug = slug;
      state.tab = 'skills';
      render();
      void loadSkillDrafts();
    }
  });

  root.querySelector<HTMLButtonElement>('[data-action="draft-skill-from-memory"]')?.addEventListener('click', (ev) => {
    const slug = (ev.currentTarget as HTMLButtonElement).dataset.slug;
    if (slug) void generateOrReviseSkill(slug, '', '', true);
  });

  root.querySelectorAll<HTMLElement>('[data-action="open-draft"]').forEach((el) => {
    el.addEventListener('click', () => {
      const slug = el.dataset.slug || '';
      if (!slug) return;
      state.selectedDraftSlug = slug;
      state.selectedRelPath = '';
      state.selectedCard = null;
      state.skillDraftRaw = false;
      state.skillFeedback = '';
      render();
    });
  });

  root.querySelector('[data-action="back-to-skills"]')?.addEventListener('click', () => {
    state.selectedDraftSlug = '';
    state.skillFeedback = '';
    state.skillDraftRaw = false;
    render();
  });

  root.querySelector('[data-action="toggle-draft-raw"]')?.addEventListener('click', () => {
    state.skillDraftRaw = !state.skillDraftRaw;
    render();
  });

  root.querySelector<HTMLButtonElement>('[data-action="discard-draft"]')?.addEventListener('click', (ev) => {
    const slug = (ev.currentTarget as HTMLButtonElement).dataset.slug;
    if (slug) void discardSkillDraft(slug);
  });

  root.querySelector<HTMLTextAreaElement>('#dr-skill-feedback')?.addEventListener('input', (ev) => {
    state.skillFeedback = (ev.currentTarget as HTMLTextAreaElement).value;
  });

  root.querySelector<HTMLButtonElement>('[data-action="revise-draft"]')?.addEventListener('click', (ev) => {
    const slug = (ev.currentTarget as HTMLButtonElement).dataset.slug;
    const draft = state.skillDrafts.find((d) => d.slug === slug);
    if (slug && draft) {
      void generateOrReviseSkill(slug, state.skillFeedback, draft.skill_markdown, false);
    }
  });

  root.querySelector<HTMLButtonElement>('[data-action="mark-promoted"]')?.addEventListener('click', (ev) => {
    const slug = (ev.currentTarget as HTMLButtonElement).dataset.slug;
    if (slug) void markDraftPromoted(slug);
  });

  root.querySelector<HTMLButtonElement>('[data-action="copy-draft"]')?.addEventListener('click', (ev) => {
    const slug = (ev.currentTarget as HTMLButtonElement).dataset.slug;
    const draft = state.skillDrafts.find((d) => d.slug === slug);
    if (!draft) return;
    void navigator.clipboard
      .writeText(draft.skill_markdown)
      .then(() => showToast('Copied SKILL.md to clipboard'))
      .catch(() => showToast('Copy failed; switch to Raw Markdown to copy manually'));
  });

  root.querySelectorAll<HTMLElement>('[data-action="open-candidate"]').forEach((el) => {
    const open = () => {
      const rel = el.dataset.rel || '';
      if (rel) {
        state.selectedDraftSlug = '';
        void openCard(rel);
      }
    };
    el.addEventListener('click', open);
    el.addEventListener('keydown', (ev) => {
      if (ev.key === 'Enter' || ev.key === ' ') {
        ev.preventDefault();
        open();
      }
    });
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="draft-candidate"]').forEach((el) => {
    el.addEventListener('click', (ev) => {
      ev.stopPropagation();
      const slug = el.dataset.slug;
      if (slug) void generateOrReviseSkill(slug, '', '', false);
    });
  });

  root.querySelector<HTMLTextAreaElement>('#dr-skill-prompt-editor')?.addEventListener('input', (ev) => {
    state.skillPromptEditor = (ev.currentTarget as HTMLTextAreaElement).value;
  });

  root.querySelector('[data-action="save-skill-prompt"]')?.addEventListener('click', () => {
    void saveSkillPrompt(state.skillPromptEditor);
  });

  root.querySelector('[data-action="reset-skill-prompt"]')?.addEventListener('click', () => {
    state.skillPromptEditor = state.skillPromptDefault;
    void saveSkillPrompt('');
  });
}

// ---------------------------------------------------------------------------
// Boot
// ---------------------------------------------------------------------------

app.onteardown = async () => {
  stopRunPolling();
  disposeActiveGraph();
  return {};
};

window.addEventListener('beforeunload', () => {
  stopRunPolling();
  disposeActiveGraph();
});

async function boot(): Promise<void> {
  // Initialize managed top-layer Shadow-DOM tooltips once at startup.
  initKitTooltips();
  // Desktop-first zero-wall launch: render the 5-tab workspace immediately on frame 1.
  syncShell();
  try {
    themeBinding = await connectAndBindTheme(app, {
      skipConnect: !isHosted,
      getThemePreference: () => state.themePreference,
      onChange: (ctx) => {
        state.lastHostContext = ctx;
        if (ctx.theme === 'light' || ctx.theme === 'dark') {
          state.hostTheme = ctx.theme;
        }
      },
    });
    if (!isHosted) {
      return;
    }
    const hostCtx = app.getHostContext();
    if (hostCtx) {
      state.lastHostContext = hostCtx;
      if (hostCtx.theme === 'light' || hostCtx.theme === 'dark') {
        state.hostTheme = hostCtx.theme;
      }
    }
    connected = true;
    await bootHydration();
  } catch (err) {
    syncShell();
    showToast(`Host connection unavailable: ${errorText(err)}`);
  }
}

void boot();
