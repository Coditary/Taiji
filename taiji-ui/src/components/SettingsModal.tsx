import { useEffect, useMemo, useState } from 'react';
import type {
  ApplyWebSettingsRequest,
  EffectivePolicy,
  PermissionRule,
  ProviderModelOption,
  WebSettings,
} from '../types/protocol';
import { api } from '../lib/api';
import { webSettingsToDraft } from '../lib/settingsDraft';
import { SettingsStringList } from './SettingsStringList';
import { UsersSettingsTab } from './UsersSettingsTab';
import { LookPreviewPane } from './LookPreviewPane';
import { PREVIEW_ZONE_META, type PreviewZone } from '../lib/lookPreviewZones';

type Tab = 'general' | 'model' | 'agent' | 'tools' | 'appearance' | 'audio' | 'shortcuts' | 'users';

interface SettingsModalProps {
  surface?: 'personal' | 'project';
  projectRoot: string;
  sessionId: string;
  isAdmin?: boolean;
  effectivePolicy?: EffectivePolicy;
  onClose: () => void;
  onApplied: () => void;
}

const BASE_TABS: { id: Tab; label: string }[] = [
  { id: 'general', label: 'General & Chat' },
  { id: 'model', label: 'Model' },
  { id: 'agent', label: 'Agent & Behaviour' },
  { id: 'tools', label: 'Tools & Skills' },
  { id: 'appearance', label: 'Appearance' },
  { id: 'audio', label: 'Audio & Speech' },
  { id: 'shortcuts', label: 'Keyboard Shortcuts' },
];

