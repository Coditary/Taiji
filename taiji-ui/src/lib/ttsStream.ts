const COMMON_ABBREVS = new Set([
  'z', 'b', 'u', 'a', 'd', 'h', 's',
  'bzw', 'usw', 'etc', 'ca', 'nr', 'dr', 'prof',
  'mr', 'mrs', 'ms', 'st', 'vs', 'bsp', 'vgl',
  'inkl', 'evtl', 'ggf', 'abs', 'fig', 'abb',
  'e.g', 'i.e',
]);

export function splitSpokenSentences(script: string): string[] {
  const text = script.trim();
  if (!text) return [];
  const raw: string[] = [];
  let start = 0;

  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (ch !== '.' && ch !== '!' && ch !== '?') continue;
    while (i + 1 < text.length && (text[i + 1] === '.' || text[i + 1] === '!' || text[i + 1] === '?')) {
      i++;
    }
    if (i + 1 < text.length && !/\s/.test(text[i + 1])) continue;
    if (ch === '.' && endsWithAbbrev(text.slice(start, i))) continue;
    const part = text.slice(start, i + 1).trim();
    if (part) raw.push(part);
    start = i + 1;
  }
  if (start < text.length) {
    const tail = text.slice(start).trim();
    if (tail) raw.push(tail);
  }

  const merged: string[] = [];
  for (const s of raw) {
    if (merged.length > 0 && merged[merged.length - 1].length < 8) {
      merged[merged.length - 1] = `${merged[merged.length - 1]} ${s}`;
      continue;
    }
    merged.push(s);
  }
  if (merged.length > 1 && merged[merged.length - 1].length < 8) {
    merged[merged.length - 2] = `${merged[merged.length - 2]} ${merged[merged.length - 1]}`;
    merged.pop();
  }
  return merged;
}

function endsWithAbbrev(prefix: string): boolean {
  const trimmed = prefix.trimEnd();
  const match = /([^\s("]+)$/.exec(trimmed);
  if (!match) return false;
  const token = match[1].replace(/^[.,;:!?"'()[\]]+|[.,;:!?"'()[\]]+$/g, '').toLowerCase();
  if (!token) return false;
  if (token.length === 1 && /[a-zäöüß]/i.test(token)) return true;
  return COMMON_ABBREVS.has(token);
}

export interface TTSChunkResult {
  mode: 'audio';
  blob: Blob;
}

export interface TTSStreamCallbacks {
  synthesize: (sentence: string, signal: AbortSignal) => Promise<TTSChunkResult | { mode: 'browser'; script: string }>;
  playBlob: (blob: Blob, signal: AbortSignal) => Promise<void>;
  playBrowser: (script: string, signal: AbortSignal) => Promise<void>;
}

/**
 * Plays sentences sequentially while prefetching the next sentence in parallel
 * so playback starts as soon as sentence 1 finishes synthesizing.
 */
export async function runTTSStreamQueue(
  sentences: string[],
  signal: AbortSignal,
  cbs: TTSStreamCallbacks,
): Promise<void> {
  if (sentences.length === 0 || signal.aborted) return;

  let nextPromise: Promise<TTSChunkResult | { mode: 'browser'; script: string }> | null =
    cbs.synthesize(sentences[0], signal);

  for (let i = 0; i < sentences.length; i++) {
    if (signal.aborted) return;
    const currentPromise = nextPromise ?? cbs.synthesize(sentences[i], signal);
    nextPromise = null;

    const current = await currentPromise;
    if (signal.aborted) return;

    if (current.mode === 'browser') {
      await cbs.playBrowser(current.script || sentences[i], signal);
      continue;
    }

    // Start synthesizing the next sentence immediately while playing the current audio.
    if (i + 1 < sentences.length && !signal.aborted) {
      nextPromise = cbs.synthesize(sentences[i + 1], signal);
      nextPromise.catch(() => {});
    }

    await cbs.playBlob(current.blob, signal);
  }
}
