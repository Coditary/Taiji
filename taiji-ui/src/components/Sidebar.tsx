import { useState } from 'react';
import type { AuthMeResponse, ProjectSessions, ProjectsSidebar } from '../types/protocol';
import type { ConnectionState } from '../lib/ws';
import { canSignOut, isChatOnlyAuth, USER_WORKSPACE_ALIAS } from '../lib/auth';

interface SidebarProps {
  sidebar: ProjectsSidebar | null;
  auth?: AuthMeResponse | null;
  activeProject: string;
  activeSession: string;
  connection: ConnectionState;
  providerLabel: string;
  open: boolean;
  onClose: () => void;
  onSelectSession: (projectRoot: string, sessionId: string) => void;
  onNewSession: (projectRoot: string) => void;
  onDeleteSession: (projectRoot: string, sessionId: string) => void;
  onOpenWorkspace: (path: string) => Promise<void>;
  onOpenSettings: () => void;
  onOpenAccount?: () => void;
  onLogout?: () => void;
  onSessionMenu?: (event: React.MouseEvent, projectRoot: string, sessionId: string) => void;
  onProjectMenu?: (event: React.MouseEvent, projectRoot: string) => void;
}

function selectorToken(raw: string): string {
  return raw.replace(/[/\\ :]/g, '_');
}

