import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { toSpokenScript } from '../src/lib/speechScript.ts';
import { runTTSStreamQueue, splitSpokenSentences } from '../src/lib/ttsStream.ts';

test('splitSpokenSentences preserves German abbreviations and merges short fragments', () => {
  const got = splitSpokenSentences('OK. Das ist z. B. ein Test! Und noch ein Satz.');
  assert.deepEqual(got, ['OK. Das ist z. B. ein Test!', 'Und noch ein Satz.']);
});

test('runTTSStreamQueue prefetches next sentence while playing current and respects abort', async () => {
  const events = [];
  const controller = new AbortController();
  let resolvePlay1;
  const play1Done = new Promise((r) => {
    resolvePlay1 = r;
  });

  const q = runTTSStreamQueue(['Satz eins.', 'Satz zwei.', 'Satz drei.'], controller.signal, {
    synthesize: async (sentence) => {
      events.push(`synth:${sentence}`);
      if (sentence === 'Satz zwei.') resolvePlay1();
      return { mode: 'audio', blob: new Blob([sentence]) };
    },
    playBlob: async (blob) => {
      const label = await blob.text();
      events.push(`play:${label}`);
      if (label === 'Satz eins.') await play1Done;
      if (label === 'Satz zwei.') controller.abort();
    },
    playBrowser: async () => {},
  });

  await q;
  assert.deepEqual(events, [
    'synth:Satz eins.',
    'synth:Satz zwei.',
    'play:Satz eins.',
    'synth:Satz drei.',
    'play:Satz zwei.',
  ]);
});

test('toSpokenScript strips markdown, code blocks, URLs, and table pipes', () => {
  const md = `# Titel\n\nHier ist **wichtiger** Text mit [Docs](https://example.com/long/path) und \`my_var\`.\n\n- Erster Punkt\n\n\`\`\`python\nprint("hidden")\n\`\`\`\n\n| A | B |\n| --- | --- |\n| 1 | 2 |`;
  const got = toSpokenScript(md, 'de');
  for (const banned of ['#', '**', '`', 'https://', 'print(', '---', '|']) {
    assert.equal(got.includes(banned), false, `should not contain ${banned}: ${got}`);
  }
  assert.match(got, /Titel\./);
  assert.match(got, /wichtiger Text/);
  assert.match(got, /Docs/);
  assert.match(got, /my_var/);
  assert.match(got, /Erster Punkt\./);
  assert.match(got, /Codeblock in Python\./);
  assert.match(got, /A, B\./);
  assert.match(got, /1, 2\./);
});

test('TurnMetricsRow renders speaker button with canonical test id', () => {
  const src = fs.readFileSync(path.resolve('src/components/TurnMetricsRow.tsx'), 'utf8');
  assert.match(src, /data-testid="turn\.action\.speak"/);
  assert.match(src, /onSpeak/);
  assert.match(src, /isSpeaking/);
});

test('AdminConsoleModal exposes TTS backend, driver, model options, and status', () => {
  const src = fs.readFileSync(path.resolve('src/components/AdminConsoleModal.tsx'), 'utf8');
  assert.match(src, /Host Text-to-Speech/);
  assert.match(src, /tts_backend/);
  assert.match(src, /tts_driver_options/);
  assert.match(src, /tts_model_options/);
});
