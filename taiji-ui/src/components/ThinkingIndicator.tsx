export function ThinkingIndicator({ active, label = 'Working…' }: { active: boolean; label?: string }) {
  if (!active) return null;
  return (
    <div className="thinking-indicator" aria-live="polite">
      <span className="thinking-indicator-dots" aria-hidden>
        <span />
        <span />
        <span />
      </span>
      <span className="thinking-indicator-label">{label}</span>
    </div>
  );
}