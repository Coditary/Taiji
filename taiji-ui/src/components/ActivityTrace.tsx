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

function DiffBlock({ diff, sideBySide }: { diff: string; sideBySide: boolean }) {
  const parsed = useMemo(() => parseUnifiedDiff(diff), [diff]);

  return (
    <div className={`trace-diff ${sideBySide ? 'is-side-by-side' : ''}`}>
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

function StepRow({
  ev,
  stepId,
  isOpen,
  onToggle,
  showParameters,
  showResult,
  diffSideBySide,
}: {
  ev: AgentEvent;
  stepId: string;
  isOpen: boolean;
  onToggle: (id: string) => void;
  showParameters: boolean;
  showResult: boolean;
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
  const resultBody = status === 'error' ? '' : result;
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
  openIds,
  onToggle,
  showParameters,
  showResult,
  diffSideBySide,
}: {
  groupId: string;
  events: AgentEvent[];
  stepIds: string[];
  isOpen: boolean;
  openIds: ReadonlySet<string>;
  onToggle: (id: string) => void;
  showParameters: boolean;
  showResult: boolean;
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
              isOpen={openIds.has(stepIds[idx])}
              onToggle={onToggle}
              showParameters={showParameters}
              showResult={showResult}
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
}: {
  events?: AgentEvent[];
  pipelineTitle?: string;
  actorLabel?: string;
  generating?: boolean;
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
                isOpen={openIds.has(groupId)}
                openIds={openIds}
                onToggle={toggle}
                showParameters={prefs.tool_expand_show_parameters}
                showResult={prefs.tool_expand_show_result}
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
              isOpen={openIds.has(stepId)}
              onToggle={toggle}
              showParameters={prefs.tool_expand_show_parameters}
              showResult={prefs.tool_expand_show_result}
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
