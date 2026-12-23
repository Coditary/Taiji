import { useEffect, useMemo, useState } from 'react';
import type {
  ApplyWebSettingsRequest,
  EffectivePolicy,
  ProviderModelOption,
  WebSettings,
} from '../types/protocol';
import { api } from '../lib/api';
import { webSettingsToDraft } from '../lib/settingsDraft';
import { LOOK_PRESETS } from '../lib/settingsSurfaces';

interface ChatInspectorDrawerProps {
  open: boolean;
  projectRoot: string;
  sessionId: string;
  isAdmin?: boolean;
  effectivePolicy?: EffectivePolicy;
  onClose: () => void;
  onApplied: () => void;
}

export function ChatInspectorDrawer({
  open,
  projectRoot,
  sessionId,
  isAdmin = true,
  effectivePolicy,
  onClose,
  onApplied,
}: ChatInspectorDrawerProps) {
  const [settings, setSettings] = useState<WebSettings | null>(null);
  const [projectDefaults, setProjectDefaults] = useState<WebSettings | null>(null);
  const [draft, setDraft] = useState<ApplyWebSettingsRequest | null>(null);
  const [overrides, setOverrides] = useState<Record<string, boolean>>({});
  const [modelOptions, setModelOptions] = useState<ProviderModelOption[]>([]);
  const [lookPreset, setLookPreset] = useState('');
  const [lookExpanded, setLookExpanded] = useState(false);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const activePolicy = effectivePolicy ?? settings?.effective_policy;
  const sp = activePolicy?.settings_policy;
  const res = activePolicy?.resources;

  const canOverrideModel =
    isAdmin || Boolean((sp?.provider_allow?.length ?? 0) > 0 || (sp?.model_allow?.length ?? 0) > 0);
  const canOverrideTemp =
    isAdmin || sp?.temperature_min != null || sp?.temperature_max != null;
  const canOverrideThinking = isAdmin || Boolean(sp?.allow_thinking_level);
  const canOverrideMemory = isAdmin || Boolean(sp?.allow_memory_toggle);
  const canOverrideCouncil =
    isAdmin || Boolean(sp?.allow_council_toggle || activePolicy?.capabilities?.chats?.use_council);
  const canOverrideMcp = isAdmin || (res?.mcp_servers?.allow?.length ?? 0) > 0;
  const canOverrideSkills = isAdmin || (res?.skills_allow?.length ?? 0) > 0;

  useEffect(() => {
    if (!open || !projectRoot || !sessionId) return;
    let cancelled = false;
    (async () => {
      setLoading(true);
      setError(null);
      try {
        const chatSettings = await api.getSettings(projectRoot, sessionId, 'chat');
        let projSettings: WebSettings | null = null;
        if (isAdmin) {
          try {
            projSettings = await api.getSettings(projectRoot, sessionId, 'project');
          } catch {
            projSettings = null;
          }
        }
        if (cancelled) return;
        setSettings(chatSettings);
        setProjectDefaults(projSettings);
        setDraft(webSettingsToDraft(chatSettings, projectRoot, sessionId, 'chat'));
        setModelOptions(
          chatSettings.model_options?.length
            ? chatSettings.model_options
            : (chatSettings.provider_models ?? []).map((id) => ({ id, name: id })),
        );
        const initialOverrides: Record<string, boolean> = {};
        if (projSettings) {
          if (chatSettings.provider !== projSettings.provider) initialOverrides.provider = true;
          if (chatSettings.model !== projSettings.model) initialOverrides.model = true;
          if (chatSettings.temperature_set && chatSettings.temperature !== projSettings.temperature) {
            initialOverrides.temperature = true;
          }
          if (chatSettings.thinking_level !== projSettings.thinking_level) {
            initialOverrides.thinking_level = true;
          }
          if (chatSettings.chain_of_thought !== projSettings.chain_of_thought) {
            initialOverrides.chain_of_thought = true;
          }
          if (chatSettings.memory_enabled !== projSettings.memory_enabled) {
            initialOverrides.memory_enabled = true;
          }
          if (chatSettings.ui_theme !== projSettings.ui_theme) initialOverrides.ui_theme = true;
          if (chatSettings.tool_call_density !== projSettings.tool_call_density) {
            initialOverrides.tool_call_density = true;
          }
        }
        setOverrides(initialOverrides);
      } catch (e) {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [open, projectRoot, sessionId, isAdmin]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  const inheritedLabel = (field: keyof WebSettings, fallbackText?: string) => {
    const val = projectDefaults?.[field];
    const display = fallbackText ?? (val !== undefined && val !== '' ? String(val) : 'default');
    return `Inherited (${display})`;
  };

  const patchOverride = (key: string, partial: Partial<ApplyWebSettingsRequest>) => {
    setOverrides((prev) => ({ ...prev, [key]: true }));
    setDraft((d) => (d ? { ...d, ...partial } : d));
  };

  const resetOverride = (key: keyof WebSettings, extra?: Partial<ApplyWebSettingsRequest>) => {
    setOverrides((prev) => {
      const next = { ...prev };
      delete next[key as string];
      return next;
    });
    if (projectDefaults) {
      setDraft((d) =>
        d
          ? {
              ...d,
              [key]: projectDefaults[key],
              ...extra,
            }
          : d,
      );
    }
  };

  const handleProviderChange = async (nextProvider: string) => {
    patchOverride('provider', { provider: nextProvider });
    try {
      const mres = await api.listProviderModels(nextProvider);
      setModelOptions(mres.models ?? []);
      if (mres.models?.length) {
        patchOverride('model', { provider: nextProvider, model: mres.models[0].id });
      }
    } catch {
      setModelOptions([]);
    }
  };

  const applyLookPreset = (presetId: string) => {
    setLookPreset(presetId);
    const found = LOOK_PRESETS.find((p) => p.id === presetId);
    if (!found) return;
    if (!presetId) {
      resetOverride('tool_call_density');
      resetOverride('file_diff_layout');
      resetOverride('user_message_style');
      resetOverride('assistant_message_style');
      resetOverride('chat_width');
      return;
    }
    setDraft((d) => (d ? { ...d, ...found.patch } : d));
    setOverrides((prev) => ({
      ...prev,
      tool_call_density: true,
      file_diff_layout: true,
      user_message_style: true,
      assistant_message_style: true,
      chat_width: true,
    }));
  };

  const toggleMcp = (server: string) => {
    if (!draft) return;
    const cur = new Set(draft.mcp_enabled ?? []);
    if (cur.has(server)) cur.delete(server);
    else cur.add(server);
    patchOverride('mcp_enabled', { mcp_enabled: Array.from(cur) });
  };

  const toggleSkillDeny = (skill: string) => {
    if (!draft) return;
    const cur = new Set(draft.skills_deny ?? []);
    if (cur.has(skill)) cur.delete(skill);
    else cur.add(skill);
    patchOverride('skills_deny', { skills_deny: Array.from(cur) });
  };

  const availableMcp = useMemo(() => {
    const all = settings?.mcp_available ?? [];
    if (isAdmin) return all;
    const allow = new Set(res?.mcp_servers?.allow ?? []);
    const deny = new Set(res?.mcp_servers?.deny ?? []);
    return all.filter((s) => allow.has(s) && !deny.has(s));
  }, [settings?.mcp_available, isAdmin, res?.mcp_servers]);

  const availableSkills = useMemo(() => {
    const all = settings?.skills_available ?? [];
    if (isAdmin) return all;
    const allow = new Set(res?.skills_allow ?? []);
    return all.filter((s) => allow.has(s));
  }, [settings?.skills_available, isAdmin, res?.skills_allow]);

  const save = async () => {
    if (!draft) return;
    setSaving(true);
    setError(null);
    try {
      const payload: ApplyWebSettingsRequest = {
        scope: 'chat',
        project_root: projectRoot,
        session_id: sessionId,
        session_name: draft.session_name,
      };
      if (canOverrideModel && (overrides.provider || isAdmin)) payload.provider = draft.provider;
      if (canOverrideModel && (overrides.model || isAdmin)) payload.model = draft.model;
      if (canOverrideTemp && (overrides.temperature || draft.temperature_set)) {
        payload.temperature = draft.temperature;
        payload.temperature_set = Boolean(overrides.temperature && draft.temperature_set);
      }
      if (canOverrideThinking) {
        payload.thinking_level = draft.thinking_level;
        payload.chain_of_thought = draft.chain_of_thought;
      }
      if (canOverrideMemory) payload.memory_enabled = draft.memory_enabled;
      if (canOverrideCouncil) {
        payload.council_enabled = draft.council_enabled;
        payload.council_actors = draft.council_actors;
      }
      if (canOverrideMcp) payload.mcp_enabled = draft.mcp_enabled;
      if (canOverrideSkills) payload.skills_deny = draft.skills_deny;
      if (overrides.ui_theme) payload.ui_theme = draft.ui_theme;
      if (overrides.tool_call_density) payload.tool_call_density = draft.tool_call_density;
      if (overrides.file_diff_layout) payload.file_diff_layout = draft.file_diff_layout;
      if (overrides.user_message_style) payload.user_message_style = draft.user_message_style;
      if (overrides.assistant_message_style) {
        payload.assistant_message_style = draft.assistant_message_style;
      }
      if (overrides.chat_width) payload.chat_width = draft.chat_width;
      await api.applySettings(payload);
      onApplied();
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  if (!open) return null;

  return (
    <div className="inspector-backdrop" role="presentation" onClick={onClose}>
      <aside
        className="chat-inspector-drawer"
        role="dialog"
        aria-label="Chat Inspector"
        data-testid="settings.surface.chat"
        onClick={(e) => e.stopPropagation()}
      >
        <header className="inspector-header">
          <div>
            <h2>Chat Inspector</h2>
            <p className="inspector-subtitle">Per-chat overrides (defaults inherited)</p>
          </div>
          <button type="button" className="modal-close" onClick={onClose} aria-label="Close">
            ✕
          </button>
        </header>

        <div className="inspector-body">
          {loading && <p className="settings-hint">Loading…</p>}
          {error && <p className="settings-error">{error}</p>}

          {!loading && draft && (
            <>
              <label className="settings-field">
                Chat name
                <input
                  value={draft.session_name ?? ''}
                  onChange={(e) => setDraft((d) => (d ? { ...d, session_name: e.target.value } : d))}
                />
              </label>

              {canOverrideModel && (
                <section className="inspector-section">
                  <h3>Model Override</h3>
                  <div className="settings-field">
                    <div className="settings-field-head">
                      <span>Provider</span>
                      {overrides.provider ? (
                        <button
                          type="button"
                          className="override-reset-btn"
                          title="Reset to inherited"
                          onClick={() => resetOverride('provider')}
                        >
                          ↺ Reset
                        </button>
                      ) : (
                        <span className="inherited-badge">{inheritedLabel('provider')}</span>
                      )}
                    </div>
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
                  </div>

                  <div className="settings-field">
                    <div className="settings-field-head">
                      <span>Model</span>
                      {overrides.model ? (
                        <button
                          type="button"
                          className="override-reset-btn"
                          title="Reset to inherited"
                          onClick={() => resetOverride('model')}
                        >
                          ↺ Reset
                        </button>
                      ) : (
                        <span className="inherited-badge">{inheritedLabel('model')}</span>
                      )}
                    </div>
                    <select
                      value={draft.model ?? ''}
                      onChange={(e) => patchOverride('model', { model: e.target.value })}
                    >
                      {modelOptions.map((m) => (
                        <option key={m.id} value={m.id}>
                          {m.name !== m.id ? `${m.name} (${m.id})` : m.name}
                        </option>
                      ))}
                    </select>
                  </div>

                  {canOverrideTemp && (
                    <div className="settings-field">
                      <div className="settings-field-head">
                        <span>Temperature</span>
                        {overrides.temperature ? (
                          <button
                            type="button"
                            className="override-reset-btn"
                            title="Reset to inherited"
                            onClick={() => resetOverride('temperature', { temperature_set: false })}
                          >
                            ↺ Reset
                          </button>
                        ) : (
                          <span className="inherited-badge">{inheritedLabel('temperature')}</span>
                        )}
                      </div>
                      <input
                        type="number"
                        step="0.1"
                        value={draft.temperature ?? 0}
                        onChange={(e) =>
                          patchOverride('temperature', {
                            temperature: Number(e.target.value),
                            temperature_set: true,
                          })
                        }
                      />
                    </div>
                  )}

                  {canOverrideThinking && (
                    <div className="settings-field">
                      <div className="settings-field-head">
                        <span>Thinking</span>
                        {overrides.thinking_level ? (
                          <button
                            type="button"
                            className="override-reset-btn"
                            title="Reset to inherited"
                            onClick={() => resetOverride('thinking_level')}
                          >
                            ↺ Reset
                          </button>
                        ) : (
                          <span className="inherited-badge">{inheritedLabel('thinking_level')}</span>
                        )}
                      </div>
                      <select
                        value={draft.thinking_level ?? ''}
                        onChange={(e) =>
                          patchOverride('thinking_level', { thinking_level: e.target.value })
                        }
                      >
                        {(settings?.thinking_levels ?? ['off', 'low', 'medium', 'high']).map((v) => (
                          <option key={v} value={v}>
                            {v}
                          </option>
                        ))}
                      </select>
                    </div>
                  )}
                </section>
              )}

              {(canOverrideMemory || canOverrideCouncil) && (
                <section className="inspector-section">
                  <h3>Behaviour</h3>
                  {canOverrideMemory && (
                    <label className="settings-check">
                      <input
                        type="checkbox"
                        checked={Boolean(draft.memory_enabled)}
                        onChange={(e) =>
                          patchOverride('memory_enabled', { memory_enabled: e.target.checked })
                        }
                      />
                      Memory enabled
                      {overrides.memory_enabled && (
                        <button
                          type="button"
                          className="override-reset-btn"
                          onClick={(e) => {
                            e.preventDefault();
                            resetOverride('memory_enabled');
                          }}
                        >
                          ↺
                        </button>
                      )}
                    </label>
                  )}
                  {canOverrideCouncil && (
                    <>
                      <label className="settings-check">
                        <input
                          type="checkbox"
                          checked={Boolean(draft.council_enabled)}
                          onChange={(e) =>
                            patchOverride('council_enabled', { council_enabled: e.target.checked })
                          }
                        />
                        Council enabled
                      </label>
                      {draft.council_enabled && (
                        <label className="settings-field">
                          Council actors (comma-separated)
                          <input
                            value={(draft.council_actors ?? []).join(', ')}
                            onChange={(e) =>
                              patchOverride('council_actors', {
                                council_actors: e.target.value
                                  .split(',')
                                  .map((s) => s.trim())
                                  .filter(Boolean),
                              })
                            }
                          />
                        </label>
                      )}
                    </>
                  )}
                </section>
              )}

              {(availableMcp.length > 0 || availableSkills.length > 0) && (
                <section className="inspector-section">
                  <h3>Mute for This Chat</h3>
                  <p className="settings-hint">Narrow-only: disable allowed servers or skills here.</p>
                  {availableMcp.map((srv) => (
                    <label key={srv} className="settings-check">
                      <input
                        type="checkbox"
                        checked={(draft.mcp_enabled ?? []).includes(srv)}
                        onChange={() => toggleMcp(srv)}
                      />
                      MCP: {srv}
                    </label>
                  ))}
                  {availableSkills.map((sk) => (
                    <label key={sk} className="settings-check">
                      <input
                        type="checkbox"
                        checked={!(draft.skills_deny ?? []).includes(sk)}
                        onChange={() => toggleSkillDeny(sk)}
                      />
                      Skill: {sk}
                    </label>
                  ))}
                </section>
              )}

              <section className="inspector-section">
                <h3>Look Override</h3>
                <label className="settings-field">
                  Presentation Preset
                  <select value={lookPreset} onChange={(e) => applyLookPreset(e.target.value)}>
                    {LOOK_PRESETS.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.label}
                      </option>
                    ))}
                  </select>
                </label>
                <button
                  type="button"
                  className="settings-link-btn"
                  onClick={() => setLookExpanded((v) => !v)}
                >
                  {lookExpanded ? '▾ Hide look details' : '▸ Customize look for this chat'}
                </button>
                {lookExpanded && (
                  <div className="inspector-look-details">
                    <label className="settings-field">
                      <div className="settings-field-head">
                        <span>Theme</span>
                        {overrides.ui_theme ? (
                          <button
                            type="button"
                            className="override-reset-btn"
                            onClick={() => resetOverride('ui_theme')}
                          >
                            ↺ Reset
                          </button>
                        ) : (
                          <span className="inherited-badge">{inheritedLabel('ui_theme')}</span>
                        )}
                      </div>
                      <select
                        value={draft.ui_theme ?? ''}
                        onChange={(e) => patchOverride('ui_theme', { ui_theme: e.target.value })}
                      >
                        {(settings?.theme_options ?? ['dark']).map((t) => (
                          <option key={t} value={t}>
                            {t}
                          </option>
                        ))}
                      </select>
                    </label>
                    <label className="settings-field">
                      Tool activity
                      <select
                        value={draft.tool_call_density ?? 'subtree'}
                        onChange={(e) =>
                          patchOverride('tool_call_density', { tool_call_density: e.target.value })
                        }
                      >
                        <option value="inline">inline</option>
                        <option value="subtree">subtree</option>
                        <option value="clustered">clustered</option>
                        <option value="ignore">ignore</option>
                      </select>
                    </label>
                  </div>
                )}
              </section>
            </>
          )}
        </div>

        <footer className="inspector-footer">
          <button type="button" className="btn-secondary" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="btn-primary" disabled={saving || loading} onClick={() => void save()}>
            {saving ? 'Saving…' : 'Apply Overrides'}
          </button>
        </footer>
      </aside>
    </div>
  );
}
