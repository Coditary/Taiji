export const DEFAULT_METER_BARS = 5;

export function formatRecordingTime(seconds: number): string {
  const safe = Number.isFinite(seconds) && seconds > 0 ? Math.floor(seconds) : 0;
  const mins = Math.floor(safe / 60);
  const secs = safe % 60;
  return `${mins}:${String(secs).padStart(2, '0')}`;
}

export function computeAnalyserLevel(
  timeDomainBytes: Uint8Array,
  threshold = 0.02,
): { level: number; speaking: boolean } {
  if (!timeDomainBytes || timeDomainBytes.length === 0) {
    return { level: 0, speaking: false };
  }
  let sumSq = 0;
  for (let i = 0; i < timeDomainBytes.length; i += 1) {
    const centered = (timeDomainBytes[i] - 128) / 128;
    sumSq += centered * centered;
  }
  const rms = Math.sqrt(sumSq / timeDomainBytes.length);
  if (rms <= 0) {
    return { level: 0, speaking: false };
  }
  const speaking = rms >= threshold;
  const scaled = Math.min(1, Math.sqrt(rms / 0.25));
  return { level: scaled, speaking };
}

export function shiftLevelBars(
  prev: number[],
  next: number,
  count = DEFAULT_METER_BARS,
): number[] {
  const clamped = Number.isFinite(next) ? Math.min(1, Math.max(0, next)) : 0;
  const base = prev.slice(-Math.max(0, count - 1));
  while (base.length < Math.max(0, count - 1)) {
    base.unshift(0);
  }
  return [...base, clamped].slice(-count);
}
