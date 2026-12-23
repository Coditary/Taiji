import assert from 'node:assert/strict';
import test from 'node:test';

import { mergeTranscript, createLiveTranscriptionController } from '../src/lib/liveStt.ts';

test('mergeTranscript joins base draft and partial text cleanly', () => {
  assert.equal(mergeTranscript('', 'Hallo Welt'), 'Hallo Welt');
  assert.equal(mergeTranscript('Kontext:', 'Hallo Welt'), 'Kontext: Hallo Welt');
  assert.equal(mergeTranscript('Kontext: ', 'Hallo Welt'), 'Kontext: Hallo Welt');
  assert.equal(mergeTranscript('Kontext:', '   '), 'Kontext:');
});

test('live controller skips overlapping requests and ignores stale partials after stop', async () => {
  let resolveFirst;
  let callCount = 0;
  const updates = [];
  const ctl = createLiveTranscriptionController({
    baseText: 'Start',
    transcribe: () => {
      callCount += 1;
      if (callCount === 1) {
        return new Promise((r) => { resolveFirst = r; });
      }
      return Promise.resolve('Hallo Welt fertig');
    },
    onText: (t) => updates.push(t),
  });

  // First partial starts; second call while in-flight is skipped.
  const p1 = ctl.pushPartial(new Blob(['a']));
  const p2 = ctl.pushPartial(new Blob(['ab']));
  assert.equal(callCount, 1);

  // Final stop supersedes stale partial response.
  const pf = ctl.finish(new Blob(['abc']));
  resolveFirst('stale');
  await Promise.all([p1, p2, pf]);

  assert.equal(updates.at(-1), 'Start Hallo Welt fertig');
  assert.ok(!updates.includes('Start stale'));
});
