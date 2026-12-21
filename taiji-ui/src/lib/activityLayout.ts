import type { AgentEvent } from '../types/protocol';
import type { ToolCallDensity } from './appearance';

/** English activity titles, matching taiji-tui/locales/en/tools.json names. */
const TOOL_TITLES: Record<string, string> = {
  list_dir: 'List',
  read_file: 'Read',
  write_file: 'Write',
  edit_file: 'Edit',
  file_outline: 'Outline',
  bg_process: 'Background',
  delegate_task: 'Delegate',
  workspace_checkpoint: 'Checkpoint',
  todo_plan: 'Plan',
  batch_edit: 'Batch edit',
  manage_file: 'Manage file',
  go_symbol_intel: 'Symbol Intel',
  glob_search: 'Find files',
  workspace_find: 'Find project',
  grep: 'Search',
  shell: 'Run',
  run_tests: 'Test',
  web_fetch: 'Fetch URL',
  git_inspect: 'Git Inspect',
  turn_route: 'Route',
  memory_recall: 'Recall',
  memory_remember: 'Remember',
  memory_revise: 'Revise memory',
  rag_search: 'Search docs',
  rag_index: 'Index docs',
  invoke_skill: 'Skill',
  skill_search: 'Find skill',
  decide: 'Decide',
  decision_remember: 'Save decision',
  ask_user: 'Ask',
  generate_image: 'Generate image',
  web_search: 'Web search',
  read_lints: 'Read lints',
};

export function formatTraceDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) ms = 0;
  const rounded = Math.round(ms);
  if (rounded < 1000) return `${rounded}ms`;
  if (rounded < 10000) {
    const text = (rounded / 1000).toFixed(1);
    return text.endsWith('.0') ? `${text.slice(0, -2)}s` : `${text}s`;
  }
  if (rounded < 60000) return `${Math.round(rounded / 1000)}s`;
  const total = Math.round(rounded / 1000);
  const hours = Math.floor(total / 3600);
  const mins = Math.floor((total % 3600) / 60);
  const secs = total % 60;
  if (hours > 0) return mins === 0 ? `${hours}h` : `${hours}h ${mins}m`;
  if (secs === 0) return `${mins}m`;
  return `${mins}m ${secs}s`;
}

function jsonStringField(args: string | undefined, key: string): string {
  if (!args) return '';
  try {
    const parsed = JSON.parse(args) as Record<string, unknown>;
    const value = parsed?.[key];
    return typeof value === 'string' ? value.trim() : '';
  } catch {
    return '';
  }
}

export function toolDisplayTitle(toolName: string): string {
  const name = toolName.trim();
  if (!name) return 'Tool';
  return TOOL_TITLES[name] || name.replace(/_/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase());
}

export function traceStepLabel(ev: AgentEvent): { name: string; subtitle?: string } {
  const tool = (ev.tool_name || '').trim();
  const title = toolDisplayTitle(tool);
  if (ev.is_ask_user || tool === 'ask_user') {
    const header = jsonStringField(ev.args, 'header');
    return { name: 'Question', subtitle: header || undefined };
  }
  if (ev.is_skill) {
    const skill = (ev.skill_name || jsonStringField(ev.args, 'skill') || jsonStringField(ev.args, 'name')).trim();
    return { name: 'Skill', subtitle: skill || undefined };
  }
  if (ev.is_decision || tool === 'decide' || tool === 'decision_remember') {
    const driver = jsonStringField(ev.args, 'title') || jsonStringField(ev.args, 'driver') || jsonStringField(ev.args, 'name');
    return { name: 'Decision', subtitle: driver || undefined };
  }
  if (ev.is_mcp) {
    const bits = [ev.mcp_server, tool ? title : ''].filter(Boolean);
    return { name: 'MCP', subtitle: bits.length ? bits.join(' · ') : undefined };
  }
  if (ev.type === 'error' && !tool) return { name: 'Error' };
  if (ev.type === 'thought') return { name: 'Thought' };
  if (tool && title) return { name: title };
  return { name: tool || 'Tool' };
}

export function formatTraceParameters(args: string | undefined): string {
  const raw = (args || '').trim();
  if (!raw) return '';
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
}

