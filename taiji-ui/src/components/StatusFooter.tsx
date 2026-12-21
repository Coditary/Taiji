import type { ConnectionState } from '../lib/ws';

interface StatusFooterProps {
  workDir: string;
  hudLine: string;
  connection: ConnectionState;
  questionActive?: boolean;
  running?: boolean;
  queued?: number;
}

function shortenPath(p: string): string {
  const m = p.match(/^\/home\/[^/]+(\/.*)?$/);
  if (m) return `~${m[1] ?? ''}`;
  return p;
}

export function StatusFooter({
  workDir,
  hudLine,
  connection,
  questionActive,
  running,
  queued = 0,
}: StatusFooterProps) {
  const display = shortenPath(workDir);
  let hint = 'Tab: focus · Shift+Enter: newline · Enter: send · Esc: stop';
  if (questionActive) hint = 'Answer the question · Esc: cancel';
  else if (running && queued > 0) hint = `Generating... · ${queued} queued`;
  else if (running) hint = 'Generating... · Esc to stop';
  else if (queued > 0) hint = 'Enter queues another message';

  return (
    <footer className="status-footer" data-testid="status.footer">
      <div className="status-footer-left">
        <span className="status-footer-path" title={`${workDir} (${connection})`}>
          {display || '—'}
        </span>
      </div>
      <div className="status-footer-right">
        {hudLine && !questionActive ? <span className="status-footer-hud">{hudLine}</span> : null}
        {hint ? <span className="status-footer-hint">{hint}</span> : null}
      </div>
    </footer>
  );
}