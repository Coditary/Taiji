import { useCallback, useEffect, useState } from 'react';
import type { GroupRecord, UpsertGroupRequest, UserRole, UserSummary } from '../types/protocol';
import { api } from '../lib/api';
import { validateNewUserInput } from '../lib/auth';

function parseCsv(raw: string): string[] {
  return raw
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean);
}

function emptyGroupDraft(): UpsertGroupRequest {
  return {
    name: '',
    description: '',
    capabilities: {
      projects: { create: false, delete_own: false, manage_shared: false },
      chats: { use_council: false, max_council_actors: 0 },
    },
    resources: {
      folders: { allow: [], deny: [] },
      builtin_tools: { allow: [], ask: [], deny: [] },
      mcp_servers: { allow: [], deny: [] },
      skills_allow: [],
      packs_allow: [],
    },
    settings_policy: {
      provider_allow: [],
      model_allow: [],
      template_allow: [],
      max_steps: 0,
      max_tokens: 0,
      max_context_window: 0,
      max_auto_compact_pct: 0,
      allow_disable_auto_compact: false,
      max_stt_sample_rate: 0,
      allow_thinking_level: false,
      allow_system_prompt_extra: false,
      allow_memory_toggle: false,
      allow_decisions_toggle: false,
      allow_council_toggle: false,
      allow_stt_quality: false,
    },
  };
}

