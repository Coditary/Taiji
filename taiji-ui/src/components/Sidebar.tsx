import { useState } from 'react';
import type { AuthMeResponse, ProjectSessions, ProjectsSidebar, WorkspaceProject } from '../types/protocol';
import type { ConnectionState } from '../lib/ws';
import { canCreateProjects, canSignOut, isChatOnlyAuth, USER_WORKSPACE_ALIAS } from '../lib/auth';

interface SidebarProps {
  sidebar: ProjectsSidebar | null;
  workspaceProjects?: WorkspaceProject[];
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
  onOpenProjectSettings?: (projectRoot: string) => void;
  onCreateProject?: (name: string) => Promise<void>;
  onDeleteProject?: (projectId: string) => Promise<void>;
  onAddProjectFolder?: (projectId: string, folderPath: string) => Promise<void>;
  onRemoveProjectFolder?: (projectId: string, folderPath: string) => Promise<void>;
  onOpenAdminConsole?: () => void;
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
  workspaceProjects = [],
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
  onOpenProjectSettings,
  onCreateProject,
  onDeleteProject,
  onAddProjectFolder,
  onRemoveProjectFolder,
  onOpenAdminConsole,
  onOpenAccount,
  onLogout,
  onSessionMenu,
  onProjectMenu,
}: SidebarProps) {
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [addingWorkspace, setAddingWorkspace] = useState(false);
  const [workspacePath, setWorkspacePath] = useState('');
  const [workspaceErr, setWorkspaceErr] = useState<string | null>(null);
  const [addingProject, setAddingProject] = useState(false);
  const [newProjectName, setNewProjectName] = useState('');
  const [folderTargetProjectId, setFolderTargetProjectId] = useState<string | null>(null);
  const [newFolderPath, setNewFolderPath] = useState('');

  const chatOnly = isChatOnlyAuth(auth);
  const allowCreateProject = canCreateProjects(auth) && !!onCreateProject;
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
                {onOpenProjectSettings && (
                  <button
                    type="button"
                    className="sb-icon-btn"
                    data-testid={`session.sidebar.project.${selectorToken(proj.root)}.settings`}
                    title={`Project settings for ${proj.name}`}
                    aria-label={`Project settings for ${proj.name}`}
                    onClick={() => {
                      onOpenProjectSettings(proj.root);
                      onClose();
                    }}
                  >
                    ⚙
                  </button>
                )}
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
                allowCreateProject
                  ? {
                      testId: 'session.sidebar.projects.add',
                      label: 'New project',
                      onClick: () => setAddingProject((v) => !v),
                    }
                  : undefined,
              )}
              {sidebar &&
                (sidebar.folders ?? []).length === 0 &&
                (sidebar.projects ?? []).length === 0 &&
                workspaceProjects.length === 0 && (
                  <div className="sb-empty">No projects registered yet.</div>
                )}
            </>
          )}

          {(allowCreateProject || workspaceProjects.length > 0) && (
            <div className="sb-section" data-testid="session.sidebar.standalone-projects">
              <div className="sb-section-title">
                <span>MY PROJECTS</span>
                {allowCreateProject && (
                  <button
                    type="button"
                    className="sb-icon-btn"
                    data-testid="session.sidebar.projects.create"
                    title="New standalone project"
                    aria-label="New standalone project"
                    onClick={() => setAddingProject((v) => !v)}
                  >
                    +
                  </button>
                )}
              </div>
              {addingProject && onCreateProject && (
                <form
                  className="sb-workspace-form"
                  onSubmit={(e) => {
                    e.preventDefault();
                    const trimmed = newProjectName.trim();
                    if (!trimmed) return;
                    void onCreateProject(trimmed).then(() => {
                      setNewProjectName('');
                      setAddingProject(false);
                    });
                  }}
                >
                  <input
                    type="text"
                    className="sb-workspace-input"
                    placeholder="Project name"
                    value={newProjectName}
                    onChange={(e) => setNewProjectName(e.target.value)}
                  />
                  <button type="submit" className="sb-workspace-submit">
                    Create
                  </button>
                </form>
              )}
              {workspaceProjects.map((proj) => (
                <div key={proj.id} className="sb-project" data-testid={`session.sidebar.workspace-project.${proj.id}`}>
                  <div className="sb-project-row">
                    <span className="sb-project-name" title={proj.description || proj.name}>
                      {proj.name}
                    </span>
                    {onAddProjectFolder && (
                      <button
                        type="button"
                        className="sb-icon-btn"
                        title="Add folder"
                        aria-label="Add folder"
                        onClick={() =>
                          setFolderTargetProjectId((cur) => (cur === proj.id ? null : proj.id))
                        }
                      >
                        +
                      </button>
                    )}
                    {onDeleteProject && (
                      <button
                        type="button"
                        className="sb-icon-btn"
                        title="Delete project"
                        aria-label="Delete project"
                        onClick={() => {
                          if (window.confirm(`Delete project "${proj.name}"?`)) {
                            void onDeleteProject(proj.id);
                          }
                        }}
                      >
                        ×
                      </button>
                    )}
                  </div>
                  {folderTargetProjectId === proj.id && onAddProjectFolder && (
                    <form
                      className="sb-workspace-form"
                      onSubmit={(e) => {
                        e.preventDefault();
                        const trimmed = newFolderPath.trim();
                        if (!trimmed) return;
                        void onAddProjectFolder(proj.id, trimmed).then(() => {
                          setNewFolderPath('');
                          setFolderTargetProjectId(null);
                        });
                      }}
                    >
                      <input
                        type="text"
                        className="sb-workspace-input"
                        placeholder="/abs/path/to/folder"
                        value={newFolderPath}
                        onChange={(e) => setNewFolderPath(e.target.value)}
                      />
                      <button type="submit" className="sb-workspace-submit">
                        Add
                      </button>
                    </form>
                  )}
                  {(proj.folders ?? []).length > 0 && (
                    <div className="sb-sessions">
                      {proj.folders.map((folder) => (
                        <div key={folder} className="sb-session-row">
                          <span className="sb-session-name" title={folder}>
                            📁 {folder.split('/').filter(Boolean).pop() || folder}
                          </span>
                          {onRemoveProjectFolder && (
                            <button
                              type="button"
                              className="sb-del-btn"
                              title="Remove folder from project"
                              aria-label="Remove folder from project"
                              onClick={() => void onRemoveProjectFolder(proj.id, folder)}
                            >
                              ×
                            </button>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>

        <div className="sb-footer">
          {!chatOnly && (
            <button
              type="button"
              className="sb-icon-btn sb-footer-home"
              title="Open workspace folder"
              onClick={() => setAddingWorkspace((v) => !v)}
            >
              ⌂
            </button>
          )}
          <button
            type="button"
            className="sb-settings-btn"
            data-testid="session.sidebar.settings"
            onClick={onOpenSettings}
          >
            ⚙ Preferences
          </button>
          {!chatOnly && onOpenAdminConsole && (
            <button
              type="button"
              className="sb-settings-btn sb-admin-btn"
              data-testid="session.sidebar.admin"
              onClick={onOpenAdminConsole}
            >
              🛡 Admin Console
            </button>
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
