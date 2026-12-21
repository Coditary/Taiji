import { useMemo, useState } from 'react';
import type { AgentEvent } from '../types/protocol';
import {
  buildActivityLayout,
  formatTraceDuration,
  formatTraceParameters,
  mundaneClusterSummary,
  stableTraceStepId,
  traceStepLabel,
} from '../lib/activityLayout';
import { parseUnifiedDiff } from '../lib/markdown';
import { useAppearance } from '../lib/appearanceContext';

interface SplitDiffCell {
  kind: 'ctx' | 'add' | 'del' | 'empty';
  lineNo: number | null;
  text: string;
}

interface SplitDiffRow {
  meta?: string;
  left?: SplitDiffCell;
  right?: SplitDiffCell;
}

function buildSplitDiffRows(diff: string): SplitDiffRow[] {
  const rows: SplitDiffRow[] = [];
  const rawLines = diff.split('\n');
  let oldLine = 0;
  let newLine = 0;
  let oldPending: SplitDiffCell[] = [];
  let newPending: SplitDiffCell[] = [];

  const flush = () => {
    const count = Math.max(oldPending.length, newPending.length);
    for (let i = 0; i < count; i++) {
      rows.push({
        left: oldPending[i] ?? { kind: 'empty', lineNo: null, text: '' },
        right: newPending[i] ?? { kind: 'empty', lineNo: null, text: '' },
      });
    }
    oldPending = [];
    newPending = [];
  };

  for (const line of rawLines) {
    if (line.startsWith('--- ') || line.startsWith('+++ ') || line.startsWith('diff ')) {
      continue;
    }
    if (line.startsWith('@@')) {
      flush();
      const match = /@@\s+-(\d+)(?:,\d+)?\s+\+(\d+)(?:,\d+)?\s+@@/.exec(line);
      if (match) {
        oldLine = Number(match[1]);
        newLine = Number(match[2]);
      }
      rows.push({ meta: line });
      continue;
    }
    if (line.startsWith('-')) {
      oldPending.push({ kind: 'del', lineNo: oldLine++, text: line.slice(1) });
    } else if (line.startsWith('+')) {
      newPending.push({ kind: 'add', lineNo: newLine++, text: line.slice(1) });
    } else if (line.startsWith(' ')) {
      flush();
      const text = line.slice(1);
      rows.push({
        left: { kind: 'ctx', lineNo: oldLine++, text },
        right: { kind: 'ctx', lineNo: newLine++, text },
      });
    }
  }
  flush();
  return rows;
}