export function UsersSettingsTab() {
  const [users, setUsers] = useState<UserSummary[]>([]);
  const [groups, setGroups] = useState<GroupRecord[]>([]);
  const [allowSignup, setAllowSignup] = useState(true);
  const [lanRunning, setLanRunning] = useState(false);
  const [loginUrl, setLoginUrl] = useState('');
  const [adminPairUrl, setAdminPairUrl] = useState('');
  const [pairedDevicesCount, setPairedDevicesCount] = useState(0);
  const [shareMode, setShareMode] = useState<'login' | 'admin_pair'>('login');

  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState<string | null>(null);

  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [role, setRole] = useState<UserRole>('user');
  const [creating, setCreating] = useState(false);

  const [resetUserId, setResetUserId] = useState<string | null>(null);
  const [resetPassword, setResetPassword] = useState('');
  const [confirmDeleteUserId, setConfirmDeleteUserId] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);

  // Group editor state
  const [editingGroupId, setEditingGroupId] = useState<string | null>(null);
  const [groupDraft, setGroupDraft] = useState<UpsertGroupRequest | null>(null);
  const [savingGroup, setSavingGroup] = useState(false);

  const load = useCallback(async () => {
    try {
      setLoading(true);
      setError(null);
      const [res, grpRes] = await Promise.all([
        api.listUsers(),
        api.listGroups().catch(() => ({ groups: [] as GroupRecord[] })),
      ]);
      setUsers(res.users ?? []);
      setGroups(grpRes.groups?.length ? grpRes.groups : res.groups ?? []);
      setAllowSignup(res.allow_signup !== false);
      setLanRunning(!!res.lan_running);
      setLoginUrl(res.login_url ?? '');
      setAdminPairUrl(res.admin_pair_url ?? '');
      setPairedDevicesCount(res.paired_devices_count ?? 0);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const pendingUsers = users.filter((u) => u.status === 'pending');
  const approvedUsers = users.filter((u) => u.status !== 'pending');

  const handleToggleSignup = async () => {
    setError(null);
    setStatus(null);
    const next = !allowSignup;
    try {
      const res = await api.updateAdminSettings({ allow_signup: next });
      setAllowSignup(res.allow_signup);
      setStatus(
        res.allow_signup
          ? 'Profile requests enabled. New guests can request an account for approval.'
          : 'Profile requests disabled.',
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleRevokePaired = async () => {
    setError(null);
    setStatus(null);
    try {
      const res = await api.revokePairedDevices();
      setPairedDevicesCount(0);
      setStatus(
        res.revoked > 0
          ? `Revoked ${res.revoked} paired admin device(s).`
          : 'No paired devices to revoke.',
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const handleApprove = async (user: UserSummary, nextRole: UserRole) => {
    setError(null);
    setStatus(null);
    setBusyId(user.id);
    try {
      const approved = await api.approveUser(user.id, nextRole);
      setUsers((prev) => prev.map((u) => (u.id === approved.id ? approved : u)));
      setStatus(`Approved "${approved.username}" as ${approved.role}.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyId(null);
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setStatus(null);
    const validationErr = validateNewUserInput(username, password);
    if (validationErr) {
      setError(validationErr);
      return;
    }
    if (password !== confirmPassword) {
      setError('Passwords do not match.');
      return;
    }
    setCreating(true);
    try {
      const created = await api.createUser(username.trim(), password, role);
      setUsers((prev) => [...prev, created]);
      setUsername('');
      setPassword('');
      setConfirmPassword('');
      setRole('user');
      setStatus(`Account "${created.username}" created.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setCreating(false);
    }
  };

  const handleRoleChange = async (user: UserSummary, nextRole: UserRole) => {
    setError(null);
    setStatus(null);
    setBusyId(user.id);
    try {
      const updated = await api.updateUser(user.id, { role: nextRole });
      setUsers((prev) => prev.map((u) => (u.id === updated.id ? updated : u)));
      setStatus(`Updated role for "${updated.username}" to ${updated.role}.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyId(null);
    }
  };

  const handleToggleUserGroup = async (user: UserSummary, groupId: string) => {
    const current = user.group_ids ?? [];
    const next = current.includes(groupId)
      ? current.filter((id) => id !== groupId)
      : [...current, groupId];
    setError(null);
    setStatus(null);
    setBusyId(user.id);
    try {
      const updated = await api.updateUser(user.id, {
        group_ids: next.length > 0 ? next : ['default_users'],
      });
      setUsers((prev) => prev.map((u) => (u.id === updated.id ? updated : u)));
      setStatus(`Updated groups for "${updated.username}".`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyId(null);
    }
  };

  const handleResetPassword = async (user: UserSummary) => {
    if (resetPassword.length < 4) {
      setError('Password must be at least 4 characters.');
      return;
    }
    setError(null);
    setStatus(null);
    setBusyId(user.id);
    try {
      await api.updateUser(user.id, { password: resetPassword });
      setResetUserId(null);
      setResetPassword('');
      setStatus(`Password updated for "${user.username}". Active sessions signed out.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyId(null);
    }
  };

  const handleDelete = async (user: UserSummary) => {
    setError(null);
    setStatus(null);
    setBusyId(user.id);
    try {
      await api.deleteUser(user.id);
      setUsers((prev) => prev.filter((u) => u.id !== user.id));
      setConfirmDeleteUserId((prev) => (prev === user.id ? null : prev));
      setStatus(
        user.status === 'pending'
          ? `Rejected profile request "${user.username}".`
          : `Deleted account "${user.username}".`,
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyId(null);
    }
  };

  const startEditGroup = (g: GroupRecord) => {
    setEditingGroupId(g.id);
    setGroupDraft({
      id: g.id,
      name: g.name,
      description: g.description ?? '',
      capabilities: structuredClone(g.capabilities),
      resources: structuredClone(g.resources),
      settings_policy: structuredClone(g.settings_policy),
    });
  };

  const handleSaveGroup = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!groupDraft) return;
    if (groupDraft.name.trim().length < 2) {
      setError('Group name must be at least 2 characters.');
      return;
    }
    setSavingGroup(true);
    setError(null);
    setStatus(null);
    try {
      if (editingGroupId && editingGroupId !== '__new__') {
        const updated = await api.updateGroup(editingGroupId, groupDraft);
        setGroups((prev) => prev.map((g) => (g.id === updated.id ? updated : g)));
        setStatus(`Updated group "${updated.name}".`);
      } else {
        const created = await api.createGroup(groupDraft);
        setGroups((prev) => [...prev, created]);
        setStatus(`Created group "${created.name}".`);
      }
      setEditingGroupId(null);
      setGroupDraft(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingGroup(false);
    }
  };

  const handleDeleteGroup = async (g: GroupRecord) => {
    if (g.builtin) return;
    setError(null);
    setStatus(null);
    try {
      await api.deleteGroup(g.id);
      setGroups((prev) => prev.filter((item) => item.id !== g.id));
      setStatus(`Deleted group "${g.name}".`);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const activeShareUrl = shareMode === 'admin_pair' ? adminPairUrl : loginUrl;

  return (
    <div className="users-panel" data-testid="settings.users.panel">
      <p className="settings-hint">
        Local access on this computer is always Admin. Non-admin users always have access to their
        own personal UX settings; groups grant additional models, caps, tools, folders, and project
        capabilities.
      </p>

      {error && <div className="settings-error">{error}</div>}
      {status && <div className="users-status">{status}</div>}

      {lanRunning && (
        <div className="users-lan-box" data-testid="settings.users.qr">
          <div className="settings-section-title">LAN access &amp; sharing</div>
          <div className="users-lan-controls">
            <select
              data-testid="settings.users.qr-mode"
              value={shareMode}
              onChange={(e) => setShareMode(e.target.value as 'login' | 'admin_pair')}
            >
              <option value="login">Normal (Login page)</option>
              <option value="admin_pair">Admin (Direct pairing link)</option>
            </select>
            <button
              type="button"
              className="settings-link-btn"
              onClick={() => {
                if (activeShareUrl && navigator.clipboard) {
                  void navigator.clipboard.writeText(activeShareUrl);
                  setStatus('Copied LAN link to clipboard.');
                }
              }}
            >
              Copy link
            </button>
            <button
              type="button"
              className="settings-link-btn users-del-btn"
              data-testid="settings.users.revoke-paired"
              onClick={() => void handleRevokePaired()}
            >
              Revoke paired ({pairedDevicesCount})
            </button>
          </div>
          {activeShareUrl && <code className="users-lan-url">{activeShareUrl}</code>}
          {shareMode === 'admin_pair' && (
            <p className="settings-hint">
              Admin direct link grants full Admin access to folders and settings — share only with
              your own devices.
            </p>
          )}
        </div>
      )}

      <div className="users-signup-row">
        <label className="settings-toggle">
          <input
            type="checkbox"
            data-testid="settings.users.allow-signup"
            checked={allowSignup}
            onChange={() => void handleToggleSignup()}
          />
          <span>Allow guests to request a new profile (requires Admin approval)</span>
        </label>
      </div>

      {/* Groups & Policy Envelope */}
      <div className="settings-section-title" style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
        <span>Groups &amp; policies ({groups.length})</span>
        <button
          type="button"
          className="settings-link-btn"
          data-testid="settings.groups.new"
          onClick={() => {
            setEditingGroupId('__new__');
            setGroupDraft(emptyGroupDraft());
          }}
        >
          + New group
        </button>
      </div>

      <div className="users-list" data-testid="settings.groups.list">
        {groups.map((g) => (
          <div key={g.id} className="users-row">
            <div className="users-row-main">
              <div className="users-row-info">
                <span className="users-row-name">{g.name}</span>
                {g.builtin && <span className="users-role-badge">Default</span>}
                {g.capabilities.projects.create && <span className="users-role-badge">Projects</span>}
                {g.settings_policy.model_allow.length > 0 && (
                  <span className="users-role-badge">
                    {g.settings_policy.model_allow.length} model(s)
                  </span>
                )}
              </div>
              <div className="users-row-actions">
                <button type="button" className="settings-link-btn" onClick={() => startEditGroup(g)}>
                  Edit
                </button>
                {!g.builtin && (
                  <button
                    type="button"
                    className="settings-link-btn users-del-btn"
                    onClick={() => void handleDeleteGroup(g)}
                  >
                    Delete
                  </button>
                )}
              </div>
            </div>
            {g.description && <div className="settings-hint">{g.description}</div>}
          </div>
        ))}
      </div>

      {groupDraft && (
        <form className="users-create-form" data-testid="settings.groups.editor" onSubmit={(e) => void handleSaveGroup(e)}>
          <div className="settings-section-title">
            {editingGroupId === '__new__' ? 'Create group' : `Edit group: ${groupDraft.name}`}
          </div>
          <div className="users-create-grid">
            <label className="settings-field">
              <span>Name</span>
              <input
                value={groupDraft.name}
                onChange={(e) => setGroupDraft({ ...groupDraft, name: e.target.value })}
                placeholder="e.g. Developers"
              />
            </label>
            <label className="settings-field">
              <span>Description</span>
              <input
                value={groupDraft.description ?? ''}
                onChange={(e) => setGroupDraft({ ...groupDraft, description: e.target.value })}
                placeholder="What this group can do"
              />
            </label>
          </div>
          <div className="settings-hint" style={{ marginTop: 8 }}>Capabilities</div>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12 }}>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.capabilities.projects.create}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    capabilities: {
                      ...groupDraft.capabilities,
                      projects: { ...groupDraft.capabilities.projects, create: e.target.checked },
                    },
                  })
                }
              />
              Create projects
            </label>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.capabilities.projects.delete_own}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    capabilities: {
                      ...groupDraft.capabilities,
                      projects: { ...groupDraft.capabilities.projects, delete_own: e.target.checked },
                    },
                  })
                }
              />
              Delete own projects
            </label>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.capabilities.chats.use_council}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    capabilities: {
                      ...groupDraft.capabilities,
                      chats: { ...groupDraft.capabilities.chats, use_council: e.target.checked },
                    },
                  })
                }
              />
              Use Council
            </label>
          </div>
          <div className="users-create-grid" style={{ marginTop: 8 }}>
            <label className="settings-field">
              <span>Allowed providers (CSV)</span>
              <input
                value={groupDraft.settings_policy.provider_allow.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      provider_allow: parseCsv(e.target.value),
                    },
                  })
                }
                placeholder="e.g. openai, ollama"
              />
            </label>
            <label className="settings-field">
              <span>Allowed models (CSV)</span>
              <input
                value={groupDraft.settings_policy.model_allow.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      model_allow: parseCsv(e.target.value),
                    },
                  })
                }
                placeholder="e.g. gpt-4o-mini, qwen2.5"
              />
            </label>
            <label className="settings-field">
              <span>Max steps cap (0 = locked)</span>
              <input
                type="number"
                min={0}
                value={groupDraft.settings_policy.max_steps}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      max_steps: Number(e.target.value),
                    },
                  })
                }
              />
            </label>
            <label className="settings-field">
              <span>Max tokens cap (0 = locked)</span>
              <input
                type="number"
                min={0}
                step={256}
                value={groupDraft.settings_policy.max_tokens}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      max_tokens: Number(e.target.value),
                    },
                  })
                }
              />
            </label>
            <label className="settings-field">
              <span>Allowed folders (CSV)</span>
              <input
                value={groupDraft.resources.folders.allow.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    resources: {
                      ...groupDraft.resources,
                      folders: { ...groupDraft.resources.folders, allow: parseCsv(e.target.value) },
                    },
                  })
                }
                placeholder="/workspace/team"
              />
            </label>
            <label className="settings-field">
              <span>Denied folders (CSV)</span>
              <input
                value={groupDraft.resources.folders.deny.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    resources: {
                      ...groupDraft.resources,
                      folders: { ...groupDraft.resources.folders, deny: parseCsv(e.target.value) },
                    },
                  })
                }
                placeholder="/workspace/secrets"
              />
            </label>
            <label className="settings-field">
              <span>Allowed tools (CSV)</span>
              <input
                value={groupDraft.resources.builtin_tools.allow.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    resources: {
                      ...groupDraft.resources,
                      builtin_tools: {
                        ...groupDraft.resources.builtin_tools,
                        allow: parseCsv(e.target.value),
                      },
                    },
                  })
                }
                placeholder="read_file, search"
              />
            </label>
            <label className="settings-field">
              <span>Denied tools (CSV)</span>
              <input
                value={groupDraft.resources.builtin_tools.deny.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    resources: {
                      ...groupDraft.resources,
                      builtin_tools: {
                        ...groupDraft.resources.builtin_tools,
                        deny: parseCsv(e.target.value),
                      },
                    },
                  })
                }
                placeholder="shell"
              />
            </label>
            <label className="settings-field">
              <span>Ask tools (CSV)</span>
              <input
                value={groupDraft.resources.builtin_tools.ask.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    resources: {
                      ...groupDraft.resources,
                      builtin_tools: {
                        ...groupDraft.resources.builtin_tools,
                        ask: parseCsv(e.target.value),
                      },
                    },
                  })
                }
                placeholder="write_file, edit_file"
              />
            </label>
            <label className="settings-field">
              <span>Allowed MCP servers (CSV)</span>
              <input
                value={groupDraft.resources.mcp_servers.allow.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    resources: {
                      ...groupDraft.resources,
                      mcp_servers: {
                        ...groupDraft.resources.mcp_servers,
                        allow: parseCsv(e.target.value),
                      },
                    },
                  })
                }
                placeholder="git, docs"
              />
            </label>
            <label className="settings-field">
              <span>Denied MCP servers (CSV)</span>
              <input
                value={groupDraft.resources.mcp_servers.deny.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    resources: {
                      ...groupDraft.resources,
                      mcp_servers: {
                        ...groupDraft.resources.mcp_servers,
                        deny: parseCsv(e.target.value),
                      },
                    },
                  })
                }
                placeholder="prod-db"
              />
            </label>
            <label className="settings-field">
              <span>Allowed skills (CSV)</span>
              <input
                value={groupDraft.resources.skills_allow.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    resources: { ...groupDraft.resources, skills_allow: parseCsv(e.target.value) },
                  })
                }
                placeholder="code-review"
              />
            </label>
            <label className="settings-field">
              <span>Allowed context packs (CSV)</span>
              <input
                value={groupDraft.resources.packs_allow.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    resources: { ...groupDraft.resources, packs_allow: parseCsv(e.target.value) },
                  })
                }
                placeholder="engineering-*"
              />
            </label>
            <label className="settings-field">
              <span>Allowed templates (CSV)</span>
              <input
                value={groupDraft.settings_policy.template_allow.join(', ')}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      template_allow: parseCsv(e.target.value),
                    },
                  })
                }
                placeholder="default"
              />
            </label>
            <label className="settings-field">
              <span>Max context window (0 = locked)</span>
              <input
                type="number"
                min={0}
                step={1024}
                value={groupDraft.settings_policy.max_context_window}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      max_context_window: Number(e.target.value),
                    },
                  })
                }
              />
            </label>
            <label className="settings-field">
              <span>Max auto-compact % (min 50 when enabled)</span>
              <input
                type="number"
                min={0}
                max={100}
                value={groupDraft.settings_policy.max_auto_compact_pct}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      max_auto_compact_pct: Number(e.target.value),
                    },
                  })
                }
              />
            </label>
            <label className="settings-field">
              <span>Max STT sample rate Hz (0 = locked)</span>
              <input
                type="number"
                min={0}
                max={48000}
                step={1000}
                value={groupDraft.settings_policy.max_stt_sample_rate}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      max_stt_sample_rate: Number(e.target.value),
                    },
                  })
                }
              />
            </label>
            <label className="settings-field">
              <span>Max council actors (0 = default)</span>
              <input
                type="number"
                min={0}
                max={16}
                value={groupDraft.capabilities.chats.max_council_actors}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    capabilities: {
                      ...groupDraft.capabilities,
                      chats: {
                        ...groupDraft.capabilities.chats,
                        max_council_actors: Number(e.target.value),
                      },
                    },
                  })
                }
              />
            </label>
          </div>
          <p className="settings-hint" style={{ marginTop: 6 }}>
            Note: host command tools (<code>shell</code>, <code>bg_process</code>, <code>run_tests</code>,{' '}
            <code>verify</code>, <code>git_inspect</code>, <code>read_lints</code>) are always blocked for
            non-admins until sandbox mode is enabled.
          </p>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12, marginTop: 8 }}>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.settings_policy.allow_disable_auto_compact}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      allow_disable_auto_compact: e.target.checked,
                    },
                  })
                }
              />
              Allow disabling auto-compact (0)
            </label>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.settings_policy.allow_council_toggle}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      allow_council_toggle: e.target.checked,
                    },
                  })
                }
              />
              Council toggle
            </label>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.settings_policy.allow_stt_quality}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      allow_stt_quality: e.target.checked,
                    },
                  })
                }
              />
              STT quality
            </label>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.settings_policy.allow_thinking_level}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      allow_thinking_level: e.target.checked,
                    },
                  })
                }
              />
              Thinking level
            </label>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.settings_policy.allow_memory_toggle}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      allow_memory_toggle: e.target.checked,
                    },
                  })
                }
              />
              Memory toggle
            </label>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.settings_policy.allow_decisions_toggle}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      allow_decisions_toggle: e.target.checked,
                    },
                  })
                }
              />
              Decisions toggle
            </label>
            <label className="settings-toggle">
              <input
                type="checkbox"
                checked={groupDraft.settings_policy.allow_system_prompt_extra}
                onChange={(e) =>
                  setGroupDraft({
                    ...groupDraft,
                    settings_policy: {
                      ...groupDraft.settings_policy,
                      allow_system_prompt_extra: e.target.checked,
                    },
                  })
                }
              />
              System prompt extra
            </label>
          </div>
          <div style={{ display: 'flex', gap: 8, marginTop: 10 }}>
            <button type="submit" className="settings-apply" disabled={savingGroup}>
              {savingGroup ? 'Saving…' : 'Save group'}
            </button>
            <button
              type="button"
              className="settings-link-btn"
              onClick={() => {
                setEditingGroupId(null);
                setGroupDraft(null);
              }}
            >
              Cancel
            </button>
          </div>
        </form>
      )}

      {pendingUsers.length > 0 && (
        <div className="users-pending-section" data-testid="settings.users.pending">
          <div className="settings-section-title">
            Pending profile requests ({pendingUsers.length})
          </div>
          <div className="users-list">
            {pendingUsers.map((u) => {
              const isBusy = busyId === u.id;
              return (
                <div key={u.id} className="users-row is-pending">
                  <div className="users-row-main">
                    <div className="users-row-info">
                      <span className="users-row-name">{u.username}</span>
                      <span className="users-role-badge is-pending">Pending</span>
                    </div>
                    <div className="users-row-actions">
                      <button
                        type="button"
                        className="settings-apply"
                        disabled={isBusy}
                        onClick={() => void handleApprove(u, 'user')}
                      >
                        Approve (Chats)
                      </button>
                      <button
                        type="button"
                        className="settings-link-btn"
                        disabled={isBusy}
                        onClick={() => void handleApprove(u, 'admin')}
                      >
                        Approve (Admin)
                      </button>
                      <button
                        type="button"
                        className="settings-link-btn users-del-btn"
                        disabled={isBusy}
                        onClick={() => void handleDelete(u)}
                      >
                        Reject
                      </button>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      <form className="users-create-form" onSubmit={(e) => void handleCreate(e)}>
        <div className="settings-section-title">Create account</div>
        <div className="users-create-grid">
          <label className="settings-field">
            <span>Username</span>
            <input
              type="text"
              data-testid="settings.users.username"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="e.g. alex"
              disabled={creating}
            />
          </label>
          <label className="settings-field">
            <span>Password</span>
            <input
              type="password"
              data-testid="settings.users.password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="Min. 4 characters"
              disabled={creating}
            />
          </label>
          <label className="settings-field">
            <span>Confirm password</span>
            <input
              type="password"
              data-testid="settings.users.password-confirm"
              value={confirmPassword}
              onChange={(e) => setConfirmPassword(e.target.value)}
              placeholder="Repeat password"
              disabled={creating}
            />
          </label>
          <label className="settings-field">
            <span>Role</span>
            <select
              data-testid="settings.users.role"
              value={role}
              onChange={(e) => setRole(e.target.value as UserRole)}
              disabled={creating}
            >
              <option value="user">User (groups)</option>
              <option value="admin">Admin</option>
            </select>
          </label>
        </div>
        <button type="submit" className="settings-apply users-create-btn" disabled={creating}>
          {creating ? 'Creating…' : '+ Add account'}
        </button>
      </form>

      <div className="settings-section-title">Accounts</div>
      <div className="users-list" data-testid="settings.users.list">
        {loading && <p className="settings-hint">Loading accounts…</p>}
        {!loading && approvedUsers.length === 0 && (
          <p className="settings-hint">No approved remote accounts yet.</p>
        )}
        {approvedUsers.map((u) => {
          const isBusy = busyId === u.id;
          const isResetting = resetUserId === u.id;
          return (
            <div key={u.id} className="users-row">
              <div className="users-row-main">
                <div className="users-row-info">
                  <span className="users-row-name">{u.username}</span>
                  <span className={`users-role-badge is-${u.role}`}>
                    {u.role === 'admin' ? 'Admin' : 'User'}
                  </span>
                </div>
                <div className="users-row-actions">
                  <select
                    aria-label={`Role for ${u.username}`}
                    value={u.role}
                    disabled={isBusy}
                    onChange={(e) => void handleRoleChange(u, e.target.value as UserRole)}
                  >
                    <option value="user">User (groups)</option>
                    <option value="admin">Admin</option>
                  </select>
                  <button
                    type="button"
                    className="settings-link-btn"
                    disabled={isBusy}
                    onClick={() => {
                      setResetUserId(isResetting ? null : u.id);
                      setResetPassword('');
                    }}
                  >
                    {isResetting ? 'Cancel' : 'Reset password'}
                  </button>
                  {confirmDeleteUserId === u.id ? (
                    <>
                      <button
                        type="button"
                        className="settings-link-btn users-del-btn"
                        disabled={isBusy}
                        onClick={() => void handleDelete(u)}
                      >
                        Confirm delete
                      </button>
                      <button
                        type="button"
                        className="settings-link-btn"
                        disabled={isBusy}
                        onClick={() => setConfirmDeleteUserId(null)}
                      >
                        Cancel
                      </button>
                    </>
                  ) : (
                    <button
                      type="button"
                      className="settings-link-btn users-del-btn"
                      disabled={isBusy}
                      onClick={() => setConfirmDeleteUserId(u.id)}
                    >
                      Delete
                    </button>
                  )}
                </div>
              </div>
              {u.role !== 'admin' && groups.length > 0 && (
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 10, marginTop: 6 }}>
                  {groups.map((g) => (
                    <label key={g.id} className="settings-toggle" style={{ fontSize: '0.75rem' }}>
                      <input
                        type="checkbox"
                        disabled={isBusy}
                        checked={(u.group_ids ?? ['default_users']).includes(g.id)}
                        onChange={() => void handleToggleUserGroup(u, g.id)}
                      />
                      <span>{g.name}</span>
                    </label>
                  ))}
                </div>
              )}
              {isResetting && (
                <div className="users-reset-bar">
                  <input
                    type="password"
                    placeholder="New password (min. 4 chars)"
                    value={resetPassword}
                    onChange={(e) => setResetPassword(e.target.value)}
                    disabled={isBusy}
                  />
                  <button
                    type="button"
                    className="settings-apply"
                    disabled={isBusy}
                    onClick={() => void handleResetPassword(u)}
                  >
                    Save password
                  </button>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}
