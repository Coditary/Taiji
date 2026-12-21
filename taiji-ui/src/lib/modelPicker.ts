import type { ProviderModelOption } from '../types/protocol';

export interface ModelPickerItem {
  id: string;
  label: string;
  rawId: string;
  isCustom: boolean;
}

/** Human-readable model name; mirrors taiji-tui/src/model_display.hpp. */
export function formatModelDisplayLabel(model: string): string {
  let out = model.trim();
  if (out.startsWith('ollama/') && out.length > 'ollama/'.length) {
    out = out.slice('ollama/'.length);
  }
  if (out.endsWith('.gguf') && out.length > '.gguf'.length) {
    out = out.slice(0, -'.gguf'.length);
  }
  return out;
}

function sortKey(option: ProviderModelOption): string {
  const label = formatModelDisplayLabel(option.name || option.id);
  return (label || option.id).toLowerCase();
}

export function sortModelOptions(models: ProviderModelOption[]): ProviderModelOption[] {
  return [...models].sort((a, b) => {
    const ka = sortKey(a);
    const kb = sortKey(b);
    if (ka !== kb) return ka.localeCompare(kb);
    return a.id.localeCompare(b.id);
  });
}

function fuzzyScore(queryLower: string, candidateRaw: string): number | null {
  const candidate = candidateRaw.toLowerCase();
  if (!queryLower) return 0;
  if (candidate === queryLower) return 10000;
  if (candidate.startsWith(queryLower)) return 5000 - (candidate.length - queryLower.length);
  const subIdx = candidate.indexOf(queryLower);
  if (subIdx >= 0) return 3000 - subIdx * 4 - (candidate.length - queryLower.length);

  let qi = 0;
  let score = 0;
  let consecutive = 0;
  for (let ci = 0; ci < candidate.length && qi < queryLower.length; ci++) {
    if (candidate[ci] === queryLower[qi]) {
      qi++;
      consecutive++;
      const atBoundary =
        ci === 0 ||
        candidate[ci - 1] === '/' ||
        candidate[ci - 1] === '-' ||
        candidate[ci - 1] === '_' ||
        candidate[ci - 1] === ':' ||
        candidate[ci - 1] === '.' ||
        candidate[ci - 1] === ' ';
      score += 10 + consecutive * 6 + (atBoundary ? 12 : 0);
    } else {
      consecutive = 0;
    }
  }
  if (qi < queryLower.length) return null;
  return score - (candidate.length - queryLower.length);
}

export function buildModelPickerItems(
  models: ProviderModelOption[],
  query: string,
): ModelPickerItem[] {
  const sorted = sortModelOptions(models);
  const trimmed = query.trim();
  const qLower = trimmed.toLowerCase();

  const toItem = (m: ProviderModelOption): ModelPickerItem => ({
    id: m.id,
    label: formatModelDisplayLabel(m.name || m.id) || m.id,
    rawId: m.id,
    isCustom: false,
  });

  if (!trimmed) {
    return sorted.map(toItem);
  }

  const scored: { item: ModelPickerItem; score: number; order: number }[] = [];
  let hasExactMatch = false;

  sorted.forEach((m, idx) => {
    const item = toItem(m);
    if (
      m.id.toLowerCase() === qLower ||
      m.name.toLowerCase() === qLower ||
      item.label.toLowerCase() === qLower
    ) {
      hasExactMatch = true;
    }
    const candidates = [item.label, m.id, m.name].filter(Boolean);
    let best: number | null = null;
    for (const c of candidates) {
      const s = fuzzyScore(qLower, c);
      if (s !== null && (best === null || s > best)) {
        best = s;
      }
    }
    if (best !== null) {
      scored.push({ item, score: best, order: idx });
    }
  });

  scored.sort((a, b) => {
    if (b.score !== a.score) return b.score - a.score;
    return a.order - b.order;
  });

  const out = scored.map((entry) => entry.item);
  if (!hasExactMatch) {
    out.push({
      id: trimmed,
      label: trimmed,
      rawId: trimmed,
      isCustom: true,
    });
  }
  return out;
}

export function isCurrentModelOption(item: ModelPickerItem, currentModel: string): boolean {
  if (item.isCustom) return false;
  const cur = currentModel.trim().toLowerCase();
  if (!cur) return false;
  const curDisplay = formatModelDisplayLabel(currentModel).toLowerCase();
  return (
    item.id.toLowerCase() === cur ||
    item.label.toLowerCase() === cur ||
    item.label.toLowerCase() === curDisplay ||
    formatModelDisplayLabel(item.id).toLowerCase() === curDisplay
  );
}

export function findCurrentModelIndex(items: ModelPickerItem[], currentModel: string): number {
  const idx = items.findIndex((item) => isCurrentModelOption(item, currentModel));
  return idx >= 0 ? idx : 0;
}
