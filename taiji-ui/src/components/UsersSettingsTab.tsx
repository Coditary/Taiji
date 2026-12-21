import { useCallback, useEffect, useState } from 'react';
import type { UserRole, UserSummary } from '../types/protocol';
import { api } from '../lib/api';
import { validateNewUserInput } from '../lib/auth';

export function UsersSettingsTab() {
  const [users, setUsers] = useState<UserSummary[]>([]);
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

  const load = useCallback(async () => {
    try {
      setLoading(true);
      setError(null);
      const res = await api.listUsers();
      setUsers(res.users ?? []);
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

  const activeShareUrl = shareMode === 'admin_pair' ? adminPairUrl : loginUrl;

  return (
    <div className="users-panel" data-testid="settings.users.panel">
      <p className="settings-hint">
        Local access on this computer is always Admin. Chat-only users see only their own private
        chats and have no access to folders, projects, or local tools.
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
              <option value="user">Chat-only user</option>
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
                    {u.role === 'admin' ? 'Admin' : 'Chats only'}
                  </span>
                </div>
                <div className="users-row-actions">
                  <select
                    aria-label={`Role for ${u.username}`}
                    value={u.role}
                    disabled={isBusy}
                    onChange={(e) => void handleRoleChange(u, e.target.value as UserRole)}
                  >
                    <option value="user">Chats only</option>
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
