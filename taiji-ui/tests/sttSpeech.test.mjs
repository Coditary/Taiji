import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const UI_ROOT = path.resolve(__dirname, '..');

function readUi(relPath) {
  return fs.readFileSync(path.join(UI_ROOT, relPath), 'utf8');
}

test('settings surfaces keep host STT backend fields admin-only', () => {
  const surfaces = readUi('src/lib/settingsSurfaces.ts');
  for (const key of ['stt_backend', 'stt_base_url', 'stt_api_key_env', 'stt_command']) {
    const re = new RegExp(`${key}:\\s*\\{\\s*ownerSurface:\\s*'admin',\\s*overrideSurfaces:\\s*\\[\\]\\s*\\}`);
    assert.match(surfaces, re, `${key} must be admin-only`);
  }
});

test('settings draft and protocol include manual STT backend fields', () => {
  const draft = readUi('src/lib/settingsDraft.ts');
  const protocol = readUi('src/types/protocol.ts');
  for (const key of ['stt_backend', 'stt_base_url', 'stt_api_key_env', 'stt_command']) {
    assert.match(draft, new RegExp(key), `settingsDraft missing ${key}`);
    assert.match(protocol, new RegExp(key), `protocol missing ${key}`);
  }
  assert.match(protocol, /stt_active_backend/, 'protocol missing stt_active_backend');
});

test('SettingsModal keeps client STT controls and leaves host backends to Admin Console', () => {
  const modal = readUi('src/components/SettingsModal.tsx');
  const api = readUi('src/lib/api.ts');
  assert.match(modal, /stt_enabled/);
  assert.match(modal, /stt_language/);
  assert.match(modal, /stt_trim_silence/);
  assert.doesNotMatch(modal, /stt_backend/);
  assert.doesNotMatch(modal, /stt_base_url/);
  assert.doesNotMatch(modal, /stt_api_key_env/);
  assert.doesNotMatch(modal, /stt_command/);
  assert.match(api, /\/api\/v1\/stt\/status/);
});

test('AdminConsoleModal edits host STT backend connection fields', () => {
  const admin = readUi('src/components/AdminConsoleModal.tsx');
  assert.match(admin, /stt_backend/);
  assert.match(admin, /stt_base_url/);
  assert.match(admin, /stt_command/);
  assert.match(admin, /Test connection|\/api\/v1\/stt\/status/);
});

test('AdminConsoleModal shows STT connection fields only for the selected backend', () => {
  const admin = readUi('src/components/AdminConsoleModal.tsx');
  assert.match(
    admin,
    /isAutoOrWuji\s*=\s*backend === 'auto' \|\| backend === 'wuji'/,
    'driver field must be limited to auto/wuji',
  );
  assert.match(
    admin,
    /autoNeedsManual\s*=\s*backend === 'auto' && settings\?\.stt_active_backend !== 'wuji'/,
    'manual fallback fields should hide when auto resolves to wuji',
  );
  assert.match(
    admin,
    /backend === 'openai_compat' \|\| autoNeedsManual/,
    'base URL and API key env must be limited to openai_compat or non-wuji auto',
  );
  assert.match(
    admin,
    /backend === 'command' \|\| autoNeedsManual/,
    'command field must be limited to command or non-wuji auto',
  );
  assert.match(
    admin,
    /backend !== 'browser'/,
    'model and capture device must be hidden for browser backend',
  );
});

test('composer mic records audio and uploads to Taiji STT backend', () => {
  const app = readUi('src/App.tsx');
  const api = readUi('src/lib/api.ts');
  assert.match(app, /MediaRecorder/);
  assert.match(app, /transcribeSTT|\/api\/v1\/stt\/transcribe/);
  assert.match(api, /\/api\/v1\/stt\/transcribe/);
  assert.match(app, /SpeechRecognition/);
  assert.match(app, /stt_active_backend|sttActiveBackend|backend === 'browser'/);
});

test('composer mic reports getUserMedia errors instead of silent browser fallback', () => {
  const app = readUi('src/App.tsx');
  assert.match(app, /getUserMedia[\s\S]*\.catch\(\(err\)/);
  assert.doesNotMatch(app, /\.catch\(\(\) => \{\s*startBrowserSpeech\(\);/);
  assert.match(app, /setError\(/);
});

test('composer mic shows a transcribing state while upload is in flight', () => {
  const app = readUi('src/App.tsx');
  const composer = readUi('src/components/Composer.tsx');
  assert.match(app, /transcribing/);
  assert.match(composer, /transcribing/);
  assert.match(composer, /Transcribing|disabled=\{transcribing\}/);
});

test('transcribeSTT notifies native auth expiry on 401', () => {
  const api = readUi('src/lib/api.ts');
  const fn = api.slice(api.indexOf('transcribeSTT'));
  assert.match(fn, /status === 401/);
  assert.match(fn, /notifyNativeAuthExpired/);
});

test('Admin Console save refreshes active STT backend without requiring stt_enabled', () => {
  const admin = readUi('src/components/AdminConsoleModal.tsx');
  const app = readUi('src/App.tsx');
  assert.match(admin, /stt_driver/);
  assert.match(admin, /stt_model/);
  assert.doesNotMatch(admin, /stt_enabled/);
  const adminBlock = app.slice(app.indexOf('<AdminConsoleModal'));
  assert.match(adminBlock, /refreshAppearance/);
});

test('Personal audio tab points host STT settings to Admin Console', () => {
  const modal = readUi('src/components/SettingsModal.tsx');
  assert.match(modal, /Admin Console/);
  assert.match(modal, /stt_active_backend|Active STT backend/);
});

test('AdminConsoleModal offers a selectable STT model list when stt_model_options are provided', () => {
  const admin = readUi('src/components/AdminConsoleModal.tsx');
  const protocol = readUi('src/types/protocol.ts');
  assert.match(protocol, /stt_model_options/);
  assert.match(admin, /stt_model_options/);
  assert.match(admin, /<select[\s\S]*draft\.stt_model/);
});
