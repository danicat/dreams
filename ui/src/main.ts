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

import './styles.css';
import {
  App,
  applyDocumentTheme,
  applyHostStyleVariables,
} from '@modelcontextprotocol/ext-apps';
import {
  dreamsLogoSVG,
  ICON_ATLAS,
  ICON_CLOSE,
  ICON_EPISODES,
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

interface SettingsInfo {
  ok?: boolean;
  okf_dir?: string;
  brain_dir?: string;
  root_session_count?: number;
  manifest_exists?: boolean;
  schedule_configured?: boolean;
  schedule_hour?: number;
  schedule_minute?: number;
  schedule_status?: string;
  schedule_backend?: string;
  schedule_path?: string;
  env_path?: string;
  env_exists?: boolean;
  config?: RuntimeConfigInfo;
  auth?: {
    configured?: boolean;
    backend?: string;
    source?: string;
    project?: string;
    location?: string;
    detail?: string;
  };
  go_version?: string;
  bin_path?: string;
}

interface SetScheduleResult {
  schedule_configured?: boolean;
  schedule_hour?: number;
  schedule_minute?: number;
  detail?: string;
  message?: string;
}

type ActiveTab = 'routine' | 'memory' | 'skills';
type MemoryKind = 'atlas' | 'insights' | 'graveyard' | 'episodes';
type MemoryViewMode = 'list' | 'garden' | 'cosmos';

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
    group: 'Diamond 1 · Local Memory',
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
    group: 'Diamond 1 · Local Memory',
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
    group: 'Diamond 1 · Local Memory',
    title: 'Associative Insights',
    shortTitle: 'Associative',
    layer: 'insights/',
    desc: 'Synthesize closed-loop cross-project insights, apply 8-day decay, and flag promotion-ready insights.',
    showModel: true,
    showThinking: true,
    hasPrompt: true,
  },
  research_gate: {
    group: 'Diamond 1 · Local Memory',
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
    group: 'Diamond 2 · Open-Box Research',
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
    group: 'Diamond 2 · Open-Box Research',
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
    group: 'Diamond 2 · Open-Box Research',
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
  tab: 'routine' as ActiveTab,
  editingStepId: '',
  stagePromptDraft: '',
  defaultPrompts: {} as Record<string, string>,
  liveModels: [] as ModelInfo[],
  pipeline: null as PipelineConfig | null,
  runState: null as RunState | null,
  memoryViewMode: 'list' as MemoryViewMode,
  memoryGraph: null as MemoryGraphData | null,
  graphLoading: false,
  memoryKind: 'atlas' as MemoryKind,
  selectedCardPaths: [] as string[],
  combineGuidance: '',
  combineRunning: false,
  memoryFilter: '',
  territoryFilter: '',
  cards: [] as CardSummary[],
  selectedCard: null as CardDetail | null,
  selectedRelPath: '',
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
  settings: null as SettingsInfo | null,
  settingsForm: {
    default_model: '',
    nap_model: '',
    default_thinking_level: '',
    nap_thinking_level: '',
    deep_research_agent: '',
    projects_dir: '',
  },
  settingsSaving: false,
  authSetupOpen: false,
  authSetupMode: 'enterprise' as 'enterprise' | 'api_key',
  authVerifiedBackend: '' as '' | 'gemini_enterprise' | 'gemini_api',
  authSetupProject: '',
  authSetupLocation: 'global',
  authSavedProject: '',
  authSavedLocation: 'global',
  authModifiedInSession: false,
  authSetupBusy: false,
  authSetupError: '',
  authSetupSuccess: '',
  bootError: '',
  scheduleHour: 3,
  scheduleMinute: 0,
  scheduleBusy: false,
  loading: false,
  toast: '',
  toastTimer: 0 as number | undefined,
  pollTimer: 0 as number | undefined,
  lastViewKey: '',
  lastOpenSignature: '',
  bootstrapped: false,
};

const app = new App({ name: 'Dreams', version: '0.2.0' }, {});

// ---------------------------------------------------------------------------
// Defensive tool result helper
// ---------------------------------------------------------------------------

