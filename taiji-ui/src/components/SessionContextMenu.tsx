export interface SessionMenuState {
  x: number;
  y: number;
  kind: 'session' | 'project';
  projectRoot: string;
  sessionId?: string;
}

export function SessionContextMenu({
  menu,
  onClose,
  onOpenSession,
  onDeleteSession,
  onNewSession,
  onOpenFolder,
  onRemoveProject,
}: {
  menu: SessionMenuState;
  onClose: () => void;
  onOpenSession: (projectRoot: string, sessionId: string) => void;
  onDeleteSession: (projectRoot: string, sessionId: string) => void;
  onNewSession: (projectRoot: string) => void;
  onOpenFolder: (projectRoot: string) => void;
  onRemoveProject: (projectRoot: string) => void;
}) {
  return (
    <div className="ctx-menu-backdrop" onClick={onClose} onContextMenu={(e) => { e.preventDefault(); onClose(); }}>
      <div
        className="ctx-menu"
        data-testid="session.context-menu"
        style={{ left: menu.x, top: menu.y }}
        onClick={(e) => e.stopPropagation()}
      >
        {menu.kind === 'session' && menu.sessionId ? (
          <>
            <button type="button" onClick={() => { onOpenSession(menu.projectRoot, menu.sessionId!); onClose(); }}>Open</button>
            <button type="button" onClick={() => { onDeleteSession(menu.projectRoot, menu.sessionId!); onClose(); }}>Delete</button>
          </>
        ) : (
          <>
            <button type="button" onClick={() => { onNewSession(menu.projectRoot); onClose(); }}>New chat</button>
            <button type="button" onClick={() => { onOpenFolder(menu.projectRoot); onClose(); }}>Open folder</button>
            <button type="button" onClick={() => { onRemoveProject(menu.projectRoot); onClose(); }}>Remove</button>
          </>
        )}
      </div>
    </div>
  );
}
