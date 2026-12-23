import { useEffect, useState } from 'react';
import type { ApplyWebSettingsRequest, PermissionRule, WebSettings } from '../types/protocol';
import { api } from '../lib/api';
import { webSettingsToDraft } from '../lib/settingsDraft';
import { UsersSettingsTab } from './UsersSettingsTab';

type AdminSection = 'access' | 'permissions' | 'host_audio';

interface AdminConsoleModalProps {
  projectRoot: string;
  sessionId: string;
  onClose: () => void;
  onApplied?: () => void;
}

export function AdminConsoleModal({
  projectRoot,
  sessionId,
  onClose,
  onApplied,
}: AdminConsoleModalProps) {
  const [section, setSection] = useState<AdminSection>('access');
  const [settings, setSettings] = useState<WebSettings | null>(null);
  const [draft, setDraft] = useState<ApplyWebSettingsRequest | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const hasSession = Boolean(projectRoot && sessionId);

  useEffect(() => {
    if (!hasSession) return;
    let cancelled = false;
    (async () => {
      try {
        const s = await api.getSettings(projectRoot, sessionId, 'chat');
        if (cancelled) return;
        setSettings(s);
        setDraft(webSettingsToDraft(s, projectRoot, sessionId, 'chat'));
      } catch (e) {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [hasSession, projectRoot, sessionId]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const updateRule = (idx: number, partial: Partial<PermissionRule>) => {
    setDraft((d) => {
      if (!d) return d;
      const list = [...(d.permissions ?? [])];
      list[idx] = { ...list[idx], ...partial };
      return { ...d, permissions: list };
    });
  };

  const addRule = () => {
    setDraft((d) =>
      d
        ? {
            ...d,
            permissions: [...(d.permissions ?? []), { action: 'shell', resource: '*', effect: 'ask' }],
          }
        : d,
    );
  };

  const removeRule = (idx: number) => {
    setDraft((d) =>
      d ? { ...d, permissions: (d.permissions ?? []).filter((_, i) => i !== idx) } : d,
    );
  };

  const saveHostConfig = async () => {
    if (!draft) return;
    setSaving(true);
    setError(null);
    try {
      await api.applySettings({
        scope: 'chat',
        project_root: projectRoot,
        session_id: sessionId,
        permissions: draft.permissions,
        stt_driver: draft.stt_driver,
        stt_model: draft.stt_model,
        stt_capture_device: draft.stt_capture_device,
      });
      onApplied?.();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="modal-backdrop" role="presentation" onClick={onClose}>
      <div
        className="settings-modal"
        role="dialog"
        aria-labelledby="admin-console-title"
        data-testid="settings.surface.admin"
        onClick={(e) => e.stopPropagation()}
      >
        <header className="settings-modal-header">
          <h2 id="admin-console-title">Admin Console</h2>
          <button type="button" className="modal-close" onClick={onClose} aria-label="Close">
            ✕
          </button>
        </header>

        <div className="settings-modal-body">
          <nav className="settings-nav">
            <button
              type="button"
              className={section === 'access' ? 'is-active' : ''}
              onClick={() => setSection('access')}
            >
              Web, Users & Groups
            </button>
            <button
              type="button"
              className={section === 'permissions' ? 'is-active' : ''}
              onClick={() => setSection('permissions')}
            >
              Global Permissions
            </button>
            <button
              type="button"
              className={section === 'host_audio' ? 'is-active' : ''}
              onClick={() => setSection('host_audio')}
            >
              Host Audio Hardware
            </button>
          </nav>

          <div className="settings-right-col">
            <div className="settings-form">
              {error && <p className="settings-error">{error}</p>}

              {section === 'access' && <UsersSettingsTab />}

              {section === 'permissions' && (
                <section>
                  <h3>Global Permission Rules</h3>
                  <p className="settings-hint">
                    Host-level rules (action / resource / effect). Non-admins are governed by Groups & Policies instead.
                  </p>
                  {!hasSession && (
                    <p className="settings-hint">Open a session to edit global permission rules.</p>
                  )}
                  {draft && (
                    <>
                      {(draft.permissions ?? []).map((rule, i) => (
                        <div key={i} className="perm-row">
                          <input
                            value={rule.action}
                            placeholder="shell"
                            onChange={(e) => updateRule(i, { action: e.target.value })}
                          />
                          <input
                            value={rule.resource}
                            placeholder="*"
                            onChange={(e) => updateRule(i, { resource: e.target.value })}
                          />
                          <select
                            value={rule.effect}
                            onChange={(e) =>
                              updateRule(i, { effect: e.target.value as PermissionRule['effect'] })
                            }
                          >
                            <option value="ask">ask</option>
                            <option value="allow">allow</option>
                            <option value="deny">deny</option>
                          </select>
                          <button type="button" className="btn-secondary" onClick={() => removeRule(i)}>
                            ×
                          </button>
                        </div>
                      ))}
                      <div className="settings-action-row">
                        <button type="button" className="btn-secondary" onClick={addRule}>
                          + Add rule
                        </button>
                        <button
                          type="button"
                          className="btn-primary"
                          disabled={saving}
                          onClick={() => void saveHostConfig()}
                        >
                          {saving ? 'Saving…' : 'Save Permissions'}
                        </button>
                      </div>
                    </>
                  )}
                </section>
              )}

              {section === 'host_audio' && (
                <section>
                  <h3>Host Speech-to-Text Hardware (Wuji)</h3>
                  <p className="settings-hint">
                    These settings control the server machine&apos;s microphone and local STT model loading. Admin-only.
                  </p>
                  {!hasSession && (
                    <p className="settings-hint">Open a session to configure host audio drivers.</p>
                  )}
                  {draft && (
                    <>
                      <label className="settings-field">
                        STT driver
                        <select
                          value={draft.stt_driver ?? ''}
                          onChange={(e) =>
                            setDraft((d) => (d ? { ...d, stt_driver: e.target.value } : d))
                          }
                        >
                          <option value="">(default)</option>
                          {(settings?.stt_driver_options ?? []).map((opt) => (
                            <option key={opt} value={opt}>
                              {opt}
                            </option>
                          ))}
                        </select>
                      </label>
                      <label className="settings-field">
                        STT model
                        <input
                          value={draft.stt_model ?? ''}
                          placeholder="(driver default)"
                          onChange={(e) =>
                            setDraft((d) => (d ? { ...d, stt_model: e.target.value } : d))
                          }
                        />
                      </label>
                      <label className="settings-field">
                        Capture device
                        <input
                          value={draft.stt_capture_device ?? 'default'}
                          onChange={(e) =>
                            setDraft((d) => (d ? { ...d, stt_capture_device: e.target.value } : d))
                          }
                        />
                      </label>
                      <div className="settings-action-row">
                        <button
                          type="button"
                          className="btn-primary"
                          disabled={saving}
                          onClick={() => void saveHostConfig()}
                        >
                          {saving ? 'Saving…' : 'Save Host Audio'}
                        </button>
                      </div>
                    </>
                  )}
                </section>
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
