import type { TurnMetrics } from '../types/protocol';

function sec(ms?: number): string | null {
  if (ms == null || ms <= 0) return null;
  return `${(ms / 1000).toFixed(ms >= 10_000 ? 0 : 1)}s`;
}

/** Rough parity with taiji_format_turn_metrics / TurnMetricsNote line. */
export function formatTurnMetricsLine(metrics?: TurnMetrics): string {
  if (!metrics) return '';
  const parts: string[] = [];
  const total = sec(metrics.total_duration_ms);
  if (total) parts.push(`${total} total`);
  const wait = sec(metrics.wait_duration_ms);
  if (wait) parts.push(`${wait} loading`);
  const think = sec(metrics.thinking_duration_ms);
  if (think) parts.push(`${think} thinking`);
  const gen = sec(metrics.generation_duration_ms);
  if (gen) parts.push(`${gen} generating`);
  if (metrics.output_tokens) parts.push(`${metrics.output_tokens} tok`);
  if (metrics.tokens_per_sec && metrics.tokens_per_sec > 0) {
    parts.push(`${metrics.tokens_per_sec.toFixed(1)} tok/s`);
  }
  return parts.join(' · ');
}