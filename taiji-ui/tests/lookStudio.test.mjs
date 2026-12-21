import assert from 'node:assert/strict';
import fs from 'node:fs';
import test from 'node:test';

const zonesSrc = fs.readFileSync(new URL('../src/lib/lookPreviewZones.ts', import.meta.url), 'utf8');
const previewSrc = fs.readFileSync(new URL('../src/components/LookPreviewPane.tsx', import.meta.url), 'utf8');
const modalSrc = fs.readFileSync(new URL('../src/components/SettingsModal.tsx', import.meta.url), 'utf8');

test('lookPreviewZones declares all canonical preview zones and auto-expand helper', () => {
  for (const zone of [
    'global.chrome',
    'chat.user_message',
    'chat.tool_activity',
    'chat.file_diff',
    'chat.assistant_message',
    'chat.turn_metrics',
    'chat.turn_actions',
    'chat.prompt',
  ]) {
    assert.ok(zonesSrc.includes(`'${zone}'`), `missing zone ${zone}`);
  }
  assert.ok(zonesSrc.includes('export function settingAutoExpandsTools'));
  assert.ok(zonesSrc.includes("key === 'file_diff_layout'"));
});

test('LookPreviewPane reuses real production chat components with data-preview-zone', () => {
  assert.ok(previewSrc.includes('<UserMessage'));
  assert.ok(previewSrc.includes('<ActivityTrace'));
  assert.ok(previewSrc.includes('<AssistantMessage'));
  assert.ok(previewSrc.includes('<TurnMetricsRow'));
  assert.ok(previewSrc.includes('<Composer'));
  assert.ok(previewSrc.includes('data-testid="settings.look.preview"'));
  assert.ok(previewSrc.includes('data-preview-zone'));
});

test('SettingsModal expands into Look Studio with filter pill and narrow preview toggle', () => {
  assert.ok(modalSrc.includes('LookPreviewPane'));
  assert.ok(modalSrc.includes('is-look-studio'));
  assert.ok(modalSrc.includes('settings.look.filter-pill'));
  assert.ok(modalSrc.includes('settings.look.preview-toggle'));
});

test('ActivityTrace renders distinct side-by-side diff grid and LookPreviewPane includes context lines', () => {
  const traceSrc = fs.readFileSync(new URL('../src/components/ActivityTrace.tsx', import.meta.url), 'utf8');
  const cssSrc = fs.readFileSync(new URL('../src/index.css', import.meta.url), 'utf8');
  assert.ok(traceSrc.includes('diff-split-grid'));
  assert.ok(traceSrc.includes('diff-split-cell'));
  assert.ok(cssSrc.includes('.diff-split-grid'));
  assert.ok(previewSrc.includes('check_auth'));
  assert.ok(previewSrc.includes('Ok(claims)'));
});

test('ActivityTrace supports defaultExpandAll and LookPreviewPane uses it for tool expand settings', () => {
  const traceSrc = fs.readFileSync(new URL('../src/components/ActivityTrace.tsx', import.meta.url), 'utf8');
  assert.ok(traceSrc.includes('defaultExpandAll'));
  assert.ok(previewSrc.includes('defaultExpandAll={autoExpand}'));
});

test('ActivityTrace formats tool result JSON when tool_expand_result_format is json', () => {
  const traceSrc = fs.readFileSync(new URL('../src/components/ActivityTrace.tsx', import.meta.url), 'utf8');
  assert.ok(traceSrc.includes('tool_expand_result_format'));
  assert.ok(previewSrc.includes('"ok":true'));
  assert.ok(!previewSrc.toLowerCase().includes('leonard'));
});

test('LookPreviewPane previews presentation mode with both user and rich assistant markdown', () => {
  assert.ok(previewSrc.includes("focusedSettingKey === 'presentation'"));
  assert.ok(previewSrc.includes('tok.valid()'));
});