function formatRelativeTime(iso: string): string {
  if (!iso) return '';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return '';
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return 'now';
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h`;
  return `${Math.floor(diffSec / 86400)}d`;
}

export function Sidebar({
  sidebar,
  auth,
  activeProject,
  activeSession,
  open,
  onClose,
  onSelectSession,
  onNewSession,
  onDeleteSession,
  onOpenWorkspace,
  onOpenSettings,
  onOpenAccount,
  onLogout,
  onSessionMenu,
  onProjectMenu,
}: SidebarProps) {
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [addingWorkspace, setAddingWorkspace] = useState(false);
  const [workspacePath, setWorkspacePath] = useState('');
  const [workspaceErr, setWorkspaceErr] = useState<string | null>(null);

  const chatOnly = isChatOnlyAuth(auth);
  const showSignOut = canSignOut(auth) && !!onLogout;

  const toggleProject = (root: string) => {
    setCollapsed((prev) => ({ ...prev, [root]: !prev[root] }));
  };

  const handleOpenWorkspaceSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = workspacePath.trim();
    if (!trimmed) return;
    setWorkspaceErr(null);
    try {
      await onOpenWorkspace(trimmed);
      setWorkspacePath('');
      setAddingWorkspace(false);
    } catch (err) {
      setWorkspaceErr(err instanceof Error ? err.message : String(err));
    }
  };

  const renderSessionRow = (projRoot: string, sess: { id: string; name: string; created_at: string }) => {
    const isActive = sess.id === activeSession && projRoot === activeProject;
    return (
      <div
        key={sess.id}
        className={`sb-session-row ${isActive ? 'is-active' : ''}`}
        data-testid={`session.sidebar.session.${selectorToken(sess.id)}`}
      >
        {isActive ? (
          <span className="sb-active-bar" aria-hidden>
            ▎
          </span>
        ) : null}
        <button
          type="button"
          className="sb-session-btn"
          onClick={() => {
            onSelectSession(projRoot, sess.id);
            onClose();
          }}
          onContextMenu={(e) => onSessionMenu?.(e, projRoot, sess.id)}
        >
          <span className="sb-session-name">
            {sess.name || sess.id.slice(0, 8)}
          </span>
          <span className="sb-session-time">
            {formatRelativeTime(sess.created_at)}
          </span>
        </button>
        <button
          type="button"
          className="sb-del-btn"
          title="Delete session"
          aria-label="Delete session"
          onClick={(e) => {
            e.stopPropagation();
            onDeleteSession(projRoot, sess.id);
          }}
        >
          ×
        </button>
      </div>
    );
  };

  const renderGroup = (
    title: string,
    items: ProjectSessions[] | undefined,
    trailing?: { testId: string; label: string; onClick: () => void },
  ) => {
    if ((!items || items.length === 0) && !trailing) return null;
    return (
      <div className="sb-section">
        <div className="sb-section-title">
          <span>{title}</span>
          {trailing ? (
            <button
              type="button"
              className="sb-icon-btn"
              data-testid={trailing.testId}
              title={trailing.label}
              aria-label={trailing.label}
              onClick={trailing.onClick}
            >
              +
            </button>
          ) : null}
        </div>
        {(items ?? []).map((proj) => {
          const isCollapsed = !!collapsed[proj.root];
          return (
            <div key={proj.root} className="sb-project" data-testid={`session.sidebar.project.${selectorToken(proj.root)}`}>
              <div className="sb-project-row" onContextMenu={(e) => onProjectMenu?.(e, proj.root)}>
                <button
                  type="button"
                  className="sb-project-toggle"
                  onClick={() => toggleProject(proj.root)}
                  title={proj.root}
                >
                  <span className="sb-chevron">{isCollapsed ? '▸' : '▾'}</span>
                  <span className="sb-project-name">{proj.name || proj.root}</span>
                </button>
                <button
                  type="button"
                  className="sb-icon-btn"
                  data-testid={`session.sidebar.project.${selectorToken(proj.root)}.new`}
                  title={`New session in ${proj.name}`}
                  aria-label={`New session in ${proj.name}`}
                  onClick={() => {
                    onNewSession(proj.root);
                    onClose();
                  }}
                >
                  +
                </button>
              </div>
              {!isCollapsed && (
                <div className="sb-sessions">
                  {(proj.sessions ?? []).length === 0 ? (
                    <div className="sb-empty">(no chats yet)</div>
                  ) : (
                    (proj.sessions ?? []).map((sess) => renderSessionRow(proj.root, sess))
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    );
  };

  const userGroup = sidebar?.projects?.[0];
  const userRoot = userGroup?.root || USER_WORKSPACE_ALIAS;
  const userSessions = userGroup?.sessions ?? [];

  return (
    <>
      <div className={`sb-backdrop ${open ? 'is-open' : ''}`} onClick={onClose} />
      <aside className={`sidebar ${open ? 'is-open' : ''}`} aria-label="Sessions" data-testid="session.sidebar">
        <div className="sb-header">
          <div className="sb-header-actions">
            {!chatOnly && (
              <button
                type="button"
                className="sb-icon-btn"
                title="Open workspace folder"
                onClick={() => setAddingWorkspace((v) => !v)}
              >
                ⌂
              </button>
            )}
            <button
              type="button"
              className="sb-icon-btn sb-mobile-only"
              title="Close sidebar"
              onClick={onClose}
            >
              ✕
            </button>
          </div>
        </div>

        {!chatOnly && addingWorkspace && (
          <form className="sb-workspace-form" onSubmit={handleOpenWorkspaceSubmit}>
            <input
              type="text"
              className="sb-workspace-input"
              placeholder="/abs/path/to/project"
              value={workspacePath}
              onChange={(e) => setWorkspacePath(e.target.value)}
            />
            <button type="submit" className="sb-workspace-submit">
              Open
            </button>
            {workspaceErr && <div className="sb-workspace-err">{workspaceErr}</div>}
          </form>
        )}

        <div className="sb-scroll">
          {chatOnly ? (
            <div className="sb-section">
              <div className="sb-section-title">
                <span>CHATS</span>
                <button
                  type="button"
                  className="sb-icon-btn"
                  data-testid="session.sidebar.new-chat"
                  title="New chat"
                  aria-label="New chat"
                  onClick={() => {
                    onNewSession(userRoot);
                    onClose();
                  }}
                >
                  +
                </button>
              </div>
              <div className="sb-sessions">
                {userSessions.length === 0 ? (
                  <div className="sb-empty">(no chats yet)</div>
                ) : (
                  userSessions.map((sess) => renderSessionRow(userRoot, sess))
                )}
              </div>
            </div>
          ) : (
            <>
              {renderGroup('FOLDERS', sidebar?.folders ?? [], {
                testId: 'session.sidebar.add-folder',
                label: 'Open workspace folder',
                onClick: () => setAddingWorkspace((v) => !v),
              })}
              {renderGroup(
                'PROJECTS',
                (sidebar?.projects ?? []).filter(
                  (proj) => !(sidebar?.folders ?? []).some((folder) => folder.root === proj.root),
                ),
              )}
              {sidebar &&
                (sidebar.folders ?? []).length === 0 &&
                (sidebar.projects ?? []).length === 0 && (
                  <div className="sb-empty">No projects registered yet.</div>
                )}
            </>
          )}
        </div>

        <div className="sb-footer">
          {!chatOnly && (
            <>
              <button
                type="button"
                className="sb-icon-btn sb-footer-home"
                title="Open workspace folder"
                onClick={() => setAddingWorkspace((v) => !v)}
              >
                ⌂
              </button>
              <button
                type="button"
                className="sb-settings-btn"
                data-testid="session.sidebar.settings"
                onClick={onOpenSettings}
              >
                ⚙ Settings
              </button>
            </>
          )}
          {showSignOut && (
            <div className="sb-account-bar">
              {auth?.username && onOpenAccount && auth.auth_method === 'user' ? (
                <button
                  type="button"
                  className="sb-account-name"
                  data-testid="session.sidebar.account"
                  title="Edit account"
                  onClick={onOpenAccount}
                  style={{ background: 'none', border: 'none', cursor: 'pointer', padding: 0, textAlign: 'left' }}
                >
                  {auth.username}
                </button>
              ) : (
                auth?.username && (
                  <span className="sb-account-name" title={auth.username}>
                    {auth.username}
                  </span>
                )
              )}
              <button
                type="button"
                className="sb-logout-btn"
                data-testid="session.sidebar.logout"
                onClick={onLogout}
              >
                Sign out
              </button>
            </div>
          )}
        </div>
      </aside>
    </>
  );
}