function DiffBlock({ diff, sideBySide }: { diff: string; sideBySide: boolean }) {
  const parsed = useMemo(() => parseUnifiedDiff(diff), [diff]);
  const splitRows = useMemo(() => (sideBySide ? buildSplitDiffRows(diff) : []), [diff, sideBySide]);

  if (sideBySide) {
    return (
      <div className="trace-diff is-side-by-side">
        <div className="trace-section-label">Diff</div>
        <div className="diff-split-grid">
          {splitRows.map((row, i) =>
            row.meta ? (
              <div key={i} className="diff-line is-meta diff-split-meta">
                {row.meta}
              </div>
            ) : (
              <div key={i} className="diff-split-row">
                <div className={`diff-split-cell is-${row.left?.kind ?? 'empty'}`}>
                  <span className="diff-split-ln">{row.left?.lineNo ?? ''}</span>
                  <span className="diff-split-code">{row.left?.text || ' '}</span>
                </div>
                <div className={`diff-split-cell is-${row.right?.kind ?? 'empty'}`}>
                  <span className="diff-split-ln">{row.right?.lineNo ?? ''}</span>
                  <span className="diff-split-code">{row.right?.text || ' '}</span>
                </div>
              </div>
            ),
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="trace-diff">
      <div className="trace-section-label">Diff</div>
      <pre className="trace-pre">
        {parsed.lines.map((line, i) => (
          <div key={i} className={`diff-line is-${line.kind}`}>
            {line.text || ' '}
          </div>
        ))}
      </pre>
    </div>
  );
}

function stepStatus(ev: AgentEvent): 'ok' | 'error' | 'running' {
  const text = (ev.text || '').trim();
  if (ev.type === 'error' || /^error\b/i.test(text)) return 'error';
  if (ev.duration_ms == null && !text && ev.type === 'tool_call') return 'running';
  return 'ok';
}

function formatTraceResult(raw: string, format: string): string {
  const trimmed = raw.trim();
  if (!trimmed || format !== 'json') return trimmed;
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2);
  } catch {
    return trimmed;
  }
}

function StepRow({
  ev,
  stepId,
  isOpen,
  onToggle,
  showParameters,
  showResult,
  resultFormat,
  diffSideBySide,
}: {
  ev: AgentEvent;
  stepId: string;
  isOpen: boolean;
  onToggle: (id: string) => void;
  showParameters: boolean;
  showResult: boolean;
  resultFormat: string;
  diffSideBySide: boolean;
}) {
  const status = stepStatus(ev);
  const { name, subtitle } = traceStepLabel(ev);
  const parameters = showParameters ? formatTraceParameters(ev.args) : '';
  const result = showResult ? (ev.text || '').trim() : '';
  const errorText =
    status === 'error'
      ? result.replace(/^error:\s*/i, '').trim() || result
      : '';
  const resultBody = status === 'error' ? '' : formatTraceResult(result, resultFormat);
  const hasDetails = Boolean(errorText || parameters || resultBody || ev.diff);
  const icon = status === 'ok' ? '✓' : status === 'error' ? '×' : '·';
  const duration = status === 'running' ? '' : formatTraceDuration(ev.duration_ms ?? 0);

  return (
    <div className="trace-item">
      <button
        type="button"
        className={`trace-row ${status === 'error' ? 'is-error' : ''}`}
        onClick={() => hasDetails && onToggle(stepId)}
      >
        <span className={`trace-status-${status}`}>{icon}</span>
        <span className="trace-row-label">
          {name}
          {subtitle ? ` · ${subtitle}` : ''}
          {duration ? ` · ${duration}` : ''}
        </span>
        {hasDetails ? <span className="trace-chevron">{isOpen ? '‹' : '›'}</span> : null}
      </button>
      {isOpen && hasDetails ? (
        <div className="trace-detail-rail">
          {errorText ? (
            <div className="trace-error-text">
              {errorText.startsWith('error:') ? errorText : `error: ${errorText}`}
            </div>
          ) : null}
          {parameters ? (
            <>
              <div className="trace-section-label">Parameters</div>
              <pre className="trace-pre">{parameters}</pre>
            </>
          ) : null}
          {resultBody ? (
            <>
              <div className="trace-section-label">Result</div>
              <pre className="trace-pre">{resultBody}</pre>
            </>
          ) : null}
          {ev.diff ? <DiffBlock diff={ev.diff} sideBySide={diffSideBySide} /> : null}
        </div>
      ) : null}
    </div>
  );
}

function ExploreGroup({
  groupId,
  events,
  stepIds,
  isOpen,
  defaultExpandAll,
  openIds,
  onToggle,
  showParameters,
  showResult,
  resultFormat,
  diffSideBySide,
}: {
  groupId: string;
  events: AgentEvent[];
  stepIds: string[];
  isOpen: boolean;
  defaultExpandAll?: boolean;
  openIds: ReadonlySet<string>;
  onToggle: (id: string) => void;
  showParameters: boolean;
  showResult: boolean;
  resultFormat: string;
  diffSideBySide: boolean;
}) {
  const summary = mundaneClusterSummary(events);

  return (
    <div className="trace-group">
      <button type="button" className="trace-row" onClick={() => onToggle(groupId)}>
        <span className="trace-chevron">{isOpen ? '‹' : '›'}</span>
        <span>{summary}</span>
      </button>
      {isOpen ? (
        <div className="trace-rail">
          {events.map((ev, idx) => (
            <StepRow
              key={stepIds[idx]}
              ev={ev}
              stepId={stepIds[idx]}
              isOpen={Boolean(defaultExpandAll) || openIds.has(stepIds[idx])}
              onToggle={onToggle}
              showParameters={showParameters}
              showResult={showResult}
              resultFormat={resultFormat}
              diffSideBySide={diffSideBySide}
            />
          ))}
        </div>
      ) : null}
    </div>
  );
}

export function ActivityTrace({
  events,
  pipelineTitle,
  actorLabel,
  generating,
  defaultExpandAll,
}: {
  events?: AgentEvent[];
  pipelineTitle?: string;
  actorLabel?: string;
  generating?: boolean;
  defaultExpandAll?: boolean;
}) {
  const prefs = useAppearance();
  const density = prefs.tool_call_density;
  const diffSideBySide = prefs.file_diff_layout === 'side_by_side';
  const layout = useMemo(() => buildActivityLayout(events, density), [events, density]);
  const [openIds, setOpenIds] = useState<Set<string>>(() => new Set());
  const toggle = (id: string) => {
    setOpenIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };
  if (layout.length === 0 && !generating) return null;
  const root = actorLabel || pipelineTitle || '';
  const seenIds = new Map<string, number>();

  return (
    <div className="trace-root" data-testid="activity.log">
      <div className="trace-rail">
        {root ? (
          <div className="trace-row is-static">
            <span>☁ {root}</span>
          </div>
        ) : null}
        {layout.map((row) => {
          if (row.kind === 'mundane_cluster') {
            const stepIds = row.events.map((ev) => stableTraceStepId(ev, seenIds));
            const groupId = `group:${stepIds[0]}`;
            return (
              <ExploreGroup
                key={groupId}
                groupId={groupId}
                events={row.events}
                stepIds={stepIds}
                isOpen={Boolean(defaultExpandAll) || openIds.has(groupId)}
                defaultExpandAll={defaultExpandAll}
                openIds={openIds}
                onToggle={toggle}
                showParameters={prefs.tool_expand_show_parameters}
                showResult={prefs.tool_expand_show_result}
                resultFormat={prefs.tool_expand_result_format}
                diffSideBySide={diffSideBySide}
              />
            );
          }
          const stepId = stableTraceStepId(row.event, seenIds);
          return (
            <StepRow
              key={stepId}
              ev={row.event}
              stepId={stepId}
              isOpen={Boolean(defaultExpandAll) || openIds.has(stepId)}
              onToggle={toggle}
              showParameters={prefs.tool_expand_show_parameters}
              showResult={prefs.tool_expand_show_result}
              resultFormat={prefs.tool_expand_result_format}
              diffSideBySide={diffSideBySide}
            />
          );
        })}
        {generating ? (
          <div className="trace-row is-static">
            <span className="trace-status-running">·</span>
            <span>Generating response…</span>
          </div>
        ) : null}
      </div>
    </div>
  );
}