function sameTool(a: AgentEvent, b: AgentEvent): boolean {
  if (a.tool_id && b.tool_id) return a.tool_id === b.tool_id;
  const left = (a.tool_name || '').trim();
  const right = (b.tool_name || '').trim();
  return left !== '' && left === right;
}

/** Stable across re-renders and appended websocket events. Duplicate payloads get a suffix. */
export function stableTraceStepId(ev: AgentEvent, seen: Map<string, number>): string {
  const base = ev.tool_id
    ? `tool:${ev.tool_id}`
    : [
        'step',
        ev.type,
        ev.tool_name || '',
        ev.timestamp || '',
        String(ev.step ?? ''),
        (ev.args || '').slice(0, 64),
        (ev.text || '').slice(0, 64),
      ].join(':');
  const n = seen.get(base) ?? 0;
  seen.set(base, n + 1);
  return n === 0 ? base : `${base}#${n}`;
}

/** Fold a following observation into its tool call so one row owns parameters and result. */
export function pairToolObservations(events: AgentEvent[]): AgentEvent[] {
  const out: AgentEvent[] = [];
  for (let i = 0; i < events.length; i++) {
    const ev = events[i];
    const next = events[i + 1];
    if (ev.type === 'tool_call' && next?.type === 'observation' && sameTool(ev, next)) {
      const duration = Math.max(ev.duration_ms || 0, next.duration_ms || 0);
      out.push({
        ...ev,
        text: (next.text || ev.text || '').trim(),
        diff: ev.diff || next.diff,
        duration_ms: duration > 0 ? duration : ev.duration_ms,
      });
      i += 1;
      continue;
    }
    out.push(ev);
  }
  return out;
}
import {
  isProminentActivityEvent,
  visibleActivityEvents,
  visibleActivityEventsForDensity,
} from './activityVisibility';

export type ActivityLayoutRow =
  | { kind: 'entry'; index: number; event: AgentEvent }
  | { kind: 'mundane_cluster'; begin: number; end: number; events: AgentEvent[] };

const FILE_READ = new Set(['read_file', 'read_mmap']);
const SEARCH = new Set(['grep', 'workspace_find', 'rag_search', 'find']);
const LIST = new Set(['glob', 'list_dir', 'outline', 'globwalk']);

/** Mirrors TUI ActivityLog::mundane_cluster_summary (Clustered mode). */
export function mundaneClusterSummary(events: AgentEvent[]): string {
  let files = 0;
  let searches = 0;
  let lists = 0;
  let other = 0;
  for (const ev of events) {
    const name = (ev.tool_name || '').trim().toLowerCase();
    if (FILE_READ.has(name)) files += 1;
    else if (SEARCH.has(name)) searches += 1;
    else if (LIST.has(name)) lists += 1;
    else other += 1;
  }
  const parts: string[] = [];
  if (files > 0) parts.push(`${files} ${files === 1 ? 'file' : 'files'}`);
  if (searches > 0) parts.push(`${searches} ${searches === 1 ? 'search' : 'searches'}`);
  if (lists > 0) parts.push(`${lists} ${lists === 1 ? 'listing' : 'listings'}`);
  if (other > 0) parts.push(`${other} ${other === 1 ? 'step' : 'steps'}`);
  if (parts.length === 0) return `${events.length} steps`;
  return `Explored ${parts.join(', ')}`;
}

export function buildActivityLayout(
  events?: AgentEvent[],
  density: ToolCallDensity = 'subtree',
): ActivityLayoutRow[] {
  const visible = pairToolObservations(visibleActivityEventsForDensity(events, density));
  if (visible.length === 0) return [];

  if (density === 'clustered') {
    const rows: ActivityLayoutRow[] = [];
    let i = 0;
    while (i < visible.length) {
      const ev = visible[i];
      if (isProminentActivityEvent(ev)) {
        rows.push({ kind: 'entry', index: i, event: ev });
        i += 1;
        continue;
      }
      let j = i;
      while (j < visible.length && !isProminentActivityEvent(visible[j])) {
        j += 1;
      }
      rows.push({
        kind: 'mundane_cluster',
        begin: i,
        end: j,
        events: visible.slice(i, j),
      });
      i = j;
    }
    return rows;
  }

  return visible.map((event, index) => ({ kind: 'entry', index, event }));
}