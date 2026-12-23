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
  onOpenSearch?: () => void;
  onOpenProjectSettings?: (projectRoot: string) => void;
  onReorderSections?: (sections: string[]) => void;
  onReorderGroups?: (kind: 'folders' | 'projects', roots: string[]) => void;
  onMoveSession?: (fromRoot: string, toRoot: string, sessionId: string, toIndex: number) => void;
  onOpenAdminConsole?: () => void;
  onOpenAccount?: () => void;
  onLogout?: () => void;
  onSessionMenu?: (event: React.MouseEvent, projectRoot: string, sessionId: string) => void;
  onProjectMenu?: (event: React.MouseEvent, projectRoot: string) => void;
}

type SectionId = 'chats' | 'folders' | 'projects';

type DragPayload =
  | { kind: 'section'; id: SectionId }
  | { kind: 'group'; groupKind: 'folders' | 'projects'; root: string }
  | { kind: 'session'; fromRoot: string; sessionId: string };

type DropTarget = { key: string; pos: 'before' | 'after' | 'inside' };

const DEFAULT_SECTION_ORDER: SectionId[] = ['chats', 'folders', 'projects'];

function normalizeSectionOrder(raw?: string[]): SectionId[] {
  const valid = new Set<SectionId>(DEFAULT_SECTION_ORDER);
  const out: SectionId[] = [];
  for (const item of raw ?? []) {
    const k = item.trim().toLowerCase() as SectionId;
    if (valid.has(k) && !out.includes(k)) {
      out.push(k);
    }
  }
  for (const def of DEFAULT_SECTION_ORDER) {
    if (!out.includes(def)) out.push(def);
  }
  return out;
}

