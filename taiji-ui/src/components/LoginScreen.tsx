import { useState } from 'react';
import { TaijiLogo } from './TaijiLogo';

interface LoginScreenProps {
  lan: boolean;
  hasUsers: boolean;
  signupEnabled?: boolean;
  initialError?: string | null;
  onLogin: (username: string, password: string) => Promise<void>;
  onRegister?: (username: string, password: string) => Promise<void>;
  onPair: (code: string) => Promise<void>;
}

export function LoginScreen({
  lan,
  signupEnabled = true,
  initialError,
  onLogin,
  onRegister,
  onPair,
}: LoginScreenProps) {
  const [mode, setMode] = useState<'account' | 'register' | 'pair'>('account');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [pairCode, setPairCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(initialError ?? null);
  const [notice, setNotice] = useState<string | null>(null);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setNotice(null);
    setBusy(true);
    try {
      if (mode === 'pair') {
        await onPair(pairCode.trim());
      } else if (mode === 'register') {
        if (!onRegister) throw new Error('Account requests are unavailable.');
        if (password.length < 4) {
          throw new Error('Password must be at least 4 characters.');
        }
        if (password !== confirmPassword) {
          throw new Error('Passwords do not match.');
        }
        await onRegister(username.trim(), password);
        setNotice(
          `Request submitted for "${username.trim()}". Ask the host admin to approve your profile, then sign in.`,
        );
        setPassword('');
        setConfirmPassword('');
        setMode('account');
      } else {
        await onLogin(username.trim(), password);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const showTabs = lan || signupEnabled;

  return (
    <div className="auth-screen" data-testid="auth.login-screen">
      <div className="auth-card">
        <div className="auth-logo">
          <TaijiLogo />
        </div>
        <h1 className="auth-title">
          {mode === 'register' ? 'Request a Taiji Profile' : 'Sign in to Taiji'}
        </h1>
        <p className="auth-subtitle">
          {mode === 'pair'
            ? 'Enter the admin pairing code shown on the host computer.'
            : mode === 'register'
              ? 'Choose a username and password. The host admin must approve your request before you can sign in.'
              : 'Use your account credentials to access your private chats.'}
        </p>

        {showTabs && (
          <div className="auth-mode-tabs" role="tablist">
            <button
              type="button"
              role="tab"
              aria-selected={mode === 'account'}
              className={mode === 'account' ? 'is-active' : ''}
              onClick={() => {
                setMode('account');
                setError(null);
              }}
            >
              Sign in
            </button>
            {signupEnabled && (
              <button
                type="button"
                role="tab"
                aria-selected={mode === 'register'}
                className={mode === 'register' ? 'is-active' : ''}
                onClick={() => {
                  setMode('register');
                  setError(null);
                  setNotice(null);
                }}
              >
                Request account
              </button>
            )}
            {lan && (
              <button
                type="button"
                role="tab"
                aria-selected={mode === 'pair'}
                className={mode === 'pair' ? 'is-active' : ''}
                onClick={() => {
                  setMode('pair');
                  setError(null);
                  setNotice(null);
                }}
              >
                Admin code
              </button>
            )}
          </div>
        )}

        <form className="auth-form" onSubmit={(e) => void handleSubmit(e)}>
          {mode === 'pair' ? (
            <label className="auth-field">
              <span>Admin pairing code</span>
              <input
                type="text"
                autoFocus
                value={pairCode}
                onChange={(e) => setPairCode(e.target.value)}
                placeholder="ABCD1234EFGH"
                disabled={busy}
                required
              />
            </label>
          ) : (
            <>
              <label className="auth-field">
                <span>Username</span>
                <input
                  type="text"
                  name="username"
                  autoComplete="username"
                  autoFocus
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  placeholder="username"
                  disabled={busy}
                  required
                />
              </label>
              <label className="auth-field">
                <span>Password</span>
                <input
                  type="password"
                  name="password"
                  autoComplete={mode === 'register' ? 'new-password' : 'current-password'}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder={mode === 'register' ? 'Min. 4 characters' : '••••••••'}
                  disabled={busy}
                  required
                />
              </label>
              {mode === 'register' && (
                <label className="auth-field">
                  <span>Confirm password</span>
                  <input
                    type="password"
                    name="confirmPassword"
                    data-testid="auth.confirm-password"
                    autoComplete="new-password"
                    value={confirmPassword}
                    onChange={(e) => setConfirmPassword(e.target.value)}
                    placeholder="Repeat password"
                    disabled={busy}
                    required
                  />
                </label>
              )}
            </>
          )}

          {notice && (
            <div className="auth-notice" role="status">
              {notice}
            </div>
          )}

          {error && (
            <div className="auth-error" role="alert">
              {error}
            </div>
          )}

          <button type="submit" className="auth-submit" disabled={busy}>
            {busy
              ? mode === 'register'
                ? 'Sending request…'
                : 'Signing in…'
              : mode === 'pair'
                ? 'Pair as admin'
                : mode === 'register'
                  ? 'Request profile'
                  : 'Sign in'}
          </button>
        </form>
      </div>
    </div>
  );
}
