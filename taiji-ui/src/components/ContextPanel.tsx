import { useMemo, useState } from 'react';
import type { ConnectionState } from '../lib/ws';
import { formatUiVersionLabel } from '../lib/uiBuild';
import type { ContextPanelSnapshot } from '../types/protocol';

interface ContextPanelProps {
  snapshot: ContextPanelSnapshot | null;
  connection: ConnectionState;
  selectedAgentId: string;
  open: boolean;
  onClose: () => void;
  onSelectAgent: (id: string) => void;
  onAgentDoubleClick: (id: string) => void;
  version?: string;
  uiBuild?: string;
}

function formatTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

function CollapsibleSection({
  title,
  count,
  testId,
  children,
  defaultOpen,
  hideWhenEmpty,
}: {
  title: string;
  count: number;
  testId: string;
  children?: React.ReactNode;
  defaultOpen?: boolean;
  hideWhenEmpty?: boolean;
}) {
  const [open, setOpen] = useState(defaultOpen ?? count > 0);
  if (count === 0 && hideWhenEmpty) return null;
  if (count === 0) {
    return (
      <div className="ctx-section ctx-section-empty" data-testid={testId}>
        {title}
      </div>
    );
  }
  return (
    <div className="ctx-section" data-testid={testId}>
      <button type="button" className="ctx-section-head" onClick={() => setOpen((v) => !v)}>
        <span>
          {open ? '▾' : '▸'} {title}
        </span>
        {!open && <span className="ctx-section-count">{count}</span>}
      </button>
      {open && <div className="ctx-section-body">{children}</div>}
    </div>
  );
}

export function ContextPanel({
  snapshot,
  connection,
  selectedAgentId,
  open,
  onClose,
  onSelectAgent,
  onAgentDoubleClick,
  version,
  uiBuild,
}: ContextPanelProps) {
  const pct = snapshot?.context_used_pct ?? 0;
  const barClass =
    pct > 95 ? 'ctx-progress is-danger' : pct > 80 ? 'ctx-progress is-warn' : 'ctx-progress';

  const modelLine = useMemo(() => {
    if (!snapshot) return '';
    const speed =
      snapshot.tokens_per_sec > 0
        ? `${snapshot.tokens_per_sec.toFixed(1)} tok/s`
        : snapshot.is_local_provider
          ? '0.0 tok/s'
          : snapshot.estimated_cost_usd > 0
            ? `$${snapshot.estimated_cost_usd < 0.01 ? snapshot.estimated_cost_usd.toFixed(4) : snapshot.estimated_cost_usd.toFixed(3)}`
            : '0.0 tok/s';
    const think = snapshot.thinking_mode ? ` ${snapshot.thinking_mode}` : '';
    return `${formatTokens(snapshot.context_tokens)} Tok · ${speed} · ${snapshot.model_label || snapshot.provider_label}${think}`;
  }, [snapshot]);

  const agentStateLine =
    selectedAgentId && snapshot?.agent_states
      ? snapshot.agent_states[selectedAgentId] || ''
      : '';

  const connLabel =
    connection === 'connected'
      ? 'Connected'
      : connection === 'connecting'
        ? 'Connecting'
        : connection === 'reconnecting'
          ? 'Reconnecting'
          : 'Offline';

  const panel = (
    <aside className={`context-panel ${open ? 'is-open' : ''}`} data-testid="context.panel">
      <div className="ctx-top">
        <button type="button" className="ctx-close sb-mobile-only" onClick={onClose} aria-label="Close context">
          ✕
        </button>
      </div>
      {snapshot && (
        <>
          <div className="ctx-metrics-row">
            <span className="ctx-heading">CONTEXT</span>
            <span className="ctx-secondary">
              {pct.toFixed(0)}% {formatTokens(snapshot.context_tokens)} /{' '}
              {formatTokens(snapshot.context_window)}
            </span>
          </div>
          <div className="ctx-model-line">{modelLine}</div>
          <div className={barClass} style={{ width: `${Math.min(100, pct)}%` }} />
        </>
      )}

      <div className="ctx-scroll">
        <CollapsibleSection title="SKILLS" testId="sidebar.skills" count={snapshot?.active_skills?.length ?? 0}>
          {(snapshot?.active_skills ?? []).map((name) => (
            <div key={name} className="ctx-row ctx-ok">
              ● {name}
            </div>
          ))}
        </CollapsibleSection>

        <CollapsibleSection title="DECISIONS" testId="sidebar.decisions" count={snapshot?.decisions?.length ?? 0}>
          {(snapshot?.decisions ?? []).map((d) => (
            <div key={d.name} className="ctx-row ctx-ok">
              ● {d.name}
            </div>
          ))}
        </CollapsibleSection>

        <CollapsibleSection title="LSP" testId="sidebar.lsp" count={snapshot?.lsp?.length ?? 0}>
          {(snapshot?.lsp ?? []).map((d) => (
            <div key={d.name} className="ctx-row ctx-ok">
              ● {d.name}
            </div>
          ))}
        </CollapsibleSection>

        <CollapsibleSection title="AGENTS" testId="sidebar.agents" count={snapshot?.agents?.length ?? 0}>
          {(snapshot?.agents ?? []).map((ag) => (
            <button
              key={ag.id}
              type="button"
              className={`ctx-agent-btn ${selectedAgentId === ag.id ? 'is-selected' : ''} ${ag.status === 'running' ? 'is-running' : ''}`}
              onClick={() => onSelectAgent(ag.id)}
              onDoubleClick={() => onAgentDoubleClick(ag.id)}
            >
              ● {ag.id}
            </button>
          ))}
        </CollapsibleSection>

        <CollapsibleSection
          title="AGENT STATE"
          testId="sidebar.actor-state"
          count={agentStateLine ? 1 : 0}
          defaultOpen={!!agentStateLine}
          hideWhenEmpty
        >
          {agentStateLine && <div className="ctx-state-line">{agentStateLine}</div>}
        </CollapsibleSection>

        <CollapsibleSection title="MCP" testId="sidebar.mcp" count={snapshot?.mcp_servers?.length ?? 0}>
          {(snapshot?.mcp_servers ?? []).map((s) => (
            <div key={s.name} className={`ctx-row ctx-ok ${s.connected ? 'is-live' : 'is-dim'}`}>
              ● {s.name}
            </div>
          ))}
        </CollapsibleSection>

        <CollapsibleSection title="TODOS" testId="session.todo-panel" count={snapshot?.todos?.length ?? 0}>
          {(snapshot?.todos ?? []).map((t) => (
            <div
              key={t.id}
              className={`ctx-todo ctx-todo-${t.status}`}
            >
              {t.status === 'done' && '✓ '}
              {t.status === 'in_progress' && '◐ '}
              {t.status === 'pending' && '○ '}
              {t.task}
            </div>
          ))}
        </CollapsibleSection>
      </div>

      <footer className="ctx-footer">
        <span className={`status-dot is-${connection}`} title={connLabel} aria-label={connLabel} />
        <span className="ctx-footer-version">
          {formatUiVersionLabel(version, uiBuild)}
        </span>
      </footer>
    </aside>
  );

  return (
    <>
      <div
        className={`ctx-backdrop ${open ? 'is-open' : ''}`}
        onClick={onClose}
        aria-hidden
      />
      {panel}
    </>
  );
}