function extractPayload<T>(result: unknown): T | null {
  if (!result || typeof result !== 'object') return null;
  const r = result as {
    structuredContent?: unknown;
    content?: Array<{ type?: string; text?: string }>;
    isError?: boolean;
  };
  if (r.isError) {
    const msg = r.content?.[0]?.text || 'Tool call failed';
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

async function callTool<T>(name: string, args: Record<string, unknown> = {}): Promise<T | null> {
  const res = await app.callServerTool({ name, arguments: args });
  return extractPayload<T>(res);
}

function showToast(msg: string): void {
  state.toast = msg;
  render();
  if (state.toastTimer) window.clearTimeout(state.toastTimer);
  state.toastTimer = window.setTimeout(() => {
    state.toast = '';
    render();
  }, 3200);
}

// ---------------------------------------------------------------------------
// Data loaders & mutations
// ---------------------------------------------------------------------------

function syncSettingsToState(s: SettingsInfo | null): void {
  if (!s) return;
  state.settings = s;
  state.bootError = '';
  if (typeof s.schedule_hour === 'number' && s.schedule_hour >= 0 && s.schedule_hour <= 23) {
    state.scheduleHour = s.schedule_hour;
  }
  if (typeof s.schedule_minute === 'number' && s.schedule_minute >= 0 && s.schedule_minute <= 59) {
    state.scheduleMinute = s.schedule_minute;
  }
  const c = s.config;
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
  if (!state.authSetupOpen) {
    state.authSavedProject = s.auth?.project || '';
    state.authSavedLocation = s.auth?.location || 'global';
    if (!state.authSetupProject && s.auth?.project) {
      state.authSetupProject = s.auth.project;
    }
    if (s.auth?.location && state.authSetupLocation === 'global') {
      state.authSetupLocation = s.auth.location;
    }
  }
}

function isAuthGreen(): boolean {
  return Boolean(state.settings && state.settings.env_exists && state.settings.auth?.configured);
}

function isAuthGateActive(): boolean {
  if (state.authSetupOpen) return true;
  if (!state.settings) return false;
  return !isAuthGreen();
}

function isEnterpriseDirty(): boolean {
  if (state.authSetupMode !== 'enterprise') return false;
  return (
    state.authSetupProject.trim() !== state.authSavedProject ||
    (state.authSetupLocation.trim() || 'global') !== state.authSavedLocation
  );
}

function syncEnterpriseAuthInputsDOM(root: HTMLElement): void {
  state.authVerifiedBackend = '';
  state.authSetupSuccess = '';
  state.authSetupError = '';
  const dirty = isEnterpriseDirty();
  const continueBtn = root.querySelector<HTMLButtonElement>('#dr-auth-continue');
  if (continueBtn) continueBtn.disabled = true;
  const testBtn = root.querySelector<HTMLButtonElement>('#dr-auth-test');
  if (testBtn) testBtn.disabled = state.authSetupBusy || dirty;
  const hint = root.querySelector<HTMLElement>('#dr-auth-dirty-hint');
  if (hint) hint.hidden = !dirty;
  root.querySelector('#dr-auth-status-banner')?.remove();
}

function openAuthSetupScreen(): void {
  const dlg = document.getElementById('dr-settings-dialog') as HTMLDialogElement | null;
  if (dlg?.open) dlg.close();
  const s = state.settings;
  state.authSetupMode = s?.auth?.backend === 'gemini_api' ? 'api_key' : 'enterprise';
  state.authVerifiedBackend = '';
  state.authSavedProject = s?.auth?.project || '';
  state.authSavedLocation = s?.auth?.location || 'global';
  state.authSetupProject = state.authSavedProject;
  state.authSetupLocation = state.authSavedLocation;
  state.authModifiedInSession = false;
  state.authSetupError = '';
  state.authSetupSuccess = '';
  state.authSetupOpen = true;
  render();
}

async function saveEnterpriseAuth(): Promise<void> {
  const project = state.authSetupProject.trim();
  const location = state.authSetupLocation.trim() || 'global';
  state.authVerifiedBackend = '';
  if (!project) {
    state.authSetupError = 'Enter a Google Cloud Project ID.';
    state.authSetupSuccess = '';
    render();
    return;
  }
  state.authSetupOpen = true;
  state.authSetupBusy = true;
  state.authSetupError = '';
  state.authSetupSuccess = '';
  render();
  try {
    const updated = await callTool<SettingsInfo>('app_configure_enterprise_auth', {
      project,
      location,
    });
    if (updated) {
      syncSettingsToState(updated);
    } else {
      await loadSettings();
    }
    state.authSavedProject = project;
    state.authSavedLocation = location;
    state.authSetupProject = project;
    state.authSetupLocation = location;
    state.authModifiedInSession = true;
    state.authVerifiedBackend = '';
    state.authSetupError = '';
    state.authSetupSuccess = `Saved ${project} (${location}). Click Test to verify credentials.`;
  } catch (err) {
    state.authSetupError = errorText(err);
  } finally {
    state.authSetupBusy = false;
    render();
  }
}

async function testEnterpriseAuth(): Promise<void> {
  if (isEnterpriseDirty()) return;
  state.authSetupOpen = true;
  state.authSetupBusy = true;
  state.authVerifiedBackend = '';
  state.authSetupError = '';
  state.authSetupSuccess = '';
  render();
  try {
    const updated = await callTool<SettingsInfo>('app_refresh_auth', {
      expected_backend: 'gemini_enterprise',
    });
    if (updated) {
      syncSettingsToState(updated);
    } else {
      await loadSettings();
    }
    if (isAuthGreen() && state.settings?.auth?.backend === 'gemini_enterprise') {
      const proj = state.settings.auth.project || state.authSetupProject.trim();
      const loc = state.settings.auth.location || state.authSetupLocation.trim() || 'global';
      state.authSavedProject = proj;
      state.authSavedLocation = loc;
      state.authModifiedInSession = false;
      state.authVerifiedBackend = 'gemini_enterprise';
      state.authSetupError = '';
      state.authSetupSuccess = `Connected to Gemini Enterprise (${proj} / ${loc}).`;
      void loadLiveModels();
    } else {
      state.authVerifiedBackend = '';
      state.authSetupError =
        state.settings?.auth?.detail ||
        'Gemini Enterprise credentials could not be verified.';
    }
  } catch (err) {
    state.authVerifiedBackend = '';
    state.authSetupError = errorText(err);
  } finally {
    state.authSetupBusy = false;
    render();
  }
}

async function refreshAuthFromDisk(): Promise<void> {
  state.authSetupOpen = true;
  state.authSetupBusy = true;
  state.authVerifiedBackend = '';
  state.authSetupError = '';
  state.authSetupSuccess = '';
  render();
  try {
    const updated = await callTool<SettingsInfo>('app_refresh_auth', {
      expected_backend: 'gemini_api',
    });
    if (updated) {
      syncSettingsToState(updated);
    } else {
      await loadSettings();
    }
    if (isAuthGreen() && state.settings?.auth?.backend === 'gemini_api') {
      state.authModifiedInSession = false;
      state.authVerifiedBackend = 'gemini_api';
      state.authSetupError = '';
      state.authSetupSuccess = 'Connected with Gemini Developer API key.';
      void loadLiveModels();
    } else {
      state.authVerifiedBackend = '';
      state.authSetupError =
        state.settings?.auth?.detail ||
        `No valid API key found in ${state.settings?.env_path || '.env'}. Save the file and click Refresh again.`;
    }
  } catch (err) {
    state.authVerifiedBackend = '';
    state.authSetupError = errorText(err);
  } finally {
    state.authSetupBusy = false;
    render();
  }
}

async function loadLiveModels(): Promise<void> {
  try {
    const res = await callTool<{ models?: ModelInfo[] }>('app_list_models');
    if (res?.models) {
      state.liveModels = res.models;
    }
  } catch {
    // Offline or unauthenticated: free-text model inputs continue working cleanly.
  }
}

async function loadMemoryGraph(): Promise<void> {
  state.graphLoading = true;
  render();
  try {
    const data = await callTool<MemoryGraphData>('app_get_memory_graph');
    state.memoryGraph = data;
  } catch (err) {
    showToast(`Failed to load memory graph: ${errorText(err)}`);
  } finally {
    state.graphLoading = false;
    render();
  }
}

async function startDigDeeper(relPath: string): Promise<void> {
  try {
    const args: Record<string, unknown> = {
      rel_path: relPath,
      thinking_level: state.digDeeperThinking || 'high',
    };
    if (state.digDeeperModel.trim()) args.model = state.digDeeperModel.trim();
    if (state.digDeeperFocus.trim()) args.focus = state.digDeeperFocus.trim();
    const res = await callTool<RunState & { target_rel_path?: string }>('app_dig_deeper', args);
    state.digDeeperResultPath = res?.target_rel_path || '';
    state.runState = {
      run_id: res?.run_id || '',
      step: 'dig_deeper',
      status: res?.status || 'running',
      message: res?.message || 'Digging deeper...',
      started_at: new Date().toISOString(),
      logs: res?.logs || [],
    };
    startRunPolling();
    showToast('Started deep dive');
  } catch (err) {
    showToast(`Dig deeper failed: ${errorText(err)}`);
  }
  render();
}

async function loadSettings(): Promise<void> {
  try {
    const s = await callTool<SettingsInfo>('app_get_settings');
    syncSettingsToState(s);
    renderSettingsBody();
  } catch (err) {
    showToast(`Settings check failed: ${errorText(err)}`);
  }
  render();
}

function hasManifest(s: SettingsInfo | null): boolean {
  if (!s) return true;
  return Boolean(s.manifest_exists);
}

function isScheduleEnabled(s: SettingsInfo | null): boolean {
  if (!s) return false;
  if (typeof s.schedule_configured === 'boolean') {
    return s.schedule_configured;
  }
  const st = (s.schedule_status || '').toLowerCase();
  if (st.includes('not installed') || st.includes('not configured')) {
    return false;
  }
  return st.includes('configured') || st.includes('installed');
}

async function setNightlySchedule(enabled: boolean): Promise<void> {
  state.scheduleBusy = true;
  render();
  try {
    const res = await callTool<SetScheduleResult>('app_set_schedule', {
      enabled,
      hour: state.scheduleHour,
      minute: state.scheduleMinute,
    });
    const nextConfigured =
      typeof res?.schedule_configured === 'boolean'
        ? res.schedule_configured
        : enabled;
    if (state.settings) {
      state.settings.schedule_configured = nextConfigured;
      state.settings.schedule_hour = state.scheduleHour;
      state.settings.schedule_minute = state.scheduleMinute;
    }
    await loadSettings();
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

async function saveSettings(overrideSkillPrompt?: string): Promise<void> {
  state.settingsSaving = true;
  renderSettingsBody();
  try {
    const skillPrompt =
      overrideSkillPrompt !== undefined ? overrideSkillPrompt : state.skillPromptCustom;
    const updated = await callTool<SettingsInfo>('app_save_settings', {
      default_model: state.settingsForm.default_model.trim(),
      nap_model: state.settingsForm.nap_model.trim(),
      default_thinking_level: state.settingsForm.default_thinking_level,
      nap_thinking_level: state.settingsForm.nap_thinking_level,
      deep_research_agent: state.settingsForm.deep_research_agent.trim(),
      projects_dir: state.settingsForm.projects_dir.trim(),
      skill_preview_prompt: skillPrompt,
    });
    if (updated) {
      syncSettingsToState(updated);
    } else {
      await loadSettings();
    }
    if (overrideSkillPrompt === undefined) {
      showToast('Settings saved and applied');
    }
  } catch (err) {
    showToast(`Save settings failed: ${errorText(err)}`);
  } finally {
    state.settingsSaving = false;
    render();
    if (overrideSkillPrompt === undefined) {
      const dlg = document.getElementById('dr-settings-dialog') as HTMLDialogElement | null;
      if (dlg && !dlg.open) {
        dlg.showModal();
      }
    }
  }
}

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

async function loadRoutine(): Promise<void> {
  let settingsErr = '';
  try {
    const [routineData, settingsData, draftsData] = await Promise.all([
      callTool<{
        pipeline?: PipelineConfig;
        run_state?: RunState;
        default_prompts?: Record<string, string>;
      }>('app_get_routine').catch((err) => {
        showToast(`Failed to load routine: ${errorText(err)}`);
        return null;
      }),
      callTool<SettingsInfo>('app_get_settings').catch((err) => {
        settingsErr = errorText(err);
        return null;
      }),
      callTool<SkillDraftsPayload>('app_list_skill_drafts').catch(() => null),
      loadLiveModels(),
    ]);
    if (routineData?.pipeline) {
      state.pipeline = routineData.pipeline;
    }
    if (routineData?.default_prompts) {
      state.defaultPrompts = routineData.default_prompts;
    }
    if (routineData?.run_state) {
      state.runState = routineData.run_state;
      if (routineData.run_state.status === 'running') {
        startRunPolling();
      }
    }
    if (settingsData) {
      state.bootError = '';
      syncSettingsToState(settingsData);
    } else if (settingsErr) {
      state.bootError = settingsErr;
    } else if (!state.settings) {
      state.bootError = 'Configuration check returned an empty response.';
    }
    if (draftsData) {
      applySkillDraftsPayload(draftsData);
    }
  } catch (err) {
    const msg = errorText(err);
    if (!state.settings) {
      state.bootError = msg;
    }
    showToast(`Failed to load routine: ${msg}`);
  }
  render();
}

function applySkillDraftsPayload(data: SkillDraftsPayload): void {
  state.skillDrafts = data.drafts || [];
  state.skillCandidates = data.candidates || [];
  state.skillPromptCustom = data.prompt || '';
  state.skillPromptDefault = data.default_prompt || '';
  state.skillPromptEditor = state.skillPromptCustom || state.skillPromptDefault;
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
  render();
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
    const res = await callTool<RunState>('app_run_step', { step: stepId });
    state.runState = {
      run_id: res?.run_id || '',
      step: res?.step || stepId,
      status: res?.status || 'running',
      message: res?.message || `Starting ${stepId}...`,
      started_at: res?.started_at || optimisticStart,
      error: undefined,
      logs: res?.logs || [],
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
    await callTool('app_cancel_run');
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

async function pollRunStatusOnce(): Promise<void> {
  try {
    const st = await callTool<RunState>('app_get_run_status');
    if (!st) return;
    const wasRunning = state.runState?.status === 'running';
    const prevStep = state.runState?.step || '';
    state.runState = st;
    if (st.status !== 'running') {
      stopRunPolling();
      if (wasRunning) {
        await loadRoutine();
        if (state.tab === 'memory') {
          await loadMemoryAndStats();
        }
      } else {
        render();
      }
      return;
    }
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

async function loadMemoryAndStats(): Promise<void> {
  state.loading = true;
  render();
  try {
    const [memRes, statsRes] = await Promise.all([
      callTool<{ cards?: CardSummary[] }>('app_list_memory', {
        kind: state.memoryKind,
        territory: state.territoryFilter,
        limit: 100,
      }),
      callTool<StatsSummary>('app_get_stats', { days: 30, harvest: false }),
    ]);
    state.cards = memRes?.cards || [];
    state.stats = statsRes || null;
  } catch (err) {
    showToast(`Failed to load memory: ${errorText(err)}`);
  } finally {
    state.loading = false;
    render();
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
    await loadMemoryAndStats();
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
    await loadMemoryAndStats();
  } catch (err) {
    showToast(`Revive failed: ${errorText(err)}`);
  }
}

async function deleteCard(relPath: string): Promise<void> {
  const isGraveyard = state.memoryKind === 'graveyard' || relPath.startsWith('graveyard/');
  try {
    await callTool('app_delete_card', { rel_path: relPath });
    if (state.selectedRelPath === relPath) {
      state.selectedRelPath = '';
      state.selectedCard = null;
    }
    state.confirmDeleteRel = '';
    showToast(isGraveyard ? 'Deleted forever' : 'Moved to graveyard');
    await loadMemoryAndStats();
  } catch (err) {
    showToast(`Delete failed: ${errorText(err)}`);
  }
}

async function deleteAllInCurrentLayer(): Promise<void> {
  const kind = state.memoryKind;
  try {
    await callTool('app_delete_all', { kind });
    state.selectedRelPath = '';
    state.selectedCard = null;
    state.confirmDeleteAllKind = '';
    showToast(kind === 'graveyard' ? 'Graveyard emptied' : `Moved all ${kind} to graveyard`);
    await loadMemoryAndStats();
  } catch (err) {
    showToast(`Delete all failed: ${errorText(err)}`);
  }
}

async function openSettings(): Promise<void> {
  const dlg = document.getElementById('dr-settings-dialog') as HTMLDialogElement | null;
  if (dlg && !dlg.open) {
    dlg.showModal();
  }
  try {
    const [s] = await Promise.all([
      callTool<SettingsInfo>('app_get_settings'),
      loadLiveModels(),
    ]);
    syncSettingsToState(s);
    render();
    const reopened = document.getElementById('dr-settings-dialog') as HTMLDialogElement | null;
    if (reopened && !reopened.open) {
      reopened.showModal();
    }
  } catch (err) {
    showToast(`Settings check failed: ${errorText(err)}`);
  }
}

// ---------------------------------------------------------------------------
// Idempotent open handler (guards ontoolinput / ontoolresult double-open race)
// ---------------------------------------------------------------------------

function applyInitialOpenArgs(args: Record<string, unknown> | undefined): void {
  const tab = typeof args?.tab === 'string' ? args.tab.toLowerCase() : '';
  const territory = typeof args?.territory === 'string' ? args.territory : '';
  const card = typeof args?.card === 'string' ? args.card : '';
  const sig = `${tab}|${territory}|${card}`;

  if (state.bootstrapped && sig === state.lastOpenSignature) {
    return;
  }
  state.lastOpenSignature = sig;
  state.bootstrapped = true;

  if (tab === 'skills') {
    state.tab = 'skills';
  } else if (tab === 'memory' || tab === 'triage' || card || territory) {
    state.tab = 'memory';
  } else if (tab === 'routine') {
    state.tab = 'routine';
  }
  if (territory) {
    state.territoryFilter = territory;
  }

  void loadRoutine();
  if (state.tab === 'memory') {
    void loadMemoryAndStats().then(() => {
      if (card) void openCard(card);
    });
  }
}

// ---------------------------------------------------------------------------
// Host Theme & ext-apps v2 wiring (register handlers BEFORE connect!)
// ---------------------------------------------------------------------------

function applyThemeContext(ctx: ReturnType<App['getHostContext']>): void {
  if (!ctx) return;
  if (ctx.theme) {
    applyDocumentTheme(ctx.theme);
    document.documentElement.dataset.theme = ctx.theme;
  }
  if (ctx.styles?.variables) {
    applyHostStyleVariables(ctx.styles.variables);
  }
}

app.addEventListener('toolinput', ({ arguments: args }) => {
  applyInitialOpenArgs(args as Record<string, unknown> | undefined);
});

app.addEventListener('toolresult', (result) => {
  const payload = extractPayload<{ tab?: string; territory?: string; card?: string }>(result);
  if (payload) {
    applyInitialOpenArgs(payload as Record<string, unknown>);
  } else if (!state.bootstrapped) {
    applyInitialOpenArgs({});
  }
});

app.addEventListener('hostcontextchanged', (ctx) => {
  applyThemeContext(ctx);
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

function render(): void {
  const root = document.getElementById('app');
  if (!root) return;

  const viewKey = `${state.settings ? 'ready' : state.bootError ? 'boot-err' : 'boot'}|${isAuthGateActive() ? 'auth' : state.tab}|${state.editingStepId}|${state.selectedRelPath}|${state.selectedDraftSlug}|${state.memoryViewMode}`;
  const prevCanvas = root.querySelector<HTMLElement>('.dr-canvas');
  const prevScrollTop = prevCanvas ? prevCanvas.scrollTop : 0;
  const sameView = state.lastViewKey === viewKey;
  state.lastViewKey = viewKey;

  const isRunning = state.runState?.status === 'running';
  const skillCount = state.skillDrafts.length + state.skillCandidates.length;
  const authReady = isAuthGreen();
  const authGate = isAuthGateActive();
  const bootingSettings = state.settings === null;

  root.innerHTML = `
    <header class="dr-header">
      <div class="dr-brand">
        ${dreamsLogoSVG('dr-sticker-halo-top')}
        <span class="dr-title">Dreams</span>
      </div>
      ${
        !bootingSettings && !authGate
          ? `
        <div class="dr-tabs" role="tablist" aria-label="Dreams sections">
          <button class="dr-tab" role="tab" data-action="tab-routine" aria-selected="${state.tab === 'routine'}">Routine</button>
          <button class="dr-tab" role="tab" data-action="tab-memory" aria-selected="${state.tab === 'memory'}">Memory</button>
          <button class="dr-tab" role="tab" data-action="tab-skills" aria-selected="${state.tab === 'skills'}">Skills${skillCount > 0 ? `<span class="dr-tab-badge">${skillCount}</span>` : ''}</button>
        </div>
        <div class="dr-header-actions">
          <button class="dr-icon-btn" data-action="refresh" aria-label="Refresh">
            ${ICON_REFRESH}
            <span class="dr-tooltip">Refresh</span>
          </button>
          <button class="dr-icon-btn" data-action="settings" aria-label="Settings">
            ${ICON_SETTINGS}
            <span class="dr-tooltip">Settings <kbd>⌘,</kbd></span>
          </button>
        </div>
      `
          : authReady && !state.authModifiedInSession
            ? `
        <div class="dr-header-actions">
          <button class="dr-btn" data-action="close-auth-setup">Back</button>
        </div>
      `
            : `<div></div>`
      }
    </header>

    ${bootingSettings || authGate ? '' : renderStrip(isRunning)}

    <main class="dr-canvas ${!bootingSettings && !authGate && state.tab === 'memory' && !state.selectedRelPath && state.memoryViewMode !== 'list' ? 'is-graph' : ''}">
      ${
        bootingSettings
          ? state.bootError
            ? renderBootErrorScreen()
            : `<div class="dr-empty">Checking configuration...</div>`
          : authGate
            ? renderAuthSetupScreen()
            : state.tab === 'routine'
              ? renderRoutineTab(isRunning)
              : state.tab === 'memory'
                ? renderMemoryTab()
                : renderSkillsTab()
      }
    </main>

    ${bootingSettings || authGate ? '' : renderSelectionBar()}

    <datalist id="dr-model-list">
      ${state.liveModels
        .map(
          (m) =>
            `<option value="${esc(m.id)}">${esc(m.display_name || m.id)}</option>`,
        )
        .join('')}
    </datalist>

    <dialog id="dr-settings-dialog" class="dr-dialog" closedby="any">
      <div class="dr-dialog-head">
        <div class="dr-brand">
          ${dreamsLogoSVG('dr-sticker-halo-settings')}
          <strong>Settings</strong>
        </div>
        <button class="dr-icon-btn" data-action="close-settings" aria-label="Close settings">
          ${ICON_CLOSE}
        </button>
      </div>
      <div id="dr-settings-body" class="dr-dialog-body"></div>
      <div class="dr-dialog-foot">
        <button class="dr-btn dr-btn-primary" data-action="save-settings" ${state.settingsSaving ? 'disabled' : ''}>
          ${state.settingsSaving ? 'Saving...' : 'Save'}
        </button>
      </div>
    </dialog>

    ${state.toast ? `<div class="dr-toast" role="status">${esc(state.toast)}</div>` : ''}
  `;

  renderSettingsBody();
  bindEvents(root);

  if (sameView && prevScrollTop > 0) {
    const nextCanvas = root.querySelector<HTMLElement>('.dr-canvas');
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
          <button class="dr-btn dr-btn-danger" data-action="cancel-run">Cancel</button>
        </div>
      </div>
    `;
  }

  if (state.tab === 'skills') {
    return '';
  }

  if (state.tab === 'memory' && state.selectedRelPath) {
    return '';
  }

  const kinds: Array<{ id: MemoryKind; icon: string; label: string }> = [
    { id: 'atlas', icon: ICON_ATLAS, label: 'Atlas' },
    { id: 'episodes', icon: ICON_EPISODES, label: 'Episodes' },
    { id: 'insights', icon: ICON_INSIGHTS, label: 'Insights' },
    { id: 'graveyard', icon: ICON_GRAVEYARD, label: 'Graveyard' },
  ];
  const isGraveyard = state.memoryKind === 'graveyard';
  const confirmingAll = state.confirmDeleteAllKind === state.memoryKind;
  const deleteAllLabel = isGraveyard
    ? confirmingAll
      ? 'Confirm empty?'
      : 'Empty graveyard'
    : confirmingAll
      ? 'Confirm move all?'
      : 'Move all to graveyard';

  const viewSwitcher = `
    <div class="dr-tabs" role="tablist" aria-label="Memory view mode">
      <button class="dr-tab" role="tab" data-action="view-mode" data-mode="list" aria-selected="${state.memoryViewMode === 'list'}">List</button>
      <button class="dr-tab" role="tab" data-action="view-mode" data-mode="garden" aria-selected="${state.memoryViewMode === 'garden'}">Tree</button>
      <button class="dr-tab" role="tab" data-action="view-mode" data-mode="cosmos" aria-selected="${state.memoryViewMode === 'cosmos'}">Cosmos</button>
    </div>
  `;

  if (state.memoryViewMode !== 'list') {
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
        ${kinds
          .map(
            (k) =>
              `<button class="dr-chip" data-action="kind" data-kind="${k.id}" aria-pressed="${state.memoryKind === k.id}">${k.icon} ${k.label}</button>`,
          )
          .join('')}
      </div>
      <div class="dr-filter-group">
        <input class="dr-search" type="search" id="dr-memory-search" placeholder="Filter cards..." value="${esc(state.memoryFilter)}" />
        ${
          state.cards.length > 0
            ? `<button class="dr-btn ${confirmingAll ? 'dr-btn-danger' : ''}" data-action="delete-all">${esc(deleteAllLabel)}</button>`
            : ''
        }
      </div>
    </div>
  `;
}

function renderBootErrorScreen(): string {
  return `
    <div class="dr-auth-wrap">
      <section class="dr-card dr-auth-card" aria-label="Configuration error">
        <div class="dr-auth-head">
          ${dreamsLogoSVG('dr-sticker-halo-auth')}
          <div>
            <h2 class="dr-auth-title">Could not load configuration</h2>
            <p class="dr-card-desc">Dreams could not reach the local settings service.</p>
          </div>
        </div>
        <div class="dr-auth-error" role="alert">${esc(state.bootError)}</div>
        <div class="dr-auth-actions">
          <button type="button" class="dr-btn dr-btn-primary" data-action="retry-boot">Retry</button>
        </div>
      </section>
    </div>
  `;
}

function renderAuthSetupScreen(): string {
  const mode = state.authSetupMode;
  const envPath =
    state.settings?.env_path || '~/.gemini/antigravity/plugin_data/dreams/.env';
  const busy = state.authSetupBusy;
  const enterpriseDirty = isEnterpriseDirty();
  const canContinueEnterprise =
    state.authVerifiedBackend === 'gemini_enterprise' && !busy && !enterpriseDirty;
  const canContinueApiKey = state.authVerifiedBackend === 'gemini_api' && !busy;

  return `
    <div class="dr-auth-wrap">
      <section class="dr-card dr-auth-card" aria-label="Configure AI support">
        <div class="dr-auth-head">
          ${dreamsLogoSVG('dr-sticker-halo-auth')}
          <div>
            <h2 class="dr-auth-title">Configure AI support</h2>
            <p class="dr-card-desc">Choose how Dreams connects to Gemini.</p>
          </div>
        </div>

        <div class="dr-tabs dr-auth-switcher" role="tablist" aria-label="Authentication method">
          <button
            class="dr-tab"
            type="button"
            role="tab"
            data-action="auth-mode"
            data-mode="enterprise"
            aria-selected="${mode === 'enterprise'}"
            ${busy ? 'disabled' : ''}
          >Gemini Enterprise / Vertex AI</button>
          <button
            class="dr-tab"
            type="button"
            role="tab"
            data-action="auth-mode"
            data-mode="api_key"
            aria-selected="${mode === 'api_key'}"
            ${busy ? 'disabled' : ''}
          >API Key</button>
        </div>

        ${
          mode === 'enterprise'
            ? `
          <div class="dr-auth-body">
            <div class="dr-field">
              <label class="dr-field-label" for="dr-auth-project">Google Cloud Project ID</label>
              <input
                id="dr-auth-project"
                class="dr-input"
                type="text"
                placeholder="my-gcp-project"
                value="${esc(state.authSetupProject)}"
                ${busy ? 'disabled' : ''}
              />
            </div>
            <div class="dr-field">
              <label class="dr-field-label" for="dr-auth-location">Location</label>
              <input
                id="dr-auth-location"
                class="dr-input"
                type="text"
                placeholder="global"
                value="${esc(state.authSetupLocation)}"
                ${busy ? 'disabled' : ''}
              />
            </div>
            <p class="dr-card-desc">Uses Google Cloud Application Default Credentials. If not signed in, run <code>gcloud auth application-default login</code> in your terminal.</p>
            ${
              state.authSetupError
                ? `<div id="dr-auth-status-banner" class="dr-auth-error" role="alert">${esc(state.authSetupError)}</div>`
                : state.authSetupSuccess
                  ? `<div id="dr-auth-status-banner" class="dr-auth-success" role="status">${esc(state.authSetupSuccess)}</div>`
                  : ''
            }
            <p id="dr-auth-dirty-hint" class="dr-auth-hint"${enterpriseDirty ? '' : ' hidden'}>Save your changes before testing.</p>
            <div class="dr-auth-actions">
              <button
                type="button"
                class="dr-btn dr-btn-primary"
                data-action="save-enterprise-auth"
                ${busy ? 'disabled' : ''}
              >Save</button>
              <button
                id="dr-auth-test"
                type="button"
                class="dr-btn"
                data-action="test-enterprise-auth"
                ${busy || enterpriseDirty ? 'disabled' : ''}
              >Test</button>
              <button
                id="dr-auth-continue"
                type="button"
                class="dr-btn"
                data-action="continue-auth-setup"
                ${canContinueEnterprise ? '' : 'disabled'}
              >Continue</button>
            </div>
          </div>
        `
            : `
          <div class="dr-auth-body">
            <p class="dr-card-desc">Add your Gemini API key to this file, then click Refresh:</p>
            <div class="dr-auth-path-row">
              <code class="dr-auth-path">${esc(envPath)}</code>
              <button type="button" class="dr-btn" data-action="copy-env-path">Copy path</button>
            </div>
            <pre class="dr-auth-snippet">GOOGLE_GENAI_USE_ENTERPRISE=false
GEMINI_API_KEY=your-api-key</pre>
            ${
              state.authSetupError
                ? `<div id="dr-auth-status-banner" class="dr-auth-error" role="alert">${esc(state.authSetupError)}</div>`
                : state.authSetupSuccess
                  ? `<div id="dr-auth-status-banner" class="dr-auth-success" role="status">${esc(state.authSetupSuccess)}</div>`
                  : ''
            }
            <div class="dr-auth-actions">
              <button
                type="button"
                class="dr-btn dr-btn-primary"
                data-action="refresh-auth"
                ${busy ? 'disabled' : ''}
              >${busy ? 'Checking...' : 'Refresh'}</button>
              <button
                id="dr-auth-continue"
                type="button"
                class="dr-btn"
                data-action="continue-auth-setup"
                ${canContinueApiKey ? '' : 'disabled'}
              >Continue</button>
            </div>
          </div>
        `
        }
      </section>
    </div>
  `;
}

function renderOnboardingBanner(isRunning: boolean): string {
  const s = state.settings;
  if (!s) return '';
  if (!isAuthGreen()) return '';
  if (hasManifest(s)) return '';

  return `
    <section class="dr-card dr-onboarding">
      <div class="dr-card-head">
        <div>
          <h3 class="dr-card-title">Initialize your memory bundle</h3>
          <p class="dr-card-desc">Run an initial nap to map recent sessions and build your first project atlas.</p>
        </div>
        <button class="dr-btn dr-btn-primary" data-action="run-nap" ${isRunning ? 'disabled' : ''}>Run initial nap</button>
      </div>
    </section>
  `;
}

function renderNightlyScheduleBar(isRunning: boolean): string {
  const s = state.settings;
  const scheduled = isScheduleEnabled(s);
  const statusLabel = scheduled ? 'Scheduled' : 'Off';
  const timeVal = `${pad2(state.scheduleHour)}:${pad2(state.scheduleMinute)}`;

  return `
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
        ${scheduled ? `<button class="dr-btn" data-action="apply-schedule-time" ${state.scheduleBusy ? 'disabled' : ''}>Save time</button>` : ''}
        <span class="dr-pill ${scheduled ? 'dr-pill-ok' : ''}">${esc(statusLabel)}</span>
      </div>
      <button class="dr-btn dr-btn-primary" data-action="run-all" ${isRunning ? 'disabled' : ''}>Run routine</button>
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
      <!-- Diamond 1: Local Memory -->
      <section class="dr-diamond-frame d1" aria-label="Diamond 1 Local Memory">
        <div class="dr-diamond-head">
          <span class="dr-diamond-tag">Diamond 1 · Local Memory</span>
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

      <!-- Diamond 2: Open-Box Research -->
      <section class="dr-diamond-frame d2" aria-label="Diamond 2 Open-Box Research">
        <div class="dr-diamond-head">
          <span class="dr-diamond-tag">Diamond 2 · Open-Box Research</span>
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
      <button class="dr-btn dr-split-back" data-action="back-to-routine">← Back to Routine</button>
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
  if (!state.pipeline) {
    return `<div class="dr-empty">Loading routine schedule...</div>`;
  }
  if (state.editingStepId && stepById(state.editingStepId)) {
    return renderStageEditorPage(isRunning);
  }
  const showLogs = isRunning || Boolean(state.runState?.logs && state.runState.logs.length > 0);
  return `
    ${renderOnboardingBanner(isRunning)}
    ${renderNightlyScheduleBar(isRunning)}
    ${renderDoubleDiamondDiagram(isRunning)}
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

  if (state.memoryViewMode !== 'list') {
    if (state.graphLoading || !state.memoryGraph) {
      const label = state.memoryViewMode === 'garden' ? 'tree' : 'cosmos';
      return `<div class="dr-empty">Loading ${label} view...</div>`;
    }
    const isTree = state.memoryViewMode === 'garden';
    const svgHtml = isTree
      ? renderGardenGraph(state.memoryGraph)
      : renderCosmosGraph(state.memoryGraph);
    return `<div id="dr-graph-host" class="dr-graph-host ${isTree ? 'is-tree' : 'is-cosmos'}">${svgHtml}</div>`;
  }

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

  const listHtml = state.loading
    ? `<div class="dr-empty">Loading cards...</div>`
    : filtered.length === 0
      ? `<div class="dr-empty">No ${esc(state.memoryKind)} cards found.</div>`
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
              const scorePill =
                typeof c.score === 'number' && c.score > 0
                  ? `<span class="dr-pill ${c.promotion_eligible ? 'dr-pill-ok' : ''}">${c.score} pts</span>`
                  : '';
              const promoPill = c.promotion_eligible
                ? `<span class="dr-pill dr-pill-warn">Promotion ready</span>`
                : '';
              const reviveBtn =
                state.memoryKind === 'graveyard'
                  ? `<button class="dr-btn" data-action="revive" data-slug="${esc(c.slug)}">Revive</button>`
                  : '';
              const isGraveyardCard = state.memoryKind === 'graveyard' || c.rel_path.startsWith('graveyard/');
              const confirmingDel = state.confirmDeleteRel === c.rel_path;
              const deleteBtn = isGraveyardCard
                ? `<button class="dr-btn ${confirmingDel ? 'dr-btn-danger' : ''}" data-action="delete-card" data-rel="${esc(c.rel_path)}">${confirmingDel ? 'Confirm delete?' : 'Delete forever'}</button>`
                : `<button class="dr-btn" data-action="delete-card" data-rel="${esc(c.rel_path)}">Delete</button>`;
              const isSelected = state.selectedCardPaths.includes(c.rel_path);
              const isOpen = state.selectedRelPath === c.rel_path;
              const checkboxHtml = `<input type="checkbox" class="dr-card-check" data-action="toggle-select-card" data-rel="${esc(c.rel_path)}" ${isSelected ? 'checked' : ''} aria-label="Select ${esc(c.title || c.slug)}" style="margin-right:6px;accent-color:var(--dr-accent);cursor:pointer;flex-shrink:0;" />`;
              return `
                <div class="dr-list-item ${isSelected ? 'is-selected' : ''} ${isOpen ? 'selected' : ''}" data-action="select-card" data-rel="${esc(c.rel_path)}" role="button" tabindex="0">
                  <div class="dr-item-top">
                    <div class="dr-filter-group" style="gap:4px;align-items:flex-start;">
                      ${checkboxHtml}
                      <strong>${esc(c.title || c.slug)}</strong>
                    </div>
                    <div class="dr-filter-group">
                      ${originPill}
                      ${scorePill}
                      ${promoPill}
                      ${reviveBtn}
                      ${deleteBtn}
                    </div>
                  </div>
                  ${c.description ? `<div class="dr-card-desc">${esc(c.description)}</div>` : ''}
                  <div class="dr-item-meta">
                    ${(c.territories || []).map((t) => `<span class="dr-pill">${esc(t)}</span>`).join('')}
                  </div>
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
        <span class="dr-help-wrap">
          <button type="button" class="dr-help-badge" aria-label="About ${esc(label)}">?</button>
          <span class="dr-help-pop" role="tooltip">${esc(helpText)}</span>
        </span>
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
  const backLabel = state.tab === 'skills' ? '← Back to Skills' : '← Back to Memory';
  const backBar = `
    <div class="dr-stage-backbar">
      <button class="dr-btn dr-split-back" data-action="close-detail">${backLabel}</button>
      <span class="dr-days-mini"><code>${esc(state.selectedRelPath)}</code></span>
    </div>
  `;

  if (state.cardLoading || !state.selectedCard || state.selectedCard.rel_path !== state.selectedRelPath) {
    return `${backBar}<section class="dr-card"><div class="dr-empty">Loading card...</div></section>`;
  }

  const card = state.selectedCard;
  const slug = summary?.slug || card.slug || '';
  const isInsight = summary?.kind === 'insights' || card.rel_path.startsWith('insights/');
  const isDiscovery = isInsight && ((summary?.origin || String(card.meta?.origin || '')).toLowerCase() === 'external');
  const isGraveyardCard = state.memoryKind === 'graveyard' || card.rel_path.startsWith('graveyard/');
  const isSkillCandidate = state.skillCandidates.some((c) => c.slug === slug);
  const showSkillCta = isInsight && Boolean(summary?.promotion_eligible || isSkillCandidate);
  const existingDraft = state.skillDrafts.find((d) => d.slug === slug);
  const drafting = state.skillDraftLoadingSlug === slug;
  const confirmingDel = state.confirmDeleteRel === card.rel_path;

  const reviveBtn = isGraveyardCard && slug
    ? `<button class="dr-btn" data-action="revive" data-slug="${esc(slug)}">Revive</button>`
    : '';
  const deleteBtn = isGraveyardCard
    ? `<button class="dr-btn ${confirmingDel ? 'dr-btn-danger' : ''}" data-action="delete-card" data-rel="${esc(card.rel_path)}">${confirmingDel ? 'Confirm delete?' : 'Delete forever'}</button>`
    : `<button class="dr-btn" data-action="delete-card" data-rel="${esc(card.rel_path)}">Delete</button>`;

  const isRunning = state.runState?.status === 'running';
  const digRunning = isRunning && state.runState?.step === 'dig_deeper';

  return `
    ${backBar}
    <article class="dr-card">
      <div class="dr-card-head">
        <div>
          <div class="dr-filter-group" style="margin-bottom:2px;">
            <h3 class="dr-card-title">${esc(card.title || summary?.title || card.rel_path)}</h3>
            ${isDiscovery ? `<span class="dr-pill dr-pill-insight">${ICON_INSIGHTS} Insight</span>` : ''}
            ${typeof summary?.score === 'number' && summary.score > 0 ? `<span class="dr-pill ${summary.promotion_eligible ? 'dr-pill-ok' : ''}">${summary.score} pts</span>` : ''}
          </div>
          ${summary?.description ? `<p class="dr-card-desc">${esc(summary.description)}</p>` : ''}
        </div>
        <div class="dr-filter-group">
          <button class="dr-btn" data-action="copy-card-md">Copy Markdown</button>
          <button class="dr-btn" data-action="toggle-dig-deeper">${state.digDeeperOpen ? 'Hide deep dive' : 'Dig deeper'}</button>
          ${reviveBtn}
          ${
            showSkillCta
              ? existingDraft
                ? `<button class="dr-btn dr-btn-primary" data-action="view-skill-draft" data-slug="${esc(slug)}">View skill draft</button>`
                : `<button class="dr-btn dr-btn-primary" data-action="draft-skill-from-memory" data-slug="${esc(slug)}" ${drafting ? 'disabled' : ''}>${drafting ? 'Drafting...' : 'Draft skill'}</button>`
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
                     ? `<button class="dr-btn" data-action="open-dig-result" data-rel="${esc(state.digDeeperResultPath)}">Open new insight</button>`
                     : `<span class="dr-card-desc">Grounded web research saved to <code>insights/</code>.</span>`
                 }
                 <div class="dr-filter-group">
                   ${digRunning ? `<button class="dr-btn dr-btn-danger" data-action="cancel-run">Cancel</button>` : ''}
                   <button class="dr-btn dr-btn-primary" data-action="start-dig-deeper" data-rel="${esc(card.rel_path)}" ${isRunning ? 'disabled' : ''}>${digRunning ? 'Digging...' : 'Start deep dive'}</button>
                 </div>
               </div>
               ${digRunning || (state.runState?.step === 'dig_deeper' && (state.runState?.logs?.length ?? 0) > 0) ? renderLiveLogsSection(digRunning) : ''}
             </section>`
          : ''
      }

      <div class="dr-md">${renderMarkdown((card.body || card.raw || '').replace(/^\s*#\s+[^\n]+\n+/, ''))}</div>
    </article>
  `;
}

function renderSkillDraftScreen(d: SkillDraft): string {
  const busy = state.skillDraftLoadingSlug === d.slug;

  return `
    <div class="dr-stage-backbar">
      <button class="dr-btn dr-split-back" data-action="back-to-skills">← Back to Skills</button>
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
      ? `<div class="dr-empty">No promotion-ready insights waiting for a draft.</div>`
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
    state.tab !== 'memory' ||
    state.selectedRelPath ||
    state.memoryViewMode !== 'list' ||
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
               <button class="dr-btn dr-btn-primary" data-action="run-combine" ${state.combineRunning ? 'disabled' : ''}>${state.combineRunning ? 'Combining...' : `Combine (${selectedInsights.length})`}</button>`
            : ''
        }
        <button class="dr-btn" data-action="clear-selection" ${state.combineRunning ? 'disabled' : ''}>Clear</button>
      </div>
    </div>
  `;
}

function renderSettingsBody(): void {
  const body = document.getElementById('dr-settings-body');
  if (!body) return;
  const s = state.settings;
  if (!s) {
    body.innerHTML = `<div class="dr-empty">Checking runtime configuration...</div>`;
    return;
  }
  const authOk = Boolean(s.auth?.configured);
  const f = state.settingsForm;
  const backendLabel =
    s.auth?.backend === 'gemini_enterprise'
      ? 'Gemini Enterprise'
      : s.auth?.backend === 'gemini_api'
        ? 'Gemini Developer API'
        : 'Not configured';

  body.innerHTML = `
    <div class="dr-kv">
      <div class="dr-item-top">
        <span class="dr-kv-label">AI Authentication</span>
        <span class="dr-pill ${authOk ? 'dr-pill-ok' : 'dr-pill-err'}">
          ${authOk ? esc(backendLabel) : 'Not configured'}
        </span>
      </div>
      <span class="dr-card-desc">${
        authOk ? esc(s.auth?.detail || backendLabel) : 'Not configured.'
      }</span>
      <div style="margin-top:6px;">
        <button type="button" id="dr-open-auth-setup" class="dr-btn">Configure AI support</button>
      </div>
    </div>

    <div class="dr-field-row">
      <div class="dr-field">
        <label class="dr-field-label" for="dr-cfg-default-model">Default Model</label>
        <input id="dr-cfg-default-model" class="dr-input" type="text" list="dr-model-list" placeholder="gemini-4-neon" value="${esc(f.default_model)}" />
      </div>
      <div class="dr-field">
        <label class="dr-field-label" for="dr-cfg-default-thinking">Default Thinking Level</label>
        <select id="dr-cfg-default-thinking" class="dr-input">
          ${THINKING_LEVELS.map(
            (tl) => `<option value="${tl.value}" ${f.default_thinking_level === tl.value ? 'selected' : ''}>${tl.label}</option>`,
          ).join('')}
        </select>
      </div>
    </div>

    <div class="dr-field-row">
      <div class="dr-field">
        <label class="dr-field-label" for="dr-cfg-nap-model">Nap Model</label>
        <input id="dr-cfg-nap-model" class="dr-input" type="text" list="dr-model-list" placeholder="gemini-4-hydrogen" value="${esc(f.nap_model)}" />
      </div>
      <div class="dr-field">
        <label class="dr-field-label" for="dr-cfg-nap-thinking">Nap Thinking Level</label>
        <select id="dr-cfg-nap-thinking" class="dr-input">
          ${THINKING_LEVELS.map(
            (tl) => `<option value="${tl.value}" ${f.nap_thinking_level === tl.value ? 'selected' : ''}>${tl.label}</option>`,
          ).join('')}
        </select>
      </div>
    </div>

    <div class="dr-field">
      <label class="dr-field-label" for="dr-cfg-dr-agent">Deep Research Agent</label>
      <input id="dr-cfg-dr-agent" class="dr-input" type="text" placeholder="deep-research-preview-04-2026" value="${esc(f.deep_research_agent)}" />
    </div>

    <div class="dr-field">
      <label class="dr-field-label" for="dr-cfg-projects-dir">Projects folder</label>
      <input id="dr-cfg-projects-dir" class="dr-input" type="text" placeholder="/Users/you/projects" value="${esc(f.projects_dir)}" />
      <span class="dr-card-desc">Root folder containing your local code repositories, e.g. /Users/you/projects. Shown as the trunk in Memory Tree.</span>
    </div>

    <div class="dr-kv">
      <span class="dr-kv-label">Local storage</span>
      <span class="dr-kv-val">${esc(s.okf_dir || '')}</span>
      <span class="dr-card-desc">Sessions: ${esc(s.brain_dir || '')}</span>
    </div>
  `;

  body.querySelector<HTMLButtonElement>('#dr-open-auth-setup')?.addEventListener('click', () => {
    openAuthSetupScreen();
  });
  body.querySelector<HTMLInputElement>('#dr-cfg-default-model')?.addEventListener('input', (ev) => {
    state.settingsForm.default_model = (ev.currentTarget as HTMLInputElement).value;
  });
  body.querySelector<HTMLSelectElement>('#dr-cfg-default-thinking')?.addEventListener('change', (ev) => {
    state.settingsForm.default_thinking_level = (ev.currentTarget as HTMLSelectElement).value;
  });
  body.querySelector<HTMLInputElement>('#dr-cfg-nap-model')?.addEventListener('input', (ev) => {
    state.settingsForm.nap_model = (ev.currentTarget as HTMLInputElement).value;
  });
  body.querySelector<HTMLSelectElement>('#dr-cfg-nap-thinking')?.addEventListener('change', (ev) => {
    state.settingsForm.nap_thinking_level = (ev.currentTarget as HTMLSelectElement).value;
  });
  body.querySelector<HTMLInputElement>('#dr-cfg-dr-agent')?.addEventListener('input', (ev) => {
    state.settingsForm.deep_research_agent = (ev.currentTarget as HTMLInputElement).value;
  });
  body.querySelector<HTMLInputElement>('#dr-cfg-projects-dir')?.addEventListener('input', (ev) => {
    state.settingsForm.projects_dir = (ev.currentTarget as HTMLInputElement).value;
  });
}

// ---------------------------------------------------------------------------
// Event Binding
// ---------------------------------------------------------------------------

function bindEvents(root: HTMLElement): void {
  root.querySelector('[data-action="retry-boot"]')?.addEventListener('click', () => {
    state.bootError = '';
    render();
    void loadRoutine();
  });
  root.querySelectorAll<HTMLButtonElement>('[data-action="auth-mode"]').forEach((el) => {
    el.addEventListener('click', () => {
      const m = el.dataset.mode === 'api_key' ? 'api_key' : 'enterprise';
      state.authSetupMode = m;
      state.authVerifiedBackend = '';
      state.authSetupError = '';
      state.authSetupSuccess = '';
      render();
    });
  });
  root.querySelector<HTMLInputElement>('#dr-auth-project')?.addEventListener('input', (ev) => {
    state.authSetupProject = (ev.currentTarget as HTMLInputElement).value;
    syncEnterpriseAuthInputsDOM(root);
  });
  root.querySelector<HTMLInputElement>('#dr-auth-location')?.addEventListener('input', (ev) => {
    state.authSetupLocation = (ev.currentTarget as HTMLInputElement).value;
    syncEnterpriseAuthInputsDOM(root);
  });
  root.querySelector('[data-action="save-enterprise-auth"]')?.addEventListener('click', () => {
    void saveEnterpriseAuth();
  });
  root.querySelector('[data-action="test-enterprise-auth"]')?.addEventListener('click', () => {
    void testEnterpriseAuth();
  });
  root.querySelector('[data-action="refresh-auth"]')?.addEventListener('click', () => {
    void refreshAuthFromDisk();
  });
  root.querySelector('[data-action="close-auth-setup"]')?.addEventListener('click', () => {
    if (isAuthGreen() && !state.authModifiedInSession) {
      state.authSetupOpen = false;
      state.authVerifiedBackend = '';
      state.authSetupError = '';
      state.authSetupSuccess = '';
      render();
    }
  });
  root.querySelector('[data-action="continue-auth-setup"]')?.addEventListener('click', () => {
    const activeBackend = state.authSetupMode === 'enterprise' ? 'gemini_enterprise' : 'gemini_api';
    if (state.authVerifiedBackend === activeBackend && isAuthGreen() && !isEnterpriseDirty()) {
      state.authSetupOpen = false;
      state.authVerifiedBackend = '';
      state.authModifiedInSession = false;
      state.authSetupError = '';
      state.authSetupSuccess = '';
      render();
    }
  });
  root.querySelector('[data-action="copy-env-path"]')?.addEventListener('click', () => {
    const p = state.settings?.env_path || '~/.gemini/antigravity/plugin_data/dreams/.env';
    void navigator.clipboard
      .writeText(p)
      .then(() => showToast('Copied path'))
      .catch(() => showToast('Copy failed'));
  });

  root.querySelector('[data-action="tab-routine"]')?.addEventListener('click', () => {
    state.tab = 'routine';
    render();
    void loadRoutine();
  });
  root.querySelector('[data-action="tab-memory"]')?.addEventListener('click', () => {
    if (state.tab !== 'memory') {
      state.selectedRelPath = '';
      state.selectedCard = null;
    }
    state.tab = 'memory';
    render();
    void loadMemoryAndStats();
    void loadSkillDrafts();
  });
  root.querySelector('[data-action="tab-skills"]')?.addEventListener('click', () => {
    if (state.tab !== 'skills') {
      state.selectedRelPath = '';
      state.selectedCard = null;
    }
    state.tab = 'skills';
    render();
    void loadSkillDrafts();
  });
  root.querySelector('[data-action="refresh"]')?.addEventListener('click', () => {
    if (state.tab === 'routine') void loadRoutine();
    else if (state.tab === 'memory') {
      if (state.memoryViewMode !== 'list') void loadMemoryGraph();
      else void loadMemoryAndStats();
      void loadSkillDrafts();
    } else void loadSkillDrafts();
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="view-mode"]').forEach((el) => {
    el.addEventListener('click', () => {
      const mode = (el.dataset.mode as MemoryViewMode) || 'list';
      state.memoryViewMode = mode;
      state.selectedRelPath = '';
      state.selectedCard = null;
      render();
      if (mode !== 'list') {
        void loadMemoryGraph();
      } else {
        void loadMemoryAndStats();
      }
    });
  });

  const graphHost = root.querySelector<HTMLElement>('#dr-graph-host');
  if (graphHost) {
    attachGraphInteractions(graphHost, (kind, id) => {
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
  root.querySelector('[data-action="settings"]')?.addEventListener('click', () => {
    void openSettings();
  });
  const settingsDialog = document.getElementById('dr-settings-dialog') as HTMLDialogElement | null;
  if (settingsDialog && !('closedBy' in HTMLDialogElement.prototype)) {
    settingsDialog.addEventListener('click', (ev) => {
      if (ev.target === settingsDialog) settingsDialog.close();
    });
  }
  root.querySelector('[data-action="close-settings"]')?.addEventListener('click', () => {
    settingsDialog?.close();
  });
  root.querySelector('[data-action="save-settings"]')?.addEventListener('click', () => {
    void saveSettings();
  });

  root.querySelector('[data-action="run-all"]')?.addEventListener('click', () => {
    void runStep('all');
  });
  root.querySelector('[data-action="run-nap"]')?.addEventListener('click', () => {
    void runStep('nap');
  });
  root.querySelector('[data-action="refresh-settings"]')?.addEventListener('click', () => {
    void loadSettings();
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

  root.querySelectorAll<HTMLButtonElement>('[data-action="kind"]').forEach((el) => {
    el.addEventListener('click', () => {
      state.memoryKind = (el.dataset.kind as MemoryKind) || 'atlas';
      state.selectedCard = null;
      state.selectedRelPath = '';
      state.selectedCardPaths = [];
      state.confirmDeleteRel = '';
      state.confirmDeleteAllKind = '';
      void loadMemoryAndStats();
    });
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
    if (state.confirmDeleteAllKind === state.memoryKind) {
      void deleteAllInCurrentLayer();
    } else {
      state.confirmDeleteAllKind = state.memoryKind;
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
    el.addEventListener('click', (ev) => {
      if ((ev.target as HTMLElement)?.closest('[data-action="revive"], [data-action="delete-card"], [data-action="toggle-select-card"]')) return;
      const rel = el.dataset.rel;
      if (rel) void openCard(rel);
    });
  });

  root.querySelectorAll<HTMLButtonElement>('[data-action="delete-card"]').forEach((el) => {
    el.addEventListener('click', (ev) => {
      ev.stopPropagation();
      const rel = el.dataset.rel || '';
      if (!rel) return;
      const isGraveyardCard = state.memoryKind === 'graveyard' || rel.startsWith('graveyard/');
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
    state.selectedCard = null;
    state.selectedRelPath = '';
    state.digDeeperOpen = false;
    state.digDeeperResultPath = '';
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

// Global keyboard shortcut: Cmd+, / Ctrl+, opens Settings
window.addEventListener('keydown', (ev) => {
  if ((ev.metaKey || ev.ctrlKey) && ev.key === ',') {
    if (!isAuthGreen()) return;
    ev.preventDefault();
    void openSettings();
  }
});

// ---------------------------------------------------------------------------
// Boot
// ---------------------------------------------------------------------------

async function boot(): Promise<void> {
  render();
  try {
    await app.connect();
    applyThemeContext(app.getHostContext());
    if (!state.bootstrapped) {
      applyInitialOpenArgs({});
    }
  } catch (err) {
    state.bootError = `Host connection unavailable: ${errorText(err)}`;
    showToast(state.bootError);
  }
  render();
}

void boot();
