export type ContextBarStyle = 'subcell' | 'line' | 'block' | 'braille' | 'ascii';

export interface ContextBarSegments {
  prefix: string;
  filled: string;
  empty: string;
  suffix: string;
}

export interface ContextBarRun {
  text: string;
  color?: string;
}

export interface ContextBarRuns {
  prefix: string;
  runs: ContextBarRun[];
  empty: string;
  suffix: string;
}

export const CONTEXT_ITEM_COLORS: Record<string, string> = {
  system: 'var(--quick-code)',
  rules: 'var(--logo-top)',
  rag: 'var(--quick-test)',
  memory: 'var(--logo-mid)',
  router: 'var(--status-idle)',
  decisions: 'var(--logo-bottom)',
  skills: 'var(--status-ok)',
  mcp: 'var(--git-branch)',
  tools: 'var(--status-warn)',
  chat: 'var(--quick-git)',
  tool_outputs: 'var(--accent)',
};

export function getContextItemColor(id: string): string | undefined {
  return CONTEXT_ITEM_COLORS[id];
}

const BRAILLE_PARTIAL = ['⣄', '⣤', '⣦', '⣶', '⣷'] as const;
const SUBCELL_EIGHTHS = ['▏', '▎', '▍', '▌', '▋', '▊', '▉'] as const;

export function normalizeContextBarStyle(raw: string | undefined): ContextBarStyle {
  switch ((raw || '').trim().toLowerCase()) {
    case 'line':
    case 'rule':
    case 'thin':
      return 'line';
    case 'block':
    case 'shade':
    case 'blocks':
      return 'block';
    case 'braille':
    case 'dots':
      return 'braille';
    case 'ascii':
    case 'brackets':
    case 'hash':
      return 'ascii';
    case 'subcell':
    case 'smooth':
    case 'eighth':
    case '':
    default:
      return 'subcell';
  }
}

export function formatContextTokens(tokens: number): string {
  const n = Math.max(0, Math.round(tokens));
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 100_000 && n % 1000 === 0) return `${n / 1000}k`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

export function formatContextDataLine(tokens: number, contextWindow: number): string {
  if (contextWindow > 0) {
    return `${formatContextTokens(tokens)} / ${formatContextTokens(contextWindow)} tok`;
  }
  return `${formatContextTokens(tokens)} tok`;
}

export function formatContextCost(usd: number | undefined): string {
  if (!usd || usd <= 0) return '';
  return usd < 0.01 ? `$${usd.toFixed(4)}` : `$${usd.toFixed(3)}`;
}

export function formatBreakdownLabel(item: { label: string; count?: number }): string {
  if (item.count && item.count > 0) {
    return `${item.label} (${item.count})`;
  }
  return item.label;
}

export function formatContextBarSegments(
  pct: number,
  width: number,
  rawStyle?: string,
): ContextBarSegments {
  const style = normalizeContextBarStyle(rawStyle);
  const w = Math.max(0, Math.floor(width));
  if (w === 0) return { prefix: '', filled: '', empty: '', suffix: '' };

  const clamped = Math.max(0, Math.min(100, Number.isFinite(pct) ? pct : 0));
  const ratio = clamped / 100;

  if (style === 'ascii') {
    if (w <= 2) {
      return { prefix: '[', filled: '', empty: '', suffix: w === 2 ? ']' : '' };
    }
    const inner = w - 2;
    let filled = Math.round(ratio * inner);
    if (clamped > 0 && filled === 0) filled = 1;
    filled = Math.max(0, Math.min(inner, filled));
    return {
      prefix: '[',
      filled: '#'.repeat(filled),
      empty: '-'.repeat(inner - filled),
      suffix: ']',
    };
  }

  if (style === 'line') {
    let filled = Math.round(ratio * w);
    if (clamped > 0 && filled === 0) filled = 1;
    filled = Math.max(0, Math.min(w, filled));
    return { prefix: '', filled: '━'.repeat(filled), empty: '─'.repeat(w - filled), suffix: '' };
  }

  if (style === 'block') {
    let filled = Math.round(ratio * w);
    if (clamped > 0 && filled === 0) filled = 1;
    filled = Math.max(0, Math.min(w, filled));
    return { prefix: '', filled: '█'.repeat(filled), empty: '░'.repeat(w - filled), suffix: '' };
  }

  if (style === 'braille') {
    const stepsPerCell = 6;
    const total = w * stepsPerCell;
    let steps = Math.round(ratio * total);
    if (clamped > 0 && steps === 0) steps = 1;
    steps = Math.max(0, Math.min(total, steps));
    const full = Math.floor(steps / stepsPerCell);
    const rem = steps % stepsPerCell;
    let filled = '⣿'.repeat(full);
    let used = full;
    if (rem > 0) {
      filled += BRAILLE_PARTIAL[rem - 1];
      used += 1;
    }
    return { prefix: '', filled, empty: '⣀'.repeat(Math.max(0, w - used)), suffix: '' };
  }

  // Default: "subcell" using ▏▎▍▌▋▊▉█ for 8x sub-cell smoothness.
  const subSteps = 8;
  const total = w * subSteps;
  let eighths = Math.round(ratio * total);
  if (clamped > 0 && eighths === 0) eighths = 1;
  eighths = Math.max(0, Math.min(total, eighths));
  const full = Math.floor(eighths / subSteps);
  const rem = eighths % subSteps;
  let filled = '█'.repeat(full);
  let used = full;
  if (rem > 0) {
    filled += SUBCELL_EIGHTHS[rem - 1];
    used += 1;
  }
  return { prefix: '', filled, empty: ' '.repeat(Math.max(0, w - used)), suffix: '' };
}

export function formatContextBarRuns(
  pct: number,
  width: number,
  rawStyle?: string,
  breakdown?: Array<{ id: string; tokens: number }>,
): ContextBarRuns {
  const seg = formatContextBarSegments(pct, width, rawStyle);
  const glyphs = Array.from(seg.filled);
  if (glyphs.length === 0) {
    return { prefix: seg.prefix, runs: [], empty: seg.empty, suffix: seg.suffix };
  }

  const positive = (breakdown ?? []).filter((item) => item.tokens > 0);
  const totalTok = positive.reduce((sum, item) => sum + item.tokens, 0);
  if (positive.length === 0 || totalTok <= 0) {
    return { prefix: seg.prefix, runs: [{ text: seg.filled }], empty: seg.empty, suffix: seg.suffix };
  }

  const ranges: Array<{ end: number; color?: string }> = [];
  let accum = 0;
  for (const item of positive) {
    accum += item.tokens / totalTok;
    ranges.push({ end: accum, color: getContextItemColor(item.id) });
  }
  ranges[ranges.length - 1].end = 1;

  const runs: ContextBarRun[] = [];
  for (let i = 0; i < glyphs.length; i += 1) {
    const center = (i + 0.5) / glyphs.length;
    let color = ranges[ranges.length - 1].color;
    for (const r of ranges) {
      if (center <= r.end) {
        color = r.color;
        break;
      }
    }
    const last = runs[runs.length - 1];
    if (last && last.color === color) {
      last.text += glyphs[i];
    } else {
      runs.push({ text: glyphs[i], color });
    }
  }
  return { prefix: seg.prefix, runs, empty: seg.empty, suffix: seg.suffix };
}
