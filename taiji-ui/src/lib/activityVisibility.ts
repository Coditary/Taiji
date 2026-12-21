import type { AgentEvent } from '../types/protocol';

/** Internal agent tools — not shown in the chat activity strip (matches TUI clustered default). */
const HIDDEN_ACTIVITY_TOOLS = new Set(['turn_route']);

const FILE_EDIT_TOOLS = new Set(['edit_file', 'write_file', 'batch_edit', 'manage_file']);

const PROMINENT_TOOLS = new Set([
  'ask_user',
  'decide',
  'decision_remember',
  'invoke_skill',
]);

export function isProminentActivityEvent(ev: AgentEvent): boolean {
  if (
    ev.type === 'error' ||
    ev.type === 'subagent' ||
    ev.type === 'thought' ||
    ev.is_ask_user ||
    ev.is_decision ||
    ev.is_skill ||
    Boolean(ev.diff)
  ) {
    return true;
  }
  const tool = (ev.tool_name || '').trim().toLowerCase();
  if (FILE_EDIT_TOOLS.has(tool) || PROMINENT_TOOLS.has(tool)) {
    return true;
  }
  return false;
}

export function isVisibleActivityEvent(ev: AgentEvent): boolean {
  const tool = (ev.tool_name || '').trim().toLowerCase();
  if (tool && HIDDEN_ACTIVITY_TOOLS.has(tool)) {
    return false;
  }
  if (ev.type === 'step' || ev.type === 'thought' || ev.type === 'think_delta') {
    return false;
  }
  return (
    ev.type === 'tool_call' ||
    ev.type === 'observation' ||
    ev.type === 'error' ||
    ev.type === 'subagent' ||
    Boolean(ev.diff)
  );
}

export function visibleActivityEvents(events?: AgentEvent[]): AgentEvent[] {
  if (!events?.length) return [];
  return events.filter(isVisibleActivityEvent);
}

/** When density is ignore, hide mundane tool rows (errors/diffs/subagents stay). */
export function visibleActivityEventsForDensity(
  events: AgentEvent[] | undefined,
  density: string,
): AgentEvent[] {
  const base = visibleActivityEvents(events);
  if (density !== 'ignore') return base;
  return base.filter((ev) => isProminentActivityEvent(ev) || ev.type === 'error');
}