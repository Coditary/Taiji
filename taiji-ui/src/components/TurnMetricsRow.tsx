import type { TurnMetrics } from '../types/protocol';
import { formatTurnMetricsLine } from '../lib/formatTurnMetrics';
import { useAppearance } from '../lib/appearanceContext';

interface TurnMetricsRowProps {
  metrics?: TurnMetrics;
  actionsDisabled?: boolean;
  onRedo?: () => void;
  onCopy?: () => void;
  onBranch?: () => void;
}

export function TurnMetricsRow({
  metrics,
  actionsDisabled,
  onRedo,
  onCopy,
  onBranch,
}: TurnMetricsRowProps) {
  const prefs = useAppearance();
  const line = formatTurnMetricsLine(metrics);
  const showActions =
    prefs.turn_metrics_show_actions && !actionsDisabled && (onRedo || onCopy || onBranch);

  if (!line && !showActions) return null;

  return (
    <div className="turn-metrics-row">
      {line ? <span className="turn-metrics-text">{line}</span> : <span />}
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