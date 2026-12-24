export type AgentStatusKind = 'idle' | 'running' | 'waiting' | 'done' | 'error';

export interface AgentLiveStatus {
  kind: AgentStatusKind;
  label: string;
}

export interface AgentTreeInput {
  id: string;
  persona?: string;
  parent_id?: string;
  persistent?: boolean;
  status?: string;
}

export interface AgentTreeRow {
  entry: AgentTreeInput;
  depth: number;
  treePrefix: string;
}

export interface AgentLiveState {
  statuses: Record<string, AgentLiveStatus>;
  parents: Record<string, string>;
  activeChildren: Record<string, string[]>;
  hiddenIds?: Record<string, boolean>;
}

export interface AgentStateEntry {
  key: string;
  value: string;
}

export interface FormattedAgentStatus {
  glyph: string;
  label: string;
  kind: AgentStatusKind;
}

export interface MinimalAgentEvent {
  type?: string;
  text?: string;
  tool_name?: string;
  data?: Record<string, unknown>;
}

const TOOL_SHORT_NAMES: Record<string, string> = {
  grep: 'rg',
  read_file: 'read',
  edit_file: 'edit',
  write_file: 'write',
  batch_edit: 'bedit',
  shell: 'sh',
  glob_search: 'glob',
  workspace_find: 'find',
  list_dir: 'ls',
  git_inspect: 'git',
  web_search: 'web',
  web_fetch: 'fetch',
  rag_search: 'rag',
  run_tests: 'test',
  delegate_task: 'del',
  file_outline: 'outl',
  ask_user: 'ask',
};

export function shortenToolName(raw: string): string {
  const key = (raw || '').trim();
  if (!key) return 'tool';
  if (TOOL_SHORT_NAMES[key]) return TOOL_SHORT_NAMES[key];
  return key.length > 8 ? key.slice(0, 8) : key;
}

export function normalizeAgentStatus(raw?: string): AgentLiveStatus {
  const s = (raw || '').trim();
  if (s.startsWith('tool:')) {
    return { kind: 'running', label: `TOOL:${shortenToolName(s.slice(5))}` };
  }
  if (s === 'running' || s === 'thinking') {
    return { kind: 'running', label: 'THINKING' };
  }
  if (s === 'waiting') {
    return { kind: 'waiting', label: 'WAITING' };
  }
  if (s === 'done') {
    return { kind: 'done', label: 'DONE' };
  }
  if (s === 'error') {
    return { kind: 'error', label: 'ERROR' };
  }
  return { kind: 'idle', label: 'IDLE' };
}

export function formatAgentStatus(status?: AgentLiveStatus | string): FormattedAgentStatus {
  const norm = typeof status === 'string' || !status ? normalizeAgentStatus(status) : status;
  let glyph = '●';
  if (norm.kind === 'running') glyph = '⠋';
  else if (norm.kind === 'waiting') glyph = '◐';
  else if (norm.kind === 'done') glyph = '✓';
  else if (norm.kind === 'error') glyph = '×';
  return { glyph, label: norm.label, kind: norm.kind };
}

export function buildAgentTree(entries: AgentTreeInput[]): AgentTreeRow[] {
  if (!entries.length) return [];
  const sorted = [...entries].sort((a, b) => a.id.localeCompare(b.id));
  const ids = new Set(sorted.map((e) => e.id));
  const anyParent = sorted.some((e) => e.parent_id && e.parent_id !== e.id && ids.has(e.parent_id));
  if (!anyParent) {
    return sorted.map((entry) => ({ entry, depth: 0, treePrefix: '' }));
  }

  const childrenOf = new Map<string, AgentTreeInput[]>();
  const roots: AgentTreeInput[] = [];
  const orphans: AgentTreeInput[] = [];
  for (const entry of sorted) {
    const pid = entry.parent_id?.trim();
    if (pid && pid !== entry.id && ids.has(pid)) {
      const list = childrenOf.get(pid) ?? [];
      list.push(entry);
      childrenOf.set(pid, list);
    } else if (!pid) {
      roots.push(entry);
    } else {
      orphans.push(entry);
    }
  }
  roots.push(...orphans);

  const rows: AgentTreeRow[] = [];
  const visited = new Set<string>();
  const visit = (entry: AgentTreeInput, depth: number, ancestorPrefix: string, isLast: boolean) => {
    if (visited.has(entry.id)) return;
    visited.add(entry.id);
    const treePrefix = depth === 0 ? '' : `${ancestorPrefix}${isLast ? '└─ ' : '├─ '}`;
    rows.push({ entry, depth, treePrefix });
    const kids = childrenOf.get(entry.id) ?? [];
    const nextPrefix = depth === 0 ? '' : `${ancestorPrefix}${isLast ? '   ' : '│  '}`;
    kids.forEach((child, idx) => visit(child, depth + 1, nextPrefix, idx === kids.length - 1));
  };

  roots.forEach((root, idx) => visit(root, 0, '', idx === roots.length - 1));
  for (const entry of sorted) {
    if (!visited.has(entry.id)) visit(entry, 0, '', true);
  }
  return rows;
}

