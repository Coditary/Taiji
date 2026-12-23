export function mergeTranscript(baseText: string, transcript: string): string {
  const cleaned = transcript.trim();
  if (!cleaned) return baseText;
  if (!baseText) return cleaned;
  const needsSpace = !/\s$/.test(baseText);
  return `${baseText}${needsSpace ? ' ' : ''}${cleaned}`;
}

export interface LiveTranscriptionControllerOptions {
  baseText: string;
  transcribe: (audio: Blob) => Promise<string>;
  onText: (merged: string) => void;
  onError?: (err: unknown) => void;
}

export interface LiveTranscriptionController {
  pushPartial: (audio: Blob) => Promise<void>;
  finish: (audio: Blob) => Promise<void>;
}

/**
 * Coordinates live cumulative STT uploads while recording so only one partial
 * request runs at a time and late partial responses cannot overwrite the final
 * stop transcript.
 */
export function createLiveTranscriptionController(
  opts: LiveTranscriptionControllerOptions,
): LiveTranscriptionController {
  let stopped = false;
  let inFlight = false;
  let epoch = 0;

  return {
    async pushPartial(audio: Blob): Promise<void> {
      if (stopped || inFlight || audio.size === 0) return;
      inFlight = true;
      const myEpoch = epoch;
      try {
        const text = await opts.transcribe(audio);
        if (!stopped && myEpoch === epoch) {
          const trimmed = text.trim();
          if (trimmed) {
            opts.onText(mergeTranscript(opts.baseText, trimmed));
          }
        }
      } catch {
        // Ignore transient partial errors; final stop request reports real failures.
      } finally {
        if (myEpoch === epoch) {
          inFlight = false;
        }
      }
    },

    async finish(audio: Blob): Promise<void> {
      stopped = true;
      epoch += 1;
      inFlight = false;
      if (audio.size === 0) return;
      try {
        const text = await opts.transcribe(audio);
        const trimmed = text.trim();
        if (trimmed) {
          opts.onText(mergeTranscript(opts.baseText, trimmed));
        }
      } catch (err) {
        opts.onError?.(err);
      }
    },
  };
}