function reorderList<T>(items: T[], fromIdx: number, toIdx: number): T[] {
  if (fromIdx < 0 || fromIdx >= items.length) return items;
  const next = items.slice();
  const [moved] = next.splice(fromIdx, 1);
  const clamped = Math.max(0, Math.min(next.length, toIdx));
  next.splice(clamped, 0, moved);
  return next;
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
  onOpenSearch,
  onOpenProjectSettings,
  onReorderSections,
  onReorderGroups,
  onMoveSession,
  onOpenAdminConsole,
  onOpenAccount,
  onLogout,
  onSessionMenu,
  onProjectMenu,
}: SidebarProps) {
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [collapsedSections, setCollapsedSections] = useState<Partial<Record<SectionId, boolean>>>({});
  const [addingWorkspace, setAddingWorkspace] = useState(false);
  const [workspacePath, setWorkspacePath] = useState('');
  const [workspaceErr, setWorkspaceErr] = useState<string | null>(null);
  const [drag, setDrag] = useState<DragPayload | null>(null);
  const [dropTarget, setDropTarget] = useState<DropTarget | null>(null);

  const chatOnly = isChatOnlyAuth(auth);
  const showSignOut = canSignOut(auth) && !!onLogout;
  const sectionOrder = normalizeSectionOrder(sidebar?.section_order);
  const foldersList = sidebar?.folders ?? [];
  const projectsList = (sidebar?.projects ?? []).filter(
    (proj) => !foldersList.some((folder) => folder.root === proj.root),
  );
  const userGroup = sidebar?.projects?.[0];
  const userRoot = chatOnly ? userGroup?.root || USER_WORKSPACE_ALIAS : USER_WORKSPACE_ALIAS;
  const userSessions = chatOnly ? userGroup?.sessions ?? [] : sidebar?.chats ?? [];

  const clearDrag = () => {
    setDrag(null);
    setDropTarget(null);
  };

  const dropClass = (key: string) => {
    if (!dropTarget || dropTarget.key !== key) return '';
    return `is-drop-${dropTarget.pos}`;
  };

  const getPointerHalf = (e: React.DragEvent): 'before' | 'after' => {
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    return e.clientY - rect.top < rect.height / 2 ? 'before' : 'after';
  };

  const sessionsForRoot = (root: string) => {
    if (root === userRoot) return userSessions;
    const match = [...foldersList, ...projectsList].find((p) => p.root === root);
    return match?.sessions ?? [];
  };

  const commitSessionDrop = (targetRoot: string, rawIndex: number) => {
    if (!drag || drag.kind !== 'session') return;
    const srcList = sessionsForRoot(drag.fromRoot);
    const fromIdx = srcList.findIndex((s) => s.id === drag.sessionId);
    let toIdx = rawIndex;
    if (drag.fromRoot === targetRoot && fromIdx >= 0 && fromIdx < toIdx) {
      toIdx -= 1;
    }
    if (drag.fromRoot === targetRoot && fromIdx === toIdx) return;
    onMoveSession?.(drag.fromRoot, targetRoot, drag.sessionId, Math.max(0, toIdx));
  };

  const commitSectionDrop = (targetSection: SectionId, pos: 'before' | 'after') => {
    if (!drag || drag.kind !== 'section' || drag.id === targetSection) return;
    const fromIdx = sectionOrder.indexOf(drag.id);
    const targetIdx = sectionOrder.indexOf(targetSection);
    if (fromIdx < 0 || targetIdx < 0) return;
    let toIdx = pos === 'before' ? targetIdx : targetIdx + 1;
    if (fromIdx < toIdx) toIdx -= 1;
    if (fromIdx === toIdx) return;
    onReorderSections?.(reorderList(sectionOrder, fromIdx, toIdx));
  };

  const commitGroupDrop = (
    groupKind: 'folders' | 'projects',
    targetRoot: string,
    pos: 'before' | 'after',
  ) => {
    if (!drag || drag.kind !== 'group' || drag.groupKind !== groupKind || drag.root === targetRoot) {
      return;
    }
    const list = groupKind === 'folders' ? foldersList : projectsList;
    const roots = list.map((p) => p.root);
    const fromIdx = roots.indexOf(drag.root);
    const targetIdx = roots.indexOf(targetRoot);
    if (fromIdx < 0 || targetIdx < 0) return;
    let toIdx = pos === 'before' ? targetIdx : targetIdx + 1;
    if (fromIdx < toIdx) toIdx -= 1;
    if (fromIdx === toIdx) return;
    onReorderGroups?.(groupKind, reorderList(roots, fromIdx, toIdx));
  };

  const toggleProject = (root: string) => {
    setCollapsed((prev) => ({ ...prev, [root]: !prev[root] }));
  };

  const toggleSection = (id: SectionId) => {
    setCollapsedSections((prev) => ({ ...prev, [id]: !prev[id] }));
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

  const renderSessionRow = (
    projRoot: string,
    sess: { id: string; name: string; created_at: string; updated_at?: string },
    index: number,
  ) => {
    const isActive = sess.id === activeSession && projRoot === activeProject;
    const isDragging = drag?.kind === 'session' && drag.sessionId === sess.id && drag.fromRoot === projRoot;
    const targetKey = `session:${projRoot}:${sess.id}`;
    return (
      <div
        key={sess.id}
        className={`sb-session-row ${isActive ? 'is-active' : ''} ${isDragging ? 'is-dragging' : ''} ${dropClass(targetKey)}`}
        data-testid={`session.sidebar.session.${selectorToken(sess.id)}`}
        draggable
        onDragStart={(e) => {
          e.stopPropagation();
          e.dataTransfer.effectAllowed = 'move';
          e.dataTransfer.setData('text/plain', sess.id);
          setDrag({ kind: 'session', fromRoot: projRoot, sessionId: sess.id });
        }}
        onDragOver={(e) => {
          if (!drag || drag.kind !== 'session') return;
          e.preventDefault();
          e.stopPropagation();
          e.dataTransfer.dropEffect = 'move';
          setDropTarget({ key: targetKey, pos: getPointerHalf(e) });
        }}
        onDrop={(e) => {
          if (!drag || drag.kind !== 'session') return;
          e.preventDefault();
          e.stopPropagation();
          const pos = getPointerHalf(e);
          commitSessionDrop(projRoot, pos === 'before' ? index : index + 1);
          clearDrag();
        }}
        onDragEnd={clearDrag}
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
            {formatRelativeTime(sess.updated_at || sess.created_at)}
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
    groupKind: 'folders' | 'projects',
    title: string,
    items: ProjectSessions[],
    trailing?: { testId: string; label: string; onClick: () => void },
  ) => {
    if (items.length === 0 && !trailing) return null;
    const sectionKey = `section:${groupKind}`;
    const isSectionDragging = drag?.kind === 'section' && drag.id === groupKind;
    const isSectionCollapsed = !!collapsedSections[groupKind];
    return (
      <div className="sb-section" key={groupKind} data-testid={`session.sidebar.section.${groupKind}`}>
        <div
          className={`sb-section-title ${isSectionCollapsed ? 'is-collapsed' : ''} ${isSectionDragging ? 'is-dragging' : ''} ${dropClass(sectionKey)}`}
          onClick={() => toggleSection(groupKind)}
          draggable={!chatOnly}
          onDragStart={(e) => {
            if (chatOnly) return;
            e.dataTransfer.effectAllowed = 'move';
            e.dataTransfer.setData('text/plain', groupKind);
            setDrag({ kind: 'section', id: groupKind });
          }}
          onDragOver={(e) => {
            if (!drag || drag.kind !== 'section') return;
            e.preventDefault();
            e.dataTransfer.dropEffect = 'move';
            setDropTarget({ key: sectionKey, pos: getPointerHalf(e) });
          }}
          onDrop={(e) => {
            if (!drag || drag.kind !== 'section') return;
            e.preventDefault();
            commitSectionDrop(groupKind, getPointerHalf(e));
            clearDrag();
          }}
          onDragEnd={clearDrag}
        >
          <button
            type="button"
            className="sb-section-toggle"
            aria-expanded={!isSectionCollapsed}
            onClick={(e) => {
              e.stopPropagation();
              toggleSection(groupKind);
            }}
          >
            <span>{title}</span>
          </button>
          {trailing ? (
            <button
              type="button"
              className="sb-icon-btn sb-hover-plus"
              data-testid={trailing.testId}
              title={trailing.label}
              aria-label={trailing.label}
              onClick={(e) => {
                e.stopPropagation();
                setCollapsedSections((prev) => ({ ...prev, [groupKind]: false }));
                trailing.onClick();
              }}
            >
              +
            </button>
          ) : null}
        </div>
        {!isSectionCollapsed && items.map((proj) => {
          const isCollapsed = !!collapsed[proj.root];
          const groupKey = `group:${groupKind}:${proj.root}`;
          const isGroupDragging =
            drag?.kind === 'group' && drag.groupKind === groupKind && drag.root === proj.root;
          const emptyKey = `empty:${proj.root}`;
          return (
            <div key={proj.root} className="sb-project" data-testid={`session.sidebar.project.${selectorToken(proj.root)}`}>
              <div
                className={`sb-project-row ${isGroupDragging ? 'is-dragging' : ''} ${dropClass(groupKey)}`}
                onContextMenu={(e) => onProjectMenu?.(e, proj.root)}
                draggable={!chatOnly}
                onDragStart={(e) => {
                  if (chatOnly) return;
                  e.stopPropagation();
                  e.dataTransfer.effectAllowed = 'move';
                  e.dataTransfer.setData('text/plain', proj.root);
                  setDrag({ kind: 'group', groupKind, root: proj.root });
                }}
                onDragOver={(e) => {
                  if (!drag) return;
                  if (drag.kind === 'group' && drag.groupKind === groupKind) {
                    e.preventDefault();
                    e.stopPropagation();
                    e.dataTransfer.dropEffect = 'move';
                    setDropTarget({ key: groupKey, pos: getPointerHalf(e) });
                  } else if (drag.kind === 'session' && !chatOnly) {
                    e.preventDefault();
                    e.stopPropagation();
                    e.dataTransfer.dropEffect = 'move';
                    setDropTarget({ key: groupKey, pos: 'inside' });
                  }
                }}
                onDrop={(e) => {
                  if (!drag) return;
                  if (drag.kind === 'group' && drag.groupKind === groupKind) {
                    e.preventDefault();
                    e.stopPropagation();
                    commitGroupDrop(groupKind, proj.root, getPointerHalf(e));
                    clearDrag();
                  } else if (drag.kind === 'session' && !chatOnly) {
                    e.preventDefault();
                    e.stopPropagation();
                    commitSessionDrop(proj.root, 0);
                    clearDrag();
                  }
                }}
                onDragEnd={clearDrag}
              >
                <button
                  type="button"
                  className="sb-project-toggle"
                  onClick={() => toggleProject(proj.root)}
                  title={proj.root}
                >
                  <span className="sb-hover-chevron" aria-hidden="true">
                    {isCollapsed ? '▸' : '▾'}
                  </span>
                  {groupKind === 'projects' ? (
                    <svg
                      className="sb-group-icon sb-project-icon"
                      viewBox="0 0 16 16"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="1.4"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <path d="M8 1.6 13.8 4.8v6.4L8 14.4 2.2 11.2V4.8Z" />
                      <path d="M2.2 4.8 8 8l5.8-3.2M8 8v6.4" />
                    </svg>
                  ) : isCollapsed ? (
                    <svg
                      className="sb-group-icon sb-folder-icon"
                      viewBox="0 0 16 16"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="1.4"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <path d="M1.75 4.25a1.5 1.5 0 0 1 1.5-1.5h3.1l1.4 1.5h5a1.5 1.5 0 0 1 1.5 1.5v6a1.5 1.5 0 0 1-1.5 1.5h-9.5a1.5 1.5 0 0 1-1.5-1.5z" />
                    </svg>
                  ) : (
                    <svg
                      className="sb-group-icon sb-folder-icon"
                      viewBox="0 0 16 16"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="1.4"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <path d="M1.75 11.75V4.25a1.5 1.5 0 0 1 1.5-1.5h2.9l1.35 1.5h4.75a1.5 1.5 0 0 1 1.5 1.5V6.5" />
                      <path d="M1.75 11.75a1.5 1.5 0 0 0 1.48 1.5h9.36a1.5 1.5 0 0 0 1.44-1.08l1.2-4.2a1 1 0 0 0-.96-1.27H4.3a1.5 1.5 0 0 0-1.44 1.08z" />
                    </svg>
                  )}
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
                  className="sb-icon-btn sb-hover-plus"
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
                    <div
                      className={`sb-empty ${dropClass(emptyKey)}`}
                      onDragOver={(e) => {
                        if (!drag || drag.kind !== 'session' || chatOnly) return;
                        e.preventDefault();
                        e.stopPropagation();
                        setDropTarget({ key: emptyKey, pos: 'inside' });
                      }}
                      onDrop={(e) => {
                        if (!drag || drag.kind !== 'session' || chatOnly) return;
                        e.preventDefault();
                        e.stopPropagation();
                        commitSessionDrop(proj.root, 0);
                        clearDrag();
                      }}
                    >
                      (no chats yet)
                    </div>
                  ) : (
                    (proj.sessions ?? []).map((sess, idx) => renderSessionRow(proj.root, sess, idx))
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    );
  };

  const renderChatsSection = () => {
    const sectionKey = 'section:chats';
    const isSectionDragging = drag?.kind === 'section' && drag.id === 'chats';
    const isSectionCollapsed = !!collapsedSections.chats;
    const emptyKey = `empty:${userRoot}`;
    return (
      <div className="sb-section" key="chats" data-testid="session.sidebar.section.chats">
        <div
          className={`sb-section-title ${isSectionCollapsed ? 'is-collapsed' : ''} ${isSectionDragging ? 'is-dragging' : ''} ${dropClass(sectionKey)}`}
          onClick={() => toggleSection('chats')}
          draggable={!chatOnly}
          onDragStart={(e) => {
            if (chatOnly) return;
            e.dataTransfer.effectAllowed = 'move';
            e.dataTransfer.setData('text/plain', 'chats');
            setDrag({ kind: 'section', id: 'chats' });
          }}
          onDragOver={(e) => {
            if (!drag) return;
            if (drag.kind === 'section' && !chatOnly) {
              e.preventDefault();
              e.dataTransfer.dropEffect = 'move';
              setDropTarget({ key: sectionKey, pos: getPointerHalf(e) });
            } else if (drag.kind === 'session' && !chatOnly) {
              e.preventDefault();
              e.dataTransfer.dropEffect = 'move';
              setDropTarget({ key: sectionKey, pos: 'inside' });
            }
          }}
          onDrop={(e) => {
            if (!drag) return;
            if (drag.kind === 'section' && !chatOnly) {
              e.preventDefault();
              commitSectionDrop('chats', getPointerHalf(e));
              clearDrag();
            } else if (drag.kind === 'session' && !chatOnly) {
              e.preventDefault();
              commitSessionDrop(userRoot, 0);
              clearDrag();
            }
          }}
          onDragEnd={clearDrag}
        >
          <button
            type="button"
            className="sb-section-toggle"
            aria-expanded={!isSectionCollapsed}
            onClick={(e) => {
              e.stopPropagation();
              toggleSection('chats');
            }}
          >
            <span>CHATS</span>
          </button>
          <button
            type="button"
            className="sb-icon-btn sb-hover-plus"
            data-testid="session.sidebar.new-chat"
            title="New chat"
            aria-label="New chat"
            onClick={(e) => {
              e.stopPropagation();
              setCollapsedSections((prev) => ({ ...prev, chats: false }));
              onNewSession(userRoot);
              onClose();
            }}
          >
            +
          </button>
        </div>
        {!isSectionCollapsed && (
        <div className="sb-sessions">
          {userSessions.length === 0 ? (
            <div
              className={`sb-empty ${dropClass(emptyKey)}`}
              onDragOver={(e) => {
                if (!drag || drag.kind !== 'session') return;
                e.preventDefault();
                setDropTarget({ key: emptyKey, pos: 'inside' });
              }}
              onDrop={(e) => {
                if (!drag || drag.kind !== 'session') return;
                e.preventDefault();
                commitSessionDrop(userRoot, 0);
                clearDrag();
              }}
            >
              (no chats yet)
            </div>
          ) : (
            userSessions.map((sess, idx) => renderSessionRow(userRoot, sess, idx))
          )}
        </div>
        )}
      </div>
    );
  };

  const renderSectionById = (id: SectionId) => {
    if (id === 'chats') return renderChatsSection();
    if (id === 'folders') {
      return renderGroup('folders', 'FOLDERS', foldersList, {
        testId: 'session.sidebar.add-folder',
        label: 'Open workspace folder',
        onClick: () => setAddingWorkspace((v) => !v),
      });
    }
    return renderGroup('projects', 'PROJECTS', projectsList);
  };

  return (
    <>
      <div className={`sb-backdrop ${open ? 'is-open' : ''}`} onClick={onClose} />
      <aside
        className={`sidebar ${open ? 'is-open' : ''}`}
        aria-label="Sessions"
        data-testid="session.sidebar"
        onDragLeave={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
            setDropTarget(null);
          }
        }}
      >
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
          <div className="sb-primary-action">
            <button
              type="button"
              className="sb-primary-new-chat"
              data-testid="session.sidebar.primary-new-chat"
              onClick={() => {
                onNewSession(userRoot);
                onClose();
              }}
            >
              + New Chat
            </button>
            <button
              type="button"
              className="sb-primary-search"
              data-testid="session.sidebar.search"
              onClick={() => {
                onOpenSearch?.();
                onClose();
              }}
            >
              <span className="sb-primary-search-left">
                <svg
                  className="sb-group-icon"
                  viewBox="0 0 16 16"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  aria-hidden="true"
                >
                  <circle cx="7" cy="7" r="4.5" />
                  <path d="M10.5 10.5 14 14" />
                </svg>
                <span>Search</span>
              </span>
              <kbd className="search-kbd">Ctrl+F</kbd>
            </button>
          </div>
          {chatOnly ? (
            renderChatsSection()
          ) : (
            <>
              {sectionOrder.map((id) => renderSectionById(id))}
              {sidebar &&
                foldersList.length === 0 &&
                projectsList.length === 0 &&
                (sidebar.chats ?? []).length === 0 && (
                  <div className="sb-empty">No projects registered yet.</div>
                )}
            </>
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
