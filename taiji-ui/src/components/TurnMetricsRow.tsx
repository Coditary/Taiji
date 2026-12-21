import type { TurnMetrics } from '../types/protocol';
import { formatTurnMetricsLine } from '../lib/formatTurnMetrics';
import { useAppearance } from '../lib/appearanceContext';

interface TurnMetricsRowProps {
  metrics?: TurnMetrics;
  agentLabel?: string;
  modelLabel?: string;
  actionsDisabled?: boolean;
  onRedo?: () => void;
  onCopy?: () => void;
  onBranch?: () => void;
}

export function TurnMetricsRow({
  metrics,
  agentLabel,
  modelLabel,
  actionsDisabled,
  onRedo,
  onCopy,
  onBranch,
}: TurnMetricsRowProps) {
  const prefs = useAppearance();
  const line = formatTurnMetricsLine(metrics);
  const agent = agentLabel?.trim() || '';
  const model = modelLabel?.trim() || '';
  const hasIdentity = Boolean(agent || model);
  const showActions =
    prefs.turn_metrics_show_actions && !actionsDisabled && (onRedo || onCopy || onBranch);

  if (!line && !hasIdentity && !showActions) return null;

  return (
    <div className="turn-metrics-row">
      {line || hasIdentity ? (
        <span className="turn-metrics-text">
          {agent ? <span className="turn-metrics-agent">{agent}</span> : null}
          {agent && model ? <span className="turn-metrics-sep"> · </span> : null}
          {model ? <span className="turn-metrics-model">{model}</span> : null}
          {hasIdentity && line ? <span className="turn-metrics-sep"> · </span> : null}
          {line}
        </span>
      ) : (
        <span />
      )}
      {showActions ? (
        <div className="turn-metrics-actions">
          {onRedo ? (
            <button type="button" className="turn-action-btn" title="Redo" onClick={onRedo}>
              ↻
            </button>
          ) : null}
          {onCopy ? (
            <button type="button" className="turn-action-btn" title="Copy reply" onClick={onCopy}>
              ⧉
            </button>
          ) : null}
          {onBranch ? (
            <button type="button" className="turn-action-btn" title="Branch session" onClick={onBranch}>
              ⑂
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