export function parseAgentStateEntries(
  summary?: string,
  structured?: Record<string, string>,
): AgentStateEntry[] {
  if (structured && Object.keys(structured).length > 0) {
    return Object.keys(structured)
      .sort()
      .map((key) => ({ key, value: (structured[key] ?? '').trim() }));
  }
  const text = (summary || '').trim();
  if (!text) return [];
  const out: AgentStateEntry[] = [];
  for (const line of text.split('\n')) {
    for (const part of line.split(' · ')) {
      const seg = part.trim();
      if (!seg) continue;
      const colon = seg.indexOf(':');
      if (colon >= 0) {
        out.push({ key: seg.slice(0, colon).trim(), value: seg.slice(colon + 1).trim() });
      } else {
        out.push({ key: seg, value: '' });
      }
    }
  }
  return out;
}

export function cyclePermissionEffect(
  current: string | undefined,
  delta: number,
): 'allow' | 'ask' | 'deny' {
  const b = (current || '').trim().toUpperCase();
  let idx = 1; // ask
  if (b.startsWith('ALW') || b === 'ALLOW') idx = 0;
  else if (b === 'DNY' || b === 'DENY') idx = 2;
  const next = (idx + (delta >= 0 ? 1 : 2)) % 3;
  return next === 0 ? 'allow' : next === 1 ? 'ask' : 'deny';
}

export function createEmptyAgentLiveState(): AgentLiveState {
  return { statuses: {}, parents: {}, activeChildren: {}, hiddenIds: {} };
}

function updateParentStatus(
  statuses: Record<string, AgentLiveStatus>,
  activeChildren: Record<string, string[]>,
  parentId: string,
  primaryAgentId: string,
) {
  if (!parentId) return;
  const kids = activeChildren[parentId] ?? [];
  if (kids.length > 0) {
    statuses[parentId] = { kind: 'waiting', label: 'WAITING' };
  } else if (parentId === primaryAgentId) {
    statuses[parentId] = { kind: 'running', label: 'THINKING' };
  } else {
    statuses[parentId] = { kind: 'idle', label: 'IDLE' };
  }
}

export function applyAgentEventToStatuses(
  prev: AgentLiveState,
  primaryAgentId: string,
  ev: MinimalAgentEvent,
): AgentLiveState {
  const type = (ev.type || '').trim();
  const data = ev.data ?? {};
  const statuses: Record<string, AgentLiveStatus> = { ...prev.statuses };
  const parents: Record<string, string> = { ...prev.parents };
  const activeChildren: Record<string, string[]> = {};
  for (const [k, v] of Object.entries(prev.activeChildren)) {
    activeChildren[k] = [...v];
  }
  const hiddenIds: Record<string, boolean> = { ...(prev.hiddenIds ?? {}) };

  const removeChild = (parentId: string, childId: string) => {
    if (!parentId || !activeChildren[parentId]) return;
    const next = activeChildren[parentId].filter((id) => id !== childId);
    if (next.length === 0) delete activeChildren[parentId];
    else activeChildren[parentId] = next;
  };

  if (type === 'subagent') {
    const id = String(data.id || ev.text || '').trim();
    if (!id) return prev;
    const rawStatus = String(data.status || 'running').trim();
    const rawParent = String(data.parent_id || '').trim();
    if (rawParent) parents[id] = rawParent;
    const parentId = rawParent || parents[id] || '';

    if (rawStatus === 'gone') {
      delete statuses[id];
      delete parents[id];
      removeChild(parentId, id);
      hiddenIds[id] = true;
      updateParentStatus(statuses, activeChildren, parentId, primaryAgentId);
      return { statuses, parents, activeChildren, hiddenIds };
    }
    delete hiddenIds[id];
    if (rawStatus === 'running' || rawStatus === 'thinking') {
      statuses[id] = { kind: 'running', label: 'THINKING' };
      if (parentId) {
        const list = activeChildren[parentId] ?? [];
        if (!list.includes(id)) list.push(id);
        activeChildren[parentId] = list;
        updateParentStatus(statuses, activeChildren, parentId, primaryAgentId);
      }
    } else if (rawStatus === 'idle' || rawStatus === 'done') {
      statuses[id] = { kind: 'done', label: 'DONE' };
      removeChild(parentId, id);
      updateParentStatus(statuses, activeChildren, parentId, primaryAgentId);
    } else {
      statuses[id] = normalizeAgentStatus(rawStatus);
    }
    return { statuses, parents, activeChildren, hiddenIds };
  }

  if (type === 'tool_call') {
    const subId = typeof data.subagent_id === 'string' ? data.subagent_id.trim() : '';
    const agentId = subId || primaryAgentId;
    if (!agentId) return prev;
    const toolName = (ev.tool_name || '').trim();
    if (toolName === 'ask_user' || toolName === 'delegate_task') {
      statuses[agentId] = { kind: 'waiting', label: 'WAITING' };
    } else {
      statuses[agentId] = { kind: 'running', label: `TOOL:${shortenToolName(toolName)}` };
    }
    return { statuses, parents, activeChildren, hiddenIds };
  }

  if (type === 'observation') {
    const subId = typeof data.subagent_id === 'string' ? data.subagent_id.trim() : '';
    const agentId = subId || primaryAgentId;
    if (!agentId) return prev;
    const kids = activeChildren[agentId] ?? [];
    if (kids.length > 0) {
      statuses[agentId] = { kind: 'waiting', label: 'WAITING' };
    } else {
      statuses[agentId] = { kind: 'running', label: 'THINKING' };
    }
    return { statuses, parents, activeChildren, hiddenIds };
  }

  if (type === 'user_prompt') {
    if (primaryAgentId) {
      statuses[primaryAgentId] = { kind: 'waiting', label: 'WAITING' };
    }
    return { statuses, parents, activeChildren, hiddenIds };
  }

  return prev;
}
