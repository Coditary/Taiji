import type { TurnMetrics } from '../types/protocol';
import { formatTurnMetricsLine } from '../lib/formatTurnMetrics';
import { useAppearance } from '../lib/appearanceContext';

interface TurnMetricsRowProps {
  metrics?: TurnMetrics;
  agentLabel?: string;
  modelLabel?: string;
  actionsDisabled?: boolean;
  isSpeaking?: boolean;
  onSpeak?: () => void;
  onRedo?: () => void;
  onCopy?: () => void;
  onBranch?: () => void;
}

export function TurnMetricsRow({
  metrics,
  agentLabel,
  modelLabel,
  actionsDisabled,
  isSpeaking,
  onSpeak,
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
    (prefs.turn_metrics_show_actions && !actionsDisabled && (onSpeak || onRedo || onCopy || onBranch)) ||
    Boolean(isSpeaking && onSpeak);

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
          {onSpeak ? (
            <button
              type="button"
              className={`turn-action-btn${isSpeaking ? ' is-active' : ''}`}
              data-testid="turn.action.speak"
              title={isSpeaking ? 'Stop reading' : 'Read aloud'}
              aria-label={isSpeaking ? 'Stop reading' : 'Read aloud'}
              aria-pressed={Boolean(isSpeaking)}
              onClick={onSpeak}
            >
              {isSpeaking ? (
                <svg width="13" height="13" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
                  <rect x="6" y="6" width="12" height="12" rx="2" />
                </svg>
              ) : (
                <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                  <polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5" />
                  <path d="M15.54 8.46a5 5 0 0 1 0 7.07" />
                  <path d="M19.07 4.93a10 10 0 0 1 0 14.14" />
                </svg>
              )}
            </button>
          ) : null}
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