export function SettingsModal({
  surface = 'personal',
  projectRoot,
  sessionId,
  isAdmin = true,
  effectivePolicy,
  onClose,
  onApplied,
}: SettingsModalProps) {
  const hasSession = Boolean(projectRoot && sessionId);
  const [settings, setSettings] = useState<WebSettings | null>(null);
  const activePolicy = effectivePolicy ?? settings?.effective_policy;
  const sp = activePolicy?.settings_policy;
  const res = activePolicy?.resources;

  const canEditModel =
    isAdmin ||
    Boolean(
      (sp?.provider_allow?.length ?? 0) > 0 ||
        (sp?.model_allow?.length ?? 0) > 0 ||
        (sp?.max_tokens ?? 0) > 0 ||
        (sp?.max_context_window ?? 0) > 0 ||
        sp?.temperature_min != null ||
        sp?.temperature_max != null ||
        sp?.allow_thinking_level,
    );
  const canEditAgent =
    isAdmin ||
    Boolean(
      (sp?.max_steps ?? 0) > 0 ||
        (sp?.max_auto_compact_pct ?? 0) > 0 ||
        sp?.allow_memory_toggle ||
        sp?.allow_decisions_toggle ||
        sp?.allow_council_toggle ||
        activePolicy?.capabilities?.chats?.use_council ||
        sp?.allow_system_prompt_extra,
    );
  const canEditTools =
    isAdmin ||
    Boolean(
      (res?.mcp_servers?.allow?.length ?? 0) > 0 ||
        (res?.builtin_tools?.allow?.length ?? 0) > 0 ||
        (res?.builtin_tools?.ask?.length ?? 0) > 0 ||
        (res?.skills_allow?.length ?? 0) > 0,
    );

  const tabs = useMemo(() => {
    if (surface === 'personal') {
      const list: { id: Tab; label: string }[] = [
        { id: 'appearance', label: 'Appearance' },
        { id: 'audio', label: 'Audio & Speech' },
        { id: 'shortcuts', label: 'Keyboard Shortcuts' },
      ];
      if (hasSession && canEditModel) {
        list.push({ id: 'model', label: 'Default Model' });
      }
      return list;
    }
    return BASE_TABS.filter((t) => {
      if (t.id === 'shortcuts' || t.id === 'audio') return false;
      if (t.id === 'model') return canEditModel;
      if (t.id === 'agent') return canEditAgent;
      if (t.id === 'tools') return canEditTools;
      return true;
    });
  }, [surface, hasSession, canEditModel, canEditAgent, canEditTools]);

  const [tab, setTab] = useState<Tab>(
    surface === 'personal' ? 'appearance' : 'model',
  );
  const scope: 'user' | 'project' = surface === 'project' ? 'project' : 'user';
  const [draft, setDraft] = useState<ApplyWebSettingsRequest | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [modelOptions, setModelOptions] = useState<ProviderModelOption[]>([]);
  const [modelsLoading, setModelsLoading] = useState(false);
  const [modelFilter, setModelFilter] = useState('');
  const [customModelMode, setCustomModelMode] = useState(false);
  const [focusedSettingKey, setFocusedSettingKey] = useState<string | null>(null);
  const [lookZoneFilter, setLookZoneFilter] = useState<PreviewZone | null>(null);
  const [previewEnabled, setPreviewEnabled] = useState(false);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        setLoading(true);
        const s =
          scope === 'user' || !hasSession
            ? await api.getPersonalSettings()
            : await api.getSettings(projectRoot, sessionId, scope);
        if (cancelled) return;
        setSettings(s);
        const initialModels: ProviderModelOption[] =
          s.model_options && s.model_options.length > 0
            ? s.model_options
            : (s.provider_models ?? []).map((id) => ({ id, name: id }));
        setModelOptions(initialModels);
        setDraft(webSettingsToDraft(s, projectRoot, sessionId, scope === 'project' ? 'project' : 'chat'));
      } catch (e) {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [hasSession, projectRoot, sessionId, scope]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'p' && tab === 'appearance') {
        e.preventDefault();
        setPreviewEnabled((v) => !v);
        return;
      }
      if (e.key === 'Escape') {
        if (tab === 'appearance' && lookZoneFilter) {
          setLookZoneFilter(null);
          return;
        }
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose, tab, lookZoneFilter]);

  const isLookStudio = tab === 'appearance' && hasSession && Boolean(draft);
  const isLookThreeCol = isLookStudio && previewEnabled;
  const showLookPreview = isLookThreeCol;

  const handleSelectTab = (next: Tab) => {
    setTab(next);
    if (next !== 'appearance') {
      setLookZoneFilter(null);
      setFocusedSettingKey(null);
    }
  };

  const isSettingVisible = (key: string) => {
    if (!lookZoneFilter) return true;
    return PREVIEW_ZONE_META[lookZoneFilter].settingKeys.includes(key);
  };

  const dirty = draft != null && settings != null;

  const patch = (partial: Partial<ApplyWebSettingsRequest>) => {
    setDraft((d) => (d ? { ...d, ...partial } : d));
  };

  const handleProviderChange = async (nextProvider: string) => {
    patch({ provider: nextProvider });
    setModelsLoading(true);
    setModelFilter('');
    try {
      const res = await api.listProviderModels(nextProvider);
      const list = res.models ?? [];
      setModelOptions(list);
      if (list.length > 0) {
        patch({ provider: nextProvider, model: list[0].id });
        setCustomModelMode(false);
      }
    } catch {
      setModelOptions([]);
    } finally {
      setModelsLoading(false);
    }
  };

  const filteredModels = useMemo(() => {
    const q = modelFilter.trim().toLowerCase();
    if (!q) return modelOptions;
    return modelOptions.filter(
      (m) => m.name.toLowerCase().includes(q) || m.id.toLowerCase().includes(q),
    );
  }, [modelOptions, modelFilter]);

  const currentModelInOptions = useMemo(() => {
    const cur = (draft?.model ?? '').trim();
    if (!cur) return true;
    return modelOptions.some((m) => m.id === cur || m.name === cur);
  }, [draft?.model, modelOptions]);

  const selectedModelValue = useMemo(() => {
    const cur = (draft?.model ?? '').trim();
    const match = modelOptions.find((m) => m.id === cur || m.name === cur);
    return match ? match.id : cur;
  }, [draft?.model, modelOptions]);

  const buildPersonalPayload = (d: ApplyWebSettingsRequest): Partial<ApplyWebSettingsRequest> => ({
    ui_locale: d.ui_locale,
    ui_theme: d.ui_theme,
    ui_corners: d.ui_corners,
    context_bar_style: d.context_bar_style ?? 'subcell',
    tool_call_density: d.tool_call_density,
    file_diff_layout: d.file_diff_layout,
    activity_spacing_lines: d.activity_spacing_lines,
    message_spacing_lines: d.message_spacing_lines,
    activity_show_pipeline_title: d.activity_show_pipeline_title,
    tool_expand_show_parameters: d.tool_expand_show_parameters,
    tool_expand_show_result: d.tool_expand_show_result,
    tool_expand_args_format: d.tool_expand_args_format,
    tool_expand_result_format: d.tool_expand_result_format,
    turn_metrics_show_actions: d.turn_metrics_show_actions,
    code_block_wrap: d.code_block_wrap,
    chat_width: d.chat_width,
    reduce_motion: d.reduce_motion,
    message_timestamps: d.message_timestamps,
    message_time_clock: d.message_time_clock,
    sticky_user_message: d.sticky_user_message,
    message_fill_background: d.message_fill_background,
    user_message_fill_background: d.user_message_fill_background,
    assistant_message_fill_background: d.assistant_message_fill_background,
    user_message_style: d.user_message_style,
    user_message_align: d.user_message_align,
    user_message_max_width_pct: d.user_message_max_width_pct,
    assistant_message_style: d.assistant_message_style,
    assistant_message_align: d.assistant_message_align,
    assistant_message_max_width_pct: d.assistant_message_max_width_pct,
    keybinding_style: d.keybinding_style,
    vim_escape_sequence: d.vim_escape_sequence,
    leader_key: d.leader_key,
    key_open_theme_picker: d.key_open_theme_picker,
    stt_enabled: d.stt_enabled,
    stt_language: d.stt_language,
    stt_indicator_mode: d.stt_indicator_mode === 'text' ? 'text' : 'visual',
    stt_trim_silence: d.stt_trim_silence,
    stt_silence_level: d.stt_silence_level,
    tts_enabled: d.tts_enabled,
    tts_voice: d.tts_voice,
    tts_language: d.tts_language,
    tts_speed: d.tts_speed,
    stream_pacing: d.stream_pacing,
    thought_max_chars: d.thought_max_chars,
    chain_of_thought: d.chain_of_thought,
    allow_project_theme_override: d.allow_project_theme_override,
  });

  const apply = async () => {
    if (!draft) return;
    setSaving(true);
    setError(null);
    try {
      if (scope === 'user' || !hasSession) {
        const payload = buildPersonalPayload(draft);
        if (isAdmin || sp?.allow_stt_quality) payload.stt_quality = draft.stt_quality;
        if (isAdmin || (sp?.max_stt_sample_rate ?? 0) > 0) payload.stt_sample_rate = draft.stt_sample_rate;
        await api.patchPersonalSettings(payload);
      } else if (!isAdmin) {
        // Only send Tier 1 personal keys + explicitly group-delegated keys
        const payload: ApplyWebSettingsRequest = {
          ...buildPersonalPayload(draft),
          scope: 'chat',
          project_root: projectRoot,
          session_id: sessionId,
          session_name: draft.session_name,
        };
        if (sp?.provider_allow?.length) payload.provider = draft.provider;
        if (sp?.model_allow?.length) payload.model = draft.model;
        if (sp?.template_allow?.length) payload.template_id = draft.template_id;
        if (sp?.max_steps && sp.max_steps > 0) payload.max_steps = draft.max_steps;
        if (sp?.max_tokens && sp.max_tokens > 0 && draft.max_tokens_set) {
          payload.max_tokens = draft.max_tokens;
          payload.max_tokens_set = true;
        }
        if (sp?.max_context_window && sp.max_context_window > 0 && draft.context_window_set) {
          payload.context_window = draft.context_window;
          payload.context_window_set = true;
        }
        if (sp?.max_auto_compact_pct && sp.max_auto_compact_pct > 0) {
          payload.auto_compact_context_pct = draft.auto_compact_context_pct;
        }
        if ((sp?.temperature_min != null || sp?.temperature_max != null) && draft.temperature_set) {
          payload.temperature = draft.temperature;
          payload.temperature_set = true;
        }
        if (sp?.allow_thinking_level) payload.thinking_level = draft.thinking_level;
        if (sp?.allow_memory_toggle) payload.memory_enabled = draft.memory_enabled;
        if (sp?.allow_decisions_toggle) payload.decisions_enabled = draft.decisions_enabled;
        if (sp?.allow_council_toggle || activePolicy?.capabilities?.chats?.use_council) {
          payload.council_enabled = draft.council_enabled;
          payload.council_actors = draft.council_actors;
        }
        if (sp?.allow_system_prompt_extra) payload.system_prompt_extra = draft.system_prompt_extra;
        if (sp?.allow_stt_quality) payload.stt_quality = draft.stt_quality;
        if (sp?.max_stt_sample_rate && sp.max_stt_sample_rate > 0) {
          payload.stt_sample_rate = draft.stt_sample_rate;
        }
        if (canEditTools) {
          if (res?.mcp_servers?.allow?.length) payload.mcp_enabled = draft.mcp_enabled;
          if (res?.builtin_tools?.allow?.length || res?.builtin_tools?.ask?.length) {
            payload.builtin_tools_allow = draft.builtin_tools_allow;
            payload.builtin_tools_deny = draft.builtin_tools_deny;
          }
          if (res?.skills_allow?.length) {
            payload.skills_allow = draft.skills_allow;
            payload.skills_deny = draft.skills_deny;
          }
        }
        await api.applySettings(payload);
      } else {
        await api.applySettings({ ...draft, scope });
      }
      onApplied();
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault();
        void apply();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  return (
    <div className="modal-backdrop" role="presentation" onClick={onClose}>
      <div
        className={`settings-modal ${isLookThreeCol ? 'is-look-studio' : ''}`}
        role="dialog"
        aria-labelledby="settings-title"
        data-testid={`settings.surface.${surface}`}
        onClick={(e) => e.stopPropagation()}
      >
        <header className="settings-modal-header">
          <h2 id="settings-title">
            {surface === 'project' ? 'Project Settings' : 'Personal Preferences'}
          </h2>
          {isLookStudio && (
            <button
              type="button"
              className={`look-preview-toggle-pill ${previewEnabled ? 'is-active' : ''}`}
              data-testid="settings.look.preview-toggle"
              onClick={() => setPreviewEnabled((v) => !v)}
              title="Toggle preview (Ctrl+P)"
            >
              {previewEnabled ? 'Preview: On' : 'Preview: Off'}
            </button>
          )}
          <button type="button" className="modal-close" onClick={onClose} aria-label="Close">
            ✕
          </button>
        </header>

        <div className="settings-modal-body">
          <nav className="settings-nav">
            {tabs.map((t) => (
              <button
                key={t.id}
                type="button"
                className={tab === t.id ? 'is-active' : ''}
                onClick={() => handleSelectTab(t.id)}
              >
                {t.label}
              </button>
            ))}
          </nav>

          <div className="settings-right-col">
            {showLookPreview && draft && (
              <LookPreviewPane draft={draft} focusedSettingKey={focusedSettingKey} />
            )}
            <div className="settings-form">
            {tab === 'appearance' && lookZoneFilter && (
              <div className="look-filter-pill-row">
                <span className="look-filter-label">Filtered:</span>
                <button
                  type="button"
                  className="look-filter-pill"
                  data-testid="settings.look.filter-pill"
                  onClick={() => setLookZoneFilter(null)}
                >
                  {PREVIEW_ZONE_META[lookZoneFilter].label} ✕
                </button>
              </div>
            )}
            {tab === 'users' ? (
              <UsersSettingsTab />
            ) : (
              <>
                {loading && <p>Loading…</p>}
                {error && <p className="settings-error">{error}</p>}
              </>
            )}
            {tab !== 'users' && !loading && draft && tab === 'general' && (
              <>
                <label className="settings-field">
                  Chat name
                  <input
                    value={draft.session_name ?? ''}
                    onChange={(e) => patch({ session_name: e.target.value })}
                  />
                </label>
                <label className="settings-field">
                  Template
                  <select
                    value={draft.template_id ?? ''}
                    onChange={(e) => patch({ template_id: e.target.value })}
                  >
                    <option value="">—</option>
                    {(settings?.templates ?? []).map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.name}
                      </option>
                    ))}
                  </select>
                </label>
              </>
            )}
            {!loading && draft && tab === 'model' && (
              <>
                <label className="settings-field">
                  Provider
                  <select
                    value={draft.provider ?? ''}
                    onChange={(e) => void handleProviderChange(e.target.value)}
                  >
                    {(settings?.provider_options ?? []).map((p) => (
                      <option key={p} value={p}>
                        {p}
                      </option>
                    ))}
                  </select>
                </label>
                <div className="settings-field">
                  <div className="settings-field-head">
                    <span>Model {modelsLoading ? '(loading…)' : `(${modelOptions.length})`}</span>
                    {modelOptions.length > 0 && (
                      <button
                        type="button"
                        className="settings-link-btn"
                        onClick={() => setCustomModelMode((v) => !v)}
                      >
                        {customModelMode ? 'Pick from list' : 'Manual input'}
                      </button>
                    )}
                  </div>
                  {!customModelMode && modelOptions.length > 0 ? (
                    <>
                      {modelOptions.length > 8 && (
                        <input
                          type="search"
                          placeholder="Filter models…"
                          value={modelFilter}
                          onChange={(e) => setModelFilter(e.target.value)}
                        />
                      )}
                      <select
                        value={selectedModelValue}
                        onChange={(e) => patch({ model: e.target.value })}
                      >
                        {!currentModelInOptions && draft.model && (
                          <option value={draft.model}>{draft.model} (current)</option>
                        )}
                        {filteredModels.map((m) => (
                          <option key={m.id} value={m.id}>
                            {m.name !== m.id ? `${m.name} (${m.id})` : m.name}
                          </option>
                        ))}
                      </select>
                    </>
                  ) : (
                    <input
                      value={draft.model ?? ''}
                      onChange={(e) => patch({ model: e.target.value })}
                      placeholder="Model ID"
                    />
                  )}
                </div>
                <label className="settings-field">
                  Temperature
                  <input
                    type="number"
                    step="0.1"
                    value={draft.temperature ?? 0}
                    onChange={(e) =>
                      patch({ temperature: Number(e.target.value), temperature_set: true })
                    }
                  />
                </label>
                <label className="settings-field">
                  Max tokens
                  <input
                    type="number"
                    value={draft.max_tokens ?? 0}
                    onChange={(e) =>
                      patch({ max_tokens: Number(e.target.value), max_tokens_set: true })
                    }
                  />
                </label>
                <label className="settings-field">
                  Thinking
                  <select
                    value={draft.thinking_level ?? ''}
                    onChange={(e) => patch({ thinking_level: e.target.value })}
                  >
                    {(settings?.thinking_levels ?? []).map((v) => (
                      <option key={v} value={v}>
                        {v}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="settings-field">
                  Context window
                  <input
                    type="number"
                    value={draft.context_window ?? 0}
                    onChange={(e) =>
                      patch({
                        context_window: Number(e.target.value),
                        context_window_set: true,
                      })
                    }
                  />
                  <span className="settings-hint">
                    Default: {settings?.context_window_default ?? '—'}
                    {settings?.context_window_default ? (
                      <button
                        type="button"
                        className="settings-link-btn"
                        onClick={() =>
                          patch({
                            context_window: settings.context_window_default,
                            context_window_set: true,
                          })
                        }
                      >
                        Use default
                      </button>
                    ) : null}
                  </span>
                </label>
              </>
            )}
            {!loading && draft && tab === 'agent' && (
              <>
                <label className="settings-field">
                  Max steps
                  <input
                    type="number"
                    min={1}
                    max={!isAdmin && sp?.max_steps ? sp.max_steps : 200}
                    value={draft.max_steps ?? 0}
                    onChange={(e) => patch({ max_steps: Number(e.target.value) })}
                  />
                </label>
                {(isAdmin || (sp?.max_auto_compact_pct ?? 0) > 0) && (
                  <label className="settings-field">
                    Auto-compact context (%)
                    <input
                      data-setting-key="auto_compact_context_pct"
                      type="number"
                      min={0}
                      max={!isAdmin && sp?.max_auto_compact_pct ? sp.max_auto_compact_pct : 100}
                      value={draft.auto_compact_context_pct ?? 0}
                      onChange={(e) => patch({ auto_compact_context_pct: Number(e.target.value) })}
                    />
                  </label>
                )}
                <label className="settings-field">
                  Chain of thought
                  <input
                    value={draft.chain_of_thought ?? ''}
                    onChange={(e) => patch({ chain_of_thought: e.target.value })}
                  />
                </label>
                <label className="settings-toggle">
                  <input
                    type="checkbox"
                    checked={!!draft.decisions_enabled}
                    onChange={(e) => patch({ decisions_enabled: e.target.checked })}
                  />
                  Decisions enabled
                </label>
                <label className="settings-toggle">
                  <input
                    type="checkbox"
                    checked={!!draft.memory_enabled}
                    onChange={(e) => patch({ memory_enabled: e.target.checked })}
                  />
                  Memory enabled
                </label>
                <label className="settings-field">
                  Thought max chars
                  <input
                    type="number"
                    value={draft.thought_max_chars ?? 0}
                    onChange={(e) => patch({ thought_max_chars: Number(e.target.value) })}
                  />
                </label>
                <label className="settings-field">
                  Stream pacing
                  <select
                    value={draft.stream_pacing ?? ''}
                    onChange={(e) => patch({ stream_pacing: e.target.value })}
                  >
                    <option value="">Default</option>
                    <option value="instant">instant</option>
                    <option value="natural">natural</option>
                  </select>
                </label>
                <label className="settings-toggle">
                  <input
                    type="checkbox"
                    checked={!!draft.council_enabled}
                    onChange={(e) => patch({ council_enabled: e.target.checked })}
                  />
                  Council enabled
                </label>
                <label className="settings-field">
                  Council actors (comma-separated)
                  <input
                    value={(draft.council_actors ?? []).join(', ')}
                    onChange={(e) =>
                      patch({
                        council_actors: e.target.value
                          .split(',')
                          .map((s) => s.trim())
                          .filter(Boolean),
                      })
                    }
                  />
                </label>
                <label className="settings-field">
                  System prompt extra
                  <textarea
                    rows={4}
                    value={draft.system_prompt_extra ?? ''}
                    onChange={(e) => patch({ system_prompt_extra: e.target.value })}
                  />
                </label>
              </>
            )}
            {!loading && draft && tab === 'tools' && (
              <>
                <SettingsStringList
                  label="MCP servers"
                  available={settings?.mcp_available ?? []}
                  selected={draft.mcp_enabled ?? []}
                  onChange={(mcp_enabled) => patch({ mcp_enabled })}
                  hint="Enabled servers for this chat"
                />
                <SettingsStringList
                  label="Skills allow"
                  available={settings?.skills_available ?? []}
                  selected={draft.skills_allow ?? []}
                  onChange={(skills_allow) => patch({ skills_allow })}
                />
                <SettingsStringList
                  label="Skills deny"
                  available={settings?.skills_available ?? []}
                  selected={draft.skills_deny ?? []}
                  onChange={(skills_deny) => patch({ skills_deny })}
                />
                <SettingsStringList
                  label="Builtin tools allow"
                  available={settings?.builtin_tools_available ?? []}
                  selected={draft.builtin_tools_allow ?? []}
                  onChange={(builtin_tools_allow) => patch({ builtin_tools_allow })}
                />
                <SettingsStringList
                  label="Builtin tools deny"
                  available={settings?.builtin_tools_available ?? []}
                  selected={draft.builtin_tools_deny ?? []}
                  onChange={(builtin_tools_deny) => patch({ builtin_tools_deny })}
                />
              </>
            )}
            {!loading && draft && tab === 'tools' && isAdmin && (
              <PermissionsEditor
                rules={draft.permissions ?? []}
                onChange={(permissions) => patch({ permissions })}
              />
            )}
            {!loading && draft && tab === 'audio' && (
              <>
                <label className="settings-toggle">
                  <input type="checkbox" checked={!!draft.stt_enabled} onChange={(e) => patch({ stt_enabled: e.target.checked })} />
                  Voice input enabled
                </label>
                <label className="settings-field">
                  Recording indicator
                  <select
                    value={draft.stt_indicator_mode === 'text' ? 'text' : 'visual'}
                    onChange={(e) => patch({ stt_indicator_mode: e.target.value === 'text' ? 'text' : 'visual' })}
                  >
                    <option value="visual">Visual (waveform)</option>
                    <option value="text">Text (live transcript)</option>
                  </select>
                </label>
                <p className="settings-hint">
                  Host speech-to-text is configured in Admin Console.
                  {settings?.stt_active_backend ? ` Active STT backend: ${settings.stt_active_backend}` : ''}
                </p>
                <label className="settings-field">
                  Transcription language
                  <select value={draft.stt_language ?? 'auto'} onChange={(e) => patch({ stt_language: e.target.value })}>
                    {['auto', 'de', 'en', 'fr', 'es', 'it', 'nl', 'pl', 'pt', 'ru', 'ja', 'zh'].map((id) => (
                      <option key={id} value={id}>{id}</option>
                    ))}
                  </select>
                </label>
                {(isAdmin || sp?.allow_stt_quality) && (
                  <label className="settings-field">
                    Transcription quality
                    <select value={draft.stt_quality ?? ''} onChange={(e) => patch({ stt_quality: e.target.value })}>
                      {['', 'fast', 'balanced', 'careful'].map((id) => (
                        <option key={id || 'off'} value={id}>{id || 'driver default'}</option>
                      ))}
                    </select>
                  </label>
                )}
                <label className="settings-toggle">
                  <input type="checkbox" checked={!!draft.stt_trim_silence} onChange={(e) => patch({ stt_trim_silence: e.target.checked })} />
                  Trim silence
                </label>
                <label className="settings-field">
                  Silence level
                  <input type="number" min={0} max={1} step={0.05} value={draft.stt_silence_level ?? 0} onChange={(e) => patch({ stt_silence_level: Number(e.target.value) })} />
                </label>
                {(isAdmin || (sp?.max_stt_sample_rate ?? 0) > 0) && (
                  <label className="settings-field">
                    Sample rate
                    <input
                      type="number"
                      min={8000}
                      max={!isAdmin && sp?.max_stt_sample_rate ? sp.max_stt_sample_rate : 48000}
                      step={1000}
                      value={draft.stt_sample_rate ?? 16000}
                      onChange={(e) => patch({ stt_sample_rate: Number(e.target.value) })}
                    />
                  </label>
                )}
                <hr className="settings-sep" />
                <h4>Text-to-speech</h4>
                <label className="settings-toggle">
                  <input type="checkbox" checked={draft.tts_enabled !== false} onChange={(e) => patch({ tts_enabled: e.target.checked })} />
                  Read aloud enabled
                </label>
                <p className="settings-hint">
                  Host text-to-speech is configured in Admin Console.
                  {settings?.tts_active_backend ? ` Active TTS backend: ${settings.tts_active_backend}` : ''}
                </p>
                <label className="settings-field">
                  TTS voice
                  {(settings?.tts_voice_options?.length ?? 0) > 1 ? (
                    <select
                      value={draft.tts_voice ?? ''}
                      onChange={(e) => patch({ tts_voice: e.target.value })}
                    >
                      {(settings?.tts_voice_options ?? []).map((opt) => (
                        <option key={opt || '__default'} value={opt}>
                          {opt || '(driver default)'}
                        </option>
                      ))}
                      {draft.tts_voice && !(settings?.tts_voice_options ?? []).includes(draft.tts_voice) ? (
                        <option value={draft.tts_voice}>{draft.tts_voice}</option>
                      ) : null}
                    </select>
                  ) : (
                    <input
                      value={draft.tts_voice ?? ''}
                      placeholder="(driver default)"
                      onChange={(e) => patch({ tts_voice: e.target.value })}
                    />
                  )}
                </label>
                <label className="settings-field">
                  Speech language
                  <select value={draft.tts_language ?? 'auto'} onChange={(e) => patch({ tts_language: e.target.value })}>
                    {['auto', 'de', 'en', 'fr', 'es', 'it', 'nl', 'pl', 'pt', 'ru', 'ja', 'zh'].map((id) => (
                      <option key={id} value={id}>{id}</option>
                    ))}
                  </select>
                </label>
                <label className="settings-field">
                  Speech speed
                  <input
                    type="number"
                    min={0.5}
                    max={2.5}
                    step={0.1}
                    value={draft.tts_speed ?? 1.0}
                    onChange={(e) => patch({ tts_speed: Number(e.target.value) })}
                  />
                </label>
              </>
            )}
            {!loading && draft && tab === 'shortcuts' && (
              <>
                <label className="settings-field">
                  Keybinding style
                  <select value={draft.keybinding_style ?? 'standard'} onChange={(e) => patch({ keybinding_style: e.target.value })}>
                    <option value="standard">standard</option>
                    <option value="vim">vim</option>
                  </select>
                </label>
                <label className="settings-field">
                  Vim escape sequence
                  <input value={draft.vim_escape_sequence ?? 'jk'} onChange={(e) => patch({ vim_escape_sequence: e.target.value })} />
                </label>
                <label className="settings-field">
                  Leader key
                  <input value={draft.leader_key ?? 'Space'} onChange={(e) => patch({ leader_key: e.target.value })} />
                </label>
                <label className="settings-field">
                  Theme picker shortcut
                  <input value={draft.key_open_theme_picker ?? 'Ctrl+T'} onChange={(e) => patch({ key_open_theme_picker: e.target.value })} />
                </label>
              </>
            )}
            {!loading && draft && tab === 'appearance' && (
              <div
                className="look-settings-fields"
                onFocusCapture={(e) => {
                  const key = (e.target as HTMLElement).getAttribute('data-setting-key');
                  if (key) setFocusedSettingKey(key);
                }}
              >
                {isSettingVisible('ui_locale') && (
                  <label className="settings-field">
                    UI locale
                    <input
                      data-setting-key="ui_locale"
                      value={draft.ui_locale ?? 'en'}
                      onChange={(e) => patch({ ui_locale: e.target.value })}
                    />
                  </label>
                )}
                {isSettingVisible('ui_theme') && (
                  <label className="settings-field">
                    Theme
                    <select
                      data-setting-key="ui_theme"
                      value={draft.ui_theme ?? 'dark'}
                      onChange={(e) => patch({ ui_theme: e.target.value })}
                    >
                      {(settings?.theme_options ?? ['dark']).map((id) => (
                        <option key={id} value={id}>
                          {id}
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                {surface === 'personal' && (
                  <label className="settings-toggle">
                    <input
                      data-setting-key="allow_project_theme_override"
                      type="checkbox"
                      checked={!!draft.allow_project_theme_override}
                      onChange={(e) => patch({ allow_project_theme_override: e.target.checked })}
                    />
                    Allow projects to override my theme
                  </label>
                )}
                {isSettingVisible('ui_corners') && (
                  <label className="settings-field">
                    Corners
                    <select
                      data-setting-key="ui_corners"
                      value={draft.ui_corners ?? 'square'}
                      onChange={(e) => patch({ ui_corners: e.target.value })}
                    >
                      <option value="square">square</option>
                      <option value="rounded">rounded</option>
                      <option value="flat">flat</option>
                    </select>
                  </label>
                )}
                {isSettingVisible('context_bar_style') && (
                  <label className="settings-field">
                    Context bar style
                    <select
                      data-setting-key="context_bar_style"
                      value={draft.context_bar_style ?? 'subcell'}
                      onChange={(e) => patch({ context_bar_style: e.target.value })}
                    >
                      <option value="subcell">Smooth (▏▎▍▌▋▊▉█)</option>
                      <option value="line">Line (━─)</option>
                      <option value="block">Block (█░)</option>
                      <option value="braille">Braille (⣿⣀)</option>
                      <option value="ascii">ASCII ([#--])</option>
                    </select>
                  </label>
                )}
                {isSettingVisible('tool_call_density') && (
                  <label className="settings-field">
                    Tool call density
                    <select
                      data-setting-key="tool_call_density"
                      value={draft.tool_call_density ?? 'normal'}
                      onChange={(e) => patch({ tool_call_density: e.target.value })}
                    >
                      <option value="inline">inline</option>
                      <option value="subtree">subtree</option>
                      <option value="clustered">clustered</option>
                      <option value="ignore">ignore</option>
                    </select>
                  </label>
                )}
                {isSettingVisible('chat_width') && (
                  <label className="settings-field">
                    Chat width
                    <select
                      data-setting-key="chat_width"
                      value={draft.chat_width ?? 'auto'}
                      onChange={(e) => patch({ chat_width: e.target.value })}
                    >
                      <option value="auto">auto</option>
                      <option value="narrow">narrow (88)</option>
                      <option value="medium">medium (120)</option>
                      <option value="wide">wide (160)</option>
                    </select>
                  </label>
                )}
                {isSettingVisible('file_diff_layout') && (
                  <label className="settings-field">
                    File diff layout
                    <select
                      data-setting-key="file_diff_layout"
                      value={draft.file_diff_layout ?? 'unified'}
                      onChange={(e) => patch({ file_diff_layout: e.target.value })}
                    >
                      <option value="stacked">stacked</option>
                      <option value="side_by_side">side_by_side</option>
                    </select>
                  </label>
                )}
                {isSettingVisible('activity_spacing_lines') && (
                  <label className="settings-field">
                    Activity spacing (lines)
                    <input
                      data-setting-key="activity_spacing_lines"
                      type="number"
                      min={0}
                      max={4}
                      value={draft.activity_spacing_lines ?? 0}
                      onChange={(e) => patch({ activity_spacing_lines: Number(e.target.value) })}
                    />
                  </label>
                )}
                {isSettingVisible('message_spacing_lines') && (
                  <label className="settings-field">
                    Message spacing (lines)
                    <input
                      data-setting-key="message_spacing_lines"
                      type="number"
                      min={0}
                      max={4}
                      value={draft.message_spacing_lines ?? 0}
                      onChange={(e) => patch({ message_spacing_lines: Number(e.target.value) })}
                    />
                  </label>
                )}
                {isSettingVisible('message_timestamps') && (
                  <label className="settings-toggle">
                    <input
                      data-setting-key="message_timestamps"
                      type="checkbox"
                      checked={!!draft.message_timestamps}
                      onChange={(e) => patch({ message_timestamps: e.target.checked })}
                    />
                    Message timestamps
                  </label>
                )}
                {isSettingVisible('message_time_clock') && (
                  <label className="settings-field">
                    Message time clock
                    <select
                      data-setting-key="message_time_clock"
                      value={draft.message_time_clock ?? '24h'}
                      onChange={(e) => patch({ message_time_clock: e.target.value })}
                    >
                      <option value="24h">24h</option>
                      <option value="12h">12h</option>
                    </select>
                  </label>
                )}
                {isSettingVisible('turn_metrics_show_actions') && (
                  <label className="settings-toggle">
                    <input
                      data-setting-key="turn_metrics_show_actions"
                      type="checkbox"
                      checked={!!draft.turn_metrics_show_actions}
                      onChange={(e) => patch({ turn_metrics_show_actions: e.target.checked })}
                    />
                    Turn metrics: show actions
                  </label>
                )}
                {isSettingVisible('code_block_wrap') && (
                  <label className="settings-toggle">
                    <input
                      data-setting-key="code_block_wrap"
                      type="checkbox"
                      checked={draft.code_block_wrap !== false}
                      onChange={(e) => patch({ code_block_wrap: e.target.checked })}
                    />
                    Wrap code blocks
                  </label>
                )}
                {isSettingVisible('reduce_motion') && (
                  <label className="settings-toggle">
                    <input
                      data-setting-key="reduce_motion"
                      type="checkbox"
                      checked={!!draft.reduce_motion}
                      onChange={(e) => patch({ reduce_motion: e.target.checked })}
                    />
                    Reduce motion
                  </label>
                )}
                {isSettingVisible('sticky_user_message') && (
                  <label className="settings-toggle">
                    <input
                      data-setting-key="sticky_user_message"
                      type="checkbox"
                      checked={!!draft.sticky_user_message}
                      onChange={(e) => patch({ sticky_user_message: e.target.checked })}
                    />
                    Sticky user message
                  </label>
                )}
                {isSettingVisible('activity_show_pipeline_title') && (
                  <label className="settings-toggle">
                    <input
                      data-setting-key="activity_show_pipeline_title"
                      type="checkbox"
                      checked={!!draft.activity_show_pipeline_title}
                      onChange={(e) => patch({ activity_show_pipeline_title: e.target.checked })}
                    />
                    Activity: pipeline title
                  </label>
                )}
                {isSettingVisible('tool_expand_show_parameters') && (
                  <label className="settings-toggle">
                    <input
                      data-setting-key="tool_expand_show_parameters"
                      type="checkbox"
                      checked={!!draft.tool_expand_show_parameters}
                      onChange={(e) => patch({ tool_expand_show_parameters: e.target.checked })}
                    />
                    Tool expand: parameters
                  </label>
                )}
                {isSettingVisible('tool_expand_show_result') && (
                  <label className="settings-toggle">
                    <input
                      data-setting-key="tool_expand_show_result"
                      type="checkbox"
                      checked={!!draft.tool_expand_show_result}
                      onChange={(e) => patch({ tool_expand_show_result: e.target.checked })}
                    />
                    Tool expand: result
                  </label>
                )}
                {(!lookZoneFilter ||
                  lookZoneFilter === 'chat.user_message' ||
                  lookZoneFilter === 'chat.assistant_message') && (
                  <details className="settings-details" open={Boolean(lookZoneFilter)}>
                    <summary>Message chrome</summary>
                    {isSettingVisible('user_message_style') && (
                      <label className="settings-field">
                        User style
                        <select
                          data-setting-key="user_message_style"
                          value={draft.user_message_style ?? 'messenger'}
                          onChange={(e) => patch({ user_message_style: e.target.value })}
                        >
                          <option value="messenger">messenger</option>
                          <option value="plain">plain</option>
                          <option value="cornered">cornered</option>
                          <option value="header">header</option>
                          <option value="terminal">terminal</option>
                          <option value="card">card</option>
                          <option value="block">block</option>
                          <option value="section">section</option>
                          <option value="log">log</option>
                        </select>
                      </label>
                    )}
                    {isSettingVisible('assistant_message_style') && (
                      <label className="settings-field">
                        Assistant style
                        <select
                          data-setting-key="assistant_message_style"
                          value={draft.assistant_message_style ?? 'header'}
                          onChange={(e) => patch({ assistant_message_style: e.target.value })}
                        >
                          <option value="header">header (frame)</option>
                          <option value="messenger">messenger</option>
                          <option value="plain">plain</option>
                          <option value="cornered">cornered</option>
                          <option value="terminal">terminal</option>
                          <option value="card">card</option>
                          <option value="block">block</option>
                          <option value="section">section</option>
                          <option value="log">log</option>
                        </select>
                      </label>
                    )}
                    {isSettingVisible('user_message_align') && (
                      <label className="settings-field">
                        User align
                        <select
                          data-setting-key="user_message_align"
                          value={draft.user_message_align ?? 'end'}
                          onChange={(e) => patch({ user_message_align: e.target.value })}
                        >
                          <option value="start">start</option>
                          <option value="center">center</option>
                          <option value="end">end</option>
                        </select>
                      </label>
                    )}
                    {isSettingVisible('assistant_message_align') && (
                      <label className="settings-field">
                        Assistant align
                        <select
                          data-setting-key="assistant_message_align"
                          value={draft.assistant_message_align ?? 'start'}
                          onChange={(e) => patch({ assistant_message_align: e.target.value })}
                        >
                          <option value="start">start</option>
                          <option value="center">center</option>
                          <option value="end">end</option>
                        </select>
                      </label>
                    )}
                    {isSettingVisible('user_message_max_width_pct') && (
                      <label className="settings-field">
                        User max width (%)
                        <input
                          data-setting-key="user_message_max_width_pct"
                          type="number"
                          min={20}
                          max={100}
                          value={draft.user_message_max_width_pct ?? 85}
                          onChange={(e) => patch({ user_message_max_width_pct: Number(e.target.value) })}
                        />
                      </label>
                    )}
                    {isSettingVisible('assistant_message_max_width_pct') && (
                      <label className="settings-field">
                        Assistant max width (%)
                        <input
                          data-setting-key="assistant_message_max_width_pct"
                          type="number"
                          min={20}
                          max={100}
                          value={draft.assistant_message_max_width_pct ?? 100}
                          onChange={(e) =>
                            patch({ assistant_message_max_width_pct: Number(e.target.value) })
                          }
                        />
                      </label>
                    )}
                    {isSettingVisible('message_fill_background') && (
                      <label className="settings-toggle">
                        <input
                          data-setting-key="message_fill_background"
                          type="checkbox"
                          checked={!!draft.message_fill_background}
                          onChange={(e) => patch({ message_fill_background: e.target.checked })}
                        />
                        Message fill background
                      </label>
                    )}
                    {isSettingVisible('user_message_fill_background') && (
                      <label className="settings-toggle">
                        <input
                          data-setting-key="user_message_fill_background"
                          type="checkbox"
                          checked={!!draft.user_message_fill_background}
                          onChange={(e) => patch({ user_message_fill_background: e.target.checked })}
                        />
                        User fill background
                      </label>
                    )}
                    {isSettingVisible('assistant_message_fill_background') && (
                      <label className="settings-toggle">
                        <input
                          data-setting-key="assistant_message_fill_background"
                          type="checkbox"
                          checked={!!draft.assistant_message_fill_background}
                          onChange={(e) => patch({ assistant_message_fill_background: e.target.checked })}
                        />
                        Assistant fill background
                      </label>
                    )}
                  </details>
                )}
              </div>
            )}
            </div>
          </div>
        </div>

        <footer className="settings-modal-footer">
          <span>Esc: close</span>
          {tab !== 'users' && (
            <button type="button" className="settings-apply" disabled={!dirty || saving} onClick={() => void apply()}>
              Apply
            </button>
          )}
        </footer>
      </div>
    </div>
  );
}

function PermissionsEditor({
  rules,
  onChange,
}: {
  rules: PermissionRule[];
  onChange: (rules: PermissionRule[]) => void;
}) {
  const updateRow = (index: number, partial: Partial<PermissionRule>) => {
    const next = rules.map((r, i) => (i === index ? { ...r, ...partial } : r));
    onChange(next);
  };
  const addRow = () => {
    onChange([...rules, { action: '', resource: '*', effect: 'ask' }]);
  };
  const removeRow = (index: number) => {
    onChange(rules.filter((_, i) => i !== index));
  };

  return (
    <div className="settings-permissions">
      <p className="settings-hint">Project-scoped rules (same store as the TUI).</p>
      {rules.length === 0 && <p className="settings-hint">No rules — add one below.</p>}
      {rules.map((rule, index) => (
        <div key={index} className="settings-perm-row">
          <input
            placeholder="action"
            value={rule.action}
            onChange={(e) => updateRow(index, { action: e.target.value })}
          />
          <input
            placeholder="resource"
            value={rule.resource}
            onChange={(e) => updateRow(index, { resource: e.target.value })}
          />
          <select value={rule.effect} onChange={(e) => updateRow(index, { effect: e.target.value })}>
            <option value="allow">allow</option>
            <option value="deny">deny</option>
            <option value="ask">ask</option>
          </select>
          <button type="button" className="settings-link-btn" onClick={() => removeRow(index)}>
            Remove
          </button>
        </div>
      ))}
      <button type="button" className="settings-link-btn" onClick={addRow}>
        Add rule
      </button>
    </div>
  );
}