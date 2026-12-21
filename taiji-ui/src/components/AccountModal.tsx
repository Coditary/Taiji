import { useEffect, useState } from 'react';
import { api } from '../lib/api';

interface AccountModalProps {
  currentUsername: string;
  onClose: () => void;
  onUpdated: (username: string) => void;
}

export function AccountModal({ currentUsername, onClose, onUpdated }: AccountModalProps) {
  const [username, setUsername] = useState(currentUsername);
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [status, setStatus] = useState<string | null>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setStatus(null);

    const nextUsername = username.trim();
    const changingUsername = nextUsername !== currentUsername;
    const changingPassword = newPassword.length > 0 || confirmPassword.length > 0;

    if (!changingUsername && !changingPassword) {
      onClose();
      return;
    }
    if (changingUsername && nextUsername.length < 2) {
      setError('Username must be at least 2 characters.');
      return;
    }
    if (changingPassword) {
      if (!currentPassword) {
        setError('Please enter your current password.');
        return;
      }
      if (newPassword.length < 4) {
        setError('New password must be at least 4 characters.');
        return;
      }
      if (newPassword !== confirmPassword) {
        setError('New passwords do not match.');
        return;
      }
    }

    setSaving(true);
    try {
      const updated = await api.updateMe({
        username: changingUsername ? nextUsername : undefined,
        current_password: changingPassword ? currentPassword : undefined,
        new_password: changingPassword ? newPassword : undefined,
      });
      setCurrentPassword('');
      setNewPassword('');
      setConfirmPassword('');
      setStatus('Profile updated.');
      onUpdated(updated.username);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="modal-backdrop" role="presentation" onClick={onClose}>
      <div
        className="modal settings-modal"
        role="dialog"
        aria-modal="true"
        aria-label="Account"
        data-testid="account.modal"
        onClick={(e) => e.stopPropagation()}
        style={{ maxWidth: 440, height: 'auto' }}
      >
        <div className="settings-header">
          <div className="settings-title">My Account</div>
          <button type="button" className="settings-close" onClick={onClose} aria-label="Close">
            ✕
          </button>
        </div>
        <form className="settings-body" onSubmit={(e) => void handleSubmit(e)}>
          <div className="settings-content" style={{ width: '100%' }}>
            {error && <div className="settings-error">{error}</div>}
            {status && <div className="users-status">{status}</div>}

            <label className="settings-field">
              <span>Username</span>
              <input
                type="text"
                data-testid="account.username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                disabled={saving}
                autoComplete="username"
              />
            </label>

            <div className="settings-section-title" style={{ marginTop: 14 }}>
              Change password (optional)
            </div>

            <label className="settings-field">
              <span>Current password</span>
              <input
                type="password"
                data-testid="account.current-password"
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                disabled={saving}
                autoComplete="current-password"
              />
            </label>
            <label className="settings-field">
              <span>New password</span>
              <input
                type="password"
                data-testid="account.new-password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                disabled={saving}
                autoComplete="new-password"
              />
            </label>
            <label className="settings-field">
              <span>Confirm new password</span>
              <input
                type="password"
                data-testid="account.confirm-password"
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                disabled={saving}
                autoComplete="new-password"
              />
            </label>

            <div className="settings-footer" style={{ marginTop: 16, padding: 0, border: 'none' }}>
              <button type="button" className="settings-link-btn" onClick={onClose} disabled={saving}>
                Cancel
              </button>
              <button type="submit" className="settings-apply" disabled={saving}>
                {saving ? 'Saving…' : 'Save changes'}
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
}
