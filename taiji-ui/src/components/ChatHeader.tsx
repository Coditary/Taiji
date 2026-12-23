export interface ChatHeaderProps {
  chatOnly: boolean;
  projectLabel: string;
  sessionLabel: string;
  hasActiveSession: boolean;
  drawerOpen: boolean;
  contextDrawerOpen: boolean;
  inspectorOpen?: boolean;
  contextUsedPct?: number;
  providerLabel: string;
  showQrButton: boolean;
  canCreateSession: boolean;
  onOpenDrawer: () => void;
  onToggleContextDrawer: () => void;
  onToggleInspector?: () => void;
  onToggleModelPicker: () => void;
  onNewSession: () => void;
  onScanQr: () => void;
}

function MenuIcon() {
  return (
    <svg
      width="18"
      height="18"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M4 7h16" />
      <path d="M4 12h16" />
      <path d="M4 17h16" />
    </svg>
  );
}

function ContextGaugeIcon({ pct }: { pct: number }) {
  const clamped = Math.max(0, Math.min(100, pct));
  // Small circular gauge rendered cleanly at 1.5px stroke weight
  return (
    <svg
      width="14"
      height="14"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      aria-hidden="true"
      className="ctx-gauge-icon"
    >
      <circle cx="12" cy="12" r="9" opacity={clamped > 0 ? 0.55 : 0.9} />
      <path d="M12 3a9 9 0 0 0 0 18Z" fill="currentColor" stroke="none" />
    </svg>
  );
}

function PanelRightIcon() {
  return (
    <svg
      width="18"
      height="18"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M15 4v16" />
    </svg>
  );
}

function PlusIcon() {
  return (
    <svg
      width="18"
      height="18"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M12 5v14" />
      <path d="M5 12h14" />
    </svg>
  );
}

export function ChatHeader({
  chatOnly,
  projectLabel,
  sessionLabel,
  hasActiveSession,
  drawerOpen,
  contextDrawerOpen,
  inspectorOpen = false,
  contextUsedPct,
  providerLabel,
  showQrButton,
  canCreateSession,
  onOpenDrawer,
  onToggleContextDrawer,
  onToggleInspector,
  onToggleModelPicker,
  onNewSession,
  onScanQr,
}: ChatHeaderProps) {
  const hasPct = typeof contextUsedPct === 'number' && Number.isFinite(contextUsedPct);
  const roundedPct = hasPct ? Math.max(0, Math.round(contextUsedPct)) : 0;
  const pctLabel = hasPct ? `${roundedPct}%` : null;

  return (
    <header className="chat-header" data-testid="chat.session-header">
      <div className="chat-header-left">
        <button
          type="button"
          className={`menu-btn${drawerOpen ? ' is-open' : ''}`}
          aria-label="Open sessions"
          aria-pressed={drawerOpen}
          onClick={onOpenDrawer}
        >
          <MenuIcon />
        </button>
        <div className="header-crumb">
          <span className="header-folder-icon" aria-hidden="true">
            {chatOnly ? '💬' : '📁'}
          </span>
          <span className="header-project">{chatOnly ? 'Chats' : projectLabel}</span>
          {hasActiveSession && sessionLabel ? (
            <>
              <span className="header-sep">/</span>
              <span className="header-session">{sessionLabel}</span>
            </>
          ) : null}
        </div>
      </div>
      <div className="chat-header-right">
        {showQrButton && (
          <button
            type="button"
            className="mobile-scan-btn"
            data-testid="mobile.scan-qr-btn"
            onClick={onScanQr}
            title="QR-Code scannen / Server wechseln"
          >
            QR
          </button>
        )}
        {hasActiveSession && onToggleInspector && (
          <button
            type="button"
            className={`ctx-toggle-btn chat-inspector-btn${inspectorOpen ? ' is-open' : ''}`}
            data-testid="chat.header.inspector"
            onClick={onToggleInspector}
            aria-label="Chat inspector"
            aria-pressed={inspectorOpen}
            title="Chat settings & overrides"
          >
            <svg
              width="16"
              height="16"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.5"
              strokeLinecap="round"
              strokeLinejoin="round"
              aria-hidden="true"
            >
              <line x1="4" y1="6" x2="20" y2="6" />
              <circle cx="9" cy="6" r="2" fill="currentColor" />
              <line x1="4" y1="12" x2="20" y2="12" />
              <circle cx="15" cy="12" r="2" fill="currentColor" />
              <line x1="4" y1="18" x2="20" y2="18" />
              <circle cx="10" cy="18" r="2" fill="currentColor" />
            </svg>
          </button>
        )}
        <button
          type="button"
          className={`ctx-toggle-btn${contextDrawerOpen ? ' is-open' : ''}`}
          onClick={onToggleContextDrawer}
          aria-label="Open context panel"
          aria-pressed={contextDrawerOpen}
        >
          <span className="ctx-toggle-desktop-label">ⓘ Context</span>
          <span className="ctx-toggle-mobile-content">
            <ContextGaugeIcon pct={roundedPct} />
            {pctLabel !== null ? <span className="ctx-toggle-pct">{pctLabel}</span> : null}
            <PanelRightIcon />
          </span>
        </button>
        {providerLabel && (
          <button
            type="button"
            className="provider-pill provider-pill-btn header-model-pill"
            onClick={onToggleModelPicker}
            title="Switch model (Ctrl+M)"
          >
            {providerLabel} ▾
          </button>
        )}
        {canCreateSession && (
          <button
            type="button"
            className="new-chat-btn header-new-chat"
            aria-label="New session"
            onClick={onNewSession}
          >
            <span className="new-chat-desktop-label">+ New</span>
            <span className="new-chat-mobile-icon">
              <PlusIcon />
            </span>
          </button>
        )}
      </div>
    </header>
  );
}
