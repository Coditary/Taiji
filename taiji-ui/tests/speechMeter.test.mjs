import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  formatRecordingTime,
  computeAnalyserLevel,
  shiftLevelBars,
} from '../src/lib/audioLevel.ts';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const UI_ROOT = path.resolve(__dirname, '..');

function readUi(relPath) {
  return fs.readFileSync(path.join(UI_ROOT, relPath), 'utf8');
}

test('formatRecordingTime renders m:ss elapsed durations', () => {
  assert.equal(formatRecordingTime(0), '0:00');
  assert.equal(formatRecordingTime(-3), '0:00');
  assert.equal(formatRecordingTime(9), '0:09');
  assert.equal(formatRecordingTime(65), '1:05');
  assert.equal(formatRecordingTime(125.9), '2:05');
});

test('computeAnalyserLevel distinguishes silence from speech', () => {
  const silence = new Uint8Array(128).fill(128);
  assert.deepEqual(computeAnalyserLevel(silence), { level: 0, speaking: false });

  const loud = new Uint8Array(128);
  for (let i = 0; i < loud.length; i += 1) {
    loud[i] = i % 2 === 0 ? 128 + 60 : 128 - 60;
  }
  const active = computeAnalyserLevel(loud);
  assert.equal(active.speaking, true);
  assert.ok(active.level > 0.5 && active.level <= 1, `unexpected level=${active.level}`);
});

test('shiftLevelBars keeps a fixed-length rolling window clamped to [0, 1]', () => {
  const next = shiftLevelBars([0.1, 0.2, 0.3, 0.4, 0.5], 1.4, 5);
  assert.deepEqual(next, [0.2, 0.3, 0.4, 0.5, 1]);
  assert.deepEqual(shiftLevelBars([], -0.5, 5), [0, 0, 0, 0, 0]);
});

test('Composer renders live speech timer, level meter, and speaking frame class', () => {
  const composer = readUi('src/components/Composer.tsx');
  assert.match(composer, /composer\.speech-timer/);
  assert.match(composer, /composer\.speech-meter/);
  assert.match(composer, /is-recording/);
  assert.match(composer, /is-speaking/);
  assert.match(composer, /formatRecordingTime/);
});

test('App wires AudioContext + AnalyserNode for live mic feedback and cleans up', () => {
  const app = readUi('src/App.tsx');
  assert.match(app, /AudioContext/);
  assert.match(app, /createAnalyser/);
  assert.match(app, /recordingSeconds/);
  assert.match(app, /recordingLevels/);
  assert.match(app, /recordingSpeaking/);
});

test('Composer supports visual waveform mode and text mode with REC badge and normal toolbar buttons', () => {
  const composer = readUi('src/components/Composer.tsx');
  assert.match(composer, /sttIndicatorMode/);
  assert.match(composer, /composer-rec-badge/);
  assert.match(composer, /REC/);
  assert.match(composer, /composer-waveform-view/);
  assert.doesNotMatch(composer, /\[Esc\] Cancel/);
  assert.doesNotMatch(composer, /composer-rec-action/);
  assert.doesNotMatch(composer, /disabled=\{isVisualRecording\}/);
  assert.match(composer, /data-testid="composer\.speech-mic"/);
  assert.match(composer, /\{transcribing \? '…' : '🎤'\}/);
});

test('SettingsModal and settingsSurfaces expose stt_indicator_mode as personal preference', () => {
  const surfaces = readUi('src/lib/settingsSurfaces.ts');
  const modal = readUi('src/components/SettingsModal.tsx');
  assert.match(surfaces, /stt_indicator_mode:\s*\{\s*ownerSurface:\s*'personal'/);
  assert.match(modal, /stt_indicator_mode/);
  assert.match(modal, /visual/);
  assert.match(modal, /text/);
});
