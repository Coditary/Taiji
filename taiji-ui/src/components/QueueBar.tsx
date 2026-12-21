export function QueueBar({
  items,
  onPromote,
  onDrop,
}: {
  items: string[];
  onPromote: () => void;
  onDrop: () => void;
}) {
  if (items.length === 0) return null;
  const preview = items[0].replace(/\s+/g, ' ').slice(0, 72);
  const extra = items.length > 1 ? ` (+${items.length - 1})` : '';
  return (
    <div className="queue-bar" data-testid="queue.status-bar">
      <span className="queue-bar-text">» {preview}{extra}</span>
      <span className="queue-bar-actions">
        <button type="button" title="Send next" onClick={onPromote}>↑</button>
        <button type="button" title="Drop next" onClick={onDrop}>🗑</button>
      </span>
    </div>
  );
}
