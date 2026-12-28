import { useMemo, useState } from 'react';
import {
  buildAgentTree,
  cyclePermissionEffect,
  formatAgentStatus,
  parseAgentStateEntries,
  type AgentLiveState,
  type AgentTreeInput,
} from '../lib/agentTree';
import { useAppearance } from '../lib/appearanceContext';
import {
  formatBreakdownLabel,
  formatContextBarRuns,
  formatContextCost,
  formatContextDataLine,
  formatContextTokens,
  getContextItemColor,
} from '../lib/contextBar';
import type { ConnectionState } from '../lib/ws';
import { formatUiVersionLabel } from '../lib/uiBuild';
import type { ContextPanelSnapshot } from '../types/protocol';

interface ContextPanelProps {
  snapshot: ContextPanelSnapshot | null;
  connection: ConnectionState;
  selectedAgentId: string;
  liveAgents?: AgentLiveState;
  open: boolean;
  onClose: () => void;
  onSelectAgent: (id: string) => void;
  onAgentDoubleClick: (id: string) => void;
  onCycleToolPermission?: (toolName: string, nextEffect: 'allow' | 'ask' | 'deny') => void;
  version?: string;
  uiBuild?: string;
}

function permissionDot(badge?: string): { glyph: string; tone: string; label: string } {
  const b = (badge || '').trim().toUpperCase();
  if (b === 'DNY' || b === 'DENY' || b === 'ERROR') {
    return { glyph: '○', tone: 'is-deny', label: 'Deny' };
  }
  if (b.startsWith('ALW') || b === 'ALLOW' || b === 'AUTO' || b.includes('ON')) {
    return { glyph: '●', tone: 'is-ok', label: 'Allow' };
  }
  return { glyph: '◐', tone: 'is-warn', label: 'Ask' };
}

function displayToolName(raw: string): string {
  if (raw === 'grep') return 'rg';
  if (raw === 'shell') return 'bash';
  return raw;
}

function CollapsibleSection({
  title,
  count,
  testId,
  children,
  defaultOpen,
  hideWhenEmpty,
  showCountWhenOpen,
  nested,
  headingOverride,
  rightBadge,
  scrollableBody,
}: {
  title: string;
  count: number;
  testId: string;
  children?: React.ReactNode;
  defaultOpen?: boolean;
  hideWhenEmpty?: boolean;
  showCountWhenOpen?: boolean;
  nested?: boolean;
  headingOverride?: string;
  rightBadge?: string;
  scrollableBody?: boolean;
}) {
  const [open, setOpen] = useState(defaultOpen ?? count > 0);
  const cls = nested ? 'ctx-section ctx-section-nested' : 'ctx-section';
  if (count === 0 && hideWhenEmpty) return null;
  const label = headingOverride || (open && showCountWhenOpen ? `${title} (${count})` : title);
  const dot = rightBadge ? permissionDot(rightBadge) : null;
  if (count === 0) {
    return (
      <div className={`${cls} ctx-section-empty`} data-testid={testId}>
        <span>{headingOverride || title}</span>
        {dot && (
          <span className={`ctx-cap-badge ${dot.tone}`} title={dot.label} aria-label={dot.label}>
            {dot.glyph}
          </span>
        )}
      </div>
    );
  }
  return (
    <div className={cls} data-testid={testId}>
      <button type="button" className="ctx-section-head" onClick={() => setOpen((v) => !v)}>
        <span>
          {open ? '▾' : '▸'} {label}
        </span>
        {dot ? (
          <span className={`ctx-cap-badge ${dot.tone}`} title={dot.label} aria-label={dot.label}>
            {dot.glyph}
          </span>
        ) : (
          !open && <span className="ctx-section-count">{count}</span>
        )}
      </button>
      {open && (
        <div
          className="ctx-section-body"
          tabIndex={scrollableBody ? 0 : undefined}
          role={scrollableBody ? 'region' : undefined}
          aria-label={scrollableBody ? title : undefined}
        >
          {children}
        </div>
      )}
    </div>
  );
}

export function ContextPanel({
  snapshot,
  connection,
  selectedAgentId,
  liveAgents,
  open,
  onClose,
  onSelectAgent,
  onAgentDoubleClick,
  onCycleToolPermission,
  version,
  uiBuild,
}: ContextPanelProps) {
  const appearance = useAppearance();
  const [breakdownExpanded, setBreakdownExpanded] = useState(false);
  const pct = snapshot?.context_used_pct ?? 0;
  const breakdownItems = snapshot?.context_breakdown ?? [];
  const breakdownOpen = breakdownItems.length > 0 && breakdownExpanded;
  const barTone = pct > 95 ? 'is-danger' : pct > 80 ? 'is-warn' : 'is-ok';
  const barWidth = 30;
  const barRuns = useMemo(
    () => formatContextBarRuns(pct, barWidth, appearance.context_bar_style, breakdownItems),
    [pct, appearance.context_bar_style, breakdownItems],
  );
  const dataLine = useMemo(
    () => (snapshot ? formatContextDataLine(snapshot.context_tokens, snapshot.context_window) : ''),
    [snapshot],
  );
  const costLabel = useMemo(
    () => (snapshot ? formatContextCost(snapshot.estimated_cost_usd) : ''),
    [snapshot],
  );

  const agentRows = useMemo(() => {
    const merged = new Map<string, AgentTreeInput>();
    const hidden = liveAgents?.hiddenIds ?? {};
    for (const ag of snapshot?.agents ?? []) {
      if (hidden[ag.id]) continue;
      merged.set(ag.id, {
        ...ag,
        parent_id: ag.parent_id || liveAgents?.parents[ag.id],
      });
    }
    if (liveAgents) {
      for (const id of Object.keys(liveAgents.statuses)) {
        if (hidden[id] || merged.has(id)) continue;
        merged.set(id, {
          id,
          parent_id: liveAgents.parents[id],
          status: liveAgents.statuses[id].label,
        });
      }
    }
    return buildAgentTree(Array.from(merged.values()));
  }, [snapshot?.agents, liveAgents]);

  const effectiveSelectedId = useMemo(() => {
    if (selectedAgentId && agentRows.some((r) => r.entry.id === selectedAgentId)) {
      return selectedAgentId;
    }
    return agentRows[0]?.entry.id ?? selectedAgentId;
  }, [selectedAgentId, agentRows]);

  const agentStateEntries = useMemo(() => {
    if (!snapshot) return [];
    const raw = effectiveSelectedId ? snapshot.agent_states?.[effectiveSelectedId] : '';
    const structured = effectiveSelectedId ? snapshot.agent_state_entries?.[effectiveSelectedId] : undefined;
    return parseAgentStateEntries(raw, structured);
  }, [effectiveSelectedId, snapshot]);

  const stateTitle =
    effectiveSelectedId && agentStateEntries.length > 0
      ? `STATE · ${effectiveSelectedId}`
      : 'AGENT STATE';

  const toolCalls = snapshot?.tool_calls ?? [];
  const mcpServers = snapshot?.mcp_servers ?? [];
  const decisions = snapshot?.decisions ?? [];
  const activeSkills = snapshot?.active_skills ?? [];
  const availableSkills = snapshot?.available_skills ?? [];
  const lspItems = snapshot?.lsp ?? [];
  const capMeta = snapshot?.capabilities;

  const skillRows = useMemo(() => {
    const activeSet = new Set(activeSkills);
    const rows: { name: string; active: boolean }[] = [];
    for (const name of activeSkills) {
      rows.push({ name, active: true });
    }
    for (const sk of availableSkills) {
      if (!activeSet.has(sk.name)) {
        rows.push({ name: sk.name, active: false });
      }
    }
    return rows;
  }, [activeSkills, availableSkills]);

  const capabilitiesCount =
    toolCalls.length + mcpServers.length + decisions.length + skillRows.length + lspItems.length;

  const mcpHeading =
    mcpServers.length > 0
      ? capMeta?.mcp_tool_count
        ? `MCP (${mcpServers.length} · ${capMeta.mcp_tool_count})`
        : `MCP (${mcpServers.length})`
      : 'MCP';
  const lspHeading =
    lspItems.length === 1
      ? `LSP (${lspItems[0].name})`
      : lspItems.length > 1
        ? `LSP (${lspItems.length})`
        : 'LSP';
  const skillsHeading =
    availableSkills.length > 0
      ? `Skills (${activeSkills.length}/${availableSkills.length})`
      : activeSkills.length > 0
        ? `Skills (${activeSkills.length})`
        : 'Skills';
  const decisionsHeading = decisions.length > 0 ? `Decisions (${decisions.length})` : 'Decisions';
  const toolsHeading = toolCalls.length > 0 ? `Tools (${toolCalls.length})` : 'Tools';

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
        <div className="ctx-summary">
          <div className="ctx-metrics-row">
            <span className="ctx-heading">CONTEXT</span>
            <span className={`ctx-secondary ctx-metrics-pct ${barTone}`}>
              {Math.round(Math.max(0, Math.min(100, pct)))}%
            </span>
          </div>
          <div
            className={`ctx-progress-bar ${barTone}`}
            role="progressbar"
            aria-valuenow={Math.round(Math.max(0, Math.min(100, pct)))}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-label="Context usage"
          >
            {barRuns.prefix && <span className="ctx-bar-bracket">{barRuns.prefix}</span>}
            {barRuns.runs.map((run, idx) => (
              <span
                key={idx}
                className="ctx-bar-fill"
                style={run.color ? { color: run.color } : undefined}
              >
                {run.text}
              </span>
            ))}
            {barRuns.empty && <span className="ctx-bar-empty">{barRuns.empty}</span>}
            {barRuns.suffix && <span className="ctx-bar-bracket">{barRuns.suffix}</span>}
          </div>
          <div className="ctx-data-wrap">
            <div className="ctx-data-row">
              {breakdownItems.length > 0 ? (
                <button
                  type="button"
                  className="ctx-data-tokens ctx-data-toggle"
                  data-testid="context.breakdown"
                  aria-expanded={breakdownOpen}
                  onClick={() => setBreakdownExpanded((v) => !v)}
                >
                  <span className="ctx-data-caret">{breakdownOpen ? '▾' : '▸'}</span>
                  <span>{dataLine}</span>
                </button>
              ) : (
                <span className="ctx-data-tokens">{dataLine}</span>
              )}
              {costLabel && <span className="ctx-data-cost">{costLabel}</span>}
            </div>
            {breakdownOpen && (
              <div className="ctx-breakdown-popover" role="region" aria-label="Context breakdown">
                {breakdownItems.map((item, idx) => {
                  const isLast = idx === breakdownItems.length - 1;
                  const itemColor = getContextItemColor(item.id);
                  return (
                    <div key={item.id} className="ctx-breakdown-row">
                      <span className="ctx-breakdown-main">
                        <span className="ctx-breakdown-branch">{isLast ? '└─' : '├─'}</span>
                        <span
                          className="ctx-breakdown-dot"
                          aria-hidden
                          style={itemColor ? { color: itemColor } : undefined}
                        >
                          ●
                        </span>
                        <span
                          className="ctx-breakdown-label"
                          style={itemColor ? { color: itemColor } : undefined}
                        >
                          {formatBreakdownLabel(item)}
                        </span>
                      </span>
                      <span className="ctx-breakdown-tokens">{formatContextTokens(item.tokens)}</span>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}

      <div className="ctx-scroll">
        <CollapsibleSection
          title="CAPABILITIES"
          testId="sidebar.capabilities"
          count={capabilitiesCount}
          defaultOpen={false}
        >
          <div className="ctx-subsections">
            <CollapsibleSection
              title="Tools"
              headingOverride={toolsHeading}
              rightBadge={capMeta?.tools_policy || 'ASK'}
              testId="sidebar.tools"
              count={toolCalls.length}
              defaultOpen={false}
              nested
              scrollableBody
            >
              {toolCalls.map((tc) => {
                const name = displayToolName(tc.name);
                const perm = tc.permission || 'ASK';
                const dot = permissionDot(perm);
                const trigger = (delta: number) => {
                  if (!onCycleToolPermission) return;
                  onCycleToolPermission(tc.name, cyclePermissionEffect(perm, delta));
                };
                return (
                  <div key={tc.name} className="ctx-row ctx-tool-row">
                    <span className="ctx-tool-name">
                      {name}
                      {tc.count > 0 ? <span className="ctx-tool-count"> ·{tc.count}</span> : null}
                    </span>
                    {onCycleToolPermission ? (
                      <button
                        type="button"
                        className={`ctx-cap-badge ctx-cap-btn ${dot.tone}`}
                        title={`${dot.label} (Click / Enter / h / l)`}
                        aria-label={`${name}: ${dot.label}`}
                        onClick={(e) => trigger(e.shiftKey ? -1 : 1)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            e.preventDefault();
                            trigger(e.shiftKey ? -1 : 1);
                          } else if (e.key === 'ArrowRight' || e.key === 'l') {
                            e.preventDefault();
                            trigger(1);
                          } else if (e.key === 'ArrowLeft' || e.key === 'h') {
                            e.preventDefault();
                            trigger(-1);
                          }
                        }}
                      >
                        {dot.glyph}
                      </button>
                    ) : (
                      <span className={`ctx-cap-badge ${dot.tone}`} title={dot.label} aria-label={dot.label}>
                        {dot.glyph}
                      </span>
                    )}
                  </div>
                );
              })}
            </CollapsibleSection>

            <CollapsibleSection
              title="MCP"
              headingOverride={mcpHeading}
              rightBadge={capMeta?.mcp_policy || 'ASK'}
              testId="sidebar.mcp"
              count={mcpServers.length}
              defaultOpen={false}
              nested
              scrollableBody
            >
              {mcpServers.map((s) => (
                <div key={s.name} className={`ctx-row ctx-ok ${s.connected ? 'is-live' : 'is-dim'}`}>
                  ● {s.name}
                </div>
              ))}
            </CollapsibleSection>

            <CollapsibleSection
              title="LSP"
              headingOverride={lspHeading}
              rightBadge={lspItems.length > 0 ? 'ON' : undefined}
              testId="sidebar.lsp"
              count={lspItems.length}
              defaultOpen={false}
              nested
              scrollableBody
            >
              {lspItems.map((d) => (
                <div key={d.name} className="ctx-row ctx-ok">
                  ● {d.name}
                </div>
              ))}
            </CollapsibleSection>

            <CollapsibleSection
              title="Skills"
              headingOverride={skillsHeading}
              rightBadge={capMeta?.skills_policy || 'AUTO'}
              testId="sidebar.skills"
              count={skillRows.length}
              defaultOpen={false}
              nested
              scrollableBody
            >
              {skillRows.map((sk) => (
                <div key={sk.name} className={`ctx-row ctx-tool-row ${sk.active ? '' : 'is-dim'}`}>
                  <span className="ctx-tool-name">{sk.name}</span>
                  <span className={`ctx-cap-badge ${sk.active ? 'is-ok' : 'is-muted'}`}>
                    {sk.active ? '●' : '○'}
                  </span>
                </div>
              ))}
            </CollapsibleSection>

            <CollapsibleSection
              title="Decisions"
              headingOverride={decisionsHeading}
              rightBadge={capMeta?.decisions_policy || 'ASK'}
              testId="sidebar.decisions"
              count={decisions.length}
              defaultOpen={false}
              nested
              scrollableBody
            >
              {decisions.map((d) => (
                <div key={d.name} className="ctx-row ctx-ok">
                  ● {d.name}
                </div>
              ))}
            </CollapsibleSection>
          </div>
        </CollapsibleSection>

        <CollapsibleSection
          title="AGENTS"
          testId="sidebar.agents"
          count={agentRows.length}
          showCountWhenOpen
        >
          {agentRows.map(({ entry: ag, treePrefix }) => {
            const live = liveAgents?.statuses[ag.id];
            const rawStatus =
              live ?? (ag.status === 'running' || ag.status === 'thinking' ? 'idle' : ag.status ?? 'idle');
            const status = formatAgentStatus(rawStatus);
            const selected = effectiveSelectedId === ag.id;
            return (
              <button
                key={ag.id}
                type="button"
                className={`ctx-agent-btn ${selected ? 'is-selected' : ''} is-status-${status.kind}`}
                onClick={() => onSelectAgent(ag.id)}
                onDoubleClick={() => onAgentDoubleClick(ag.id)}
              >
                <span className="ctx-agent-main">
                  {treePrefix && <span className="ctx-agent-tree">{treePrefix}</span>}
                  <span className={`ctx-agent-glyph is-status-${status.kind}`}>{status.glyph}</span>
                  <span className="ctx-agent-name">{ag.id}</span>
                </span>
                <span className={`ctx-agent-status is-status-${status.kind}`}>{status.label}</span>
              </button>
            );
          })}
        </CollapsibleSection>

        <CollapsibleSection
          title={stateTitle}
          testId="sidebar.actor-state"
          count={agentStateEntries.length}
          defaultOpen={agentStateEntries.length > 0}
          hideWhenEmpty
          showCountWhenOpen
        >
          {agentStateEntries.length > 0 && (
            <div className="ctx-state-grid">
              {agentStateEntries.map((kv) => (
                <div key={kv.key} className="ctx-state-kv">
                  <span className="ctx-state-key">{kv.key}</span>
                  <span className="ctx-state-val">{kv.value}</span>
                </div>
              ))}
            </div>
          )}
        </CollapsibleSection>

        <CollapsibleSection title="TODOS" testId="session.todo-panel" count={snapshot?.todos?.length ?? 0}>
          {(snapshot?.todos ?? []).map((t) => (
            <div key={t.id} className={`ctx-todo ctx-todo-${t.status}`}>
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
        <span className="ctx-footer-version">{formatUiVersionLabel(version, uiBuild)}</span>
      </footer>
    </aside>
  );

  return (
    <>
      <div className={`ctx-backdrop ${open ? 'is-open' : ''}`} onClick={onClose} aria-hidden />
      {panel}
    </>
  );
}
