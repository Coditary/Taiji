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

test('4-surface architecture files exist and split SettingsModal', () => {
  const inspectorPath = path.join(UI_ROOT, 'src/components/ChatInspectorDrawer.tsx');
  const adminPath = path.join(UI_ROOT, 'src/components/AdminConsoleModal.tsx');
  const surfacesPath = path.join(UI_ROOT, 'src/lib/settingsSurfaces.ts');
  assert.ok(fs.existsSync(surfacesPath), 'settingsSurfaces.ts should exist');
  assert.ok(fs.existsSync(inspectorPath), 'ChatInspectorDrawer.tsx should exist');
  assert.ok(fs.existsSync(adminPath), 'AdminConsoleModal.tsx should exist');

  const inspector = fs.readFileSync(inspectorPath, 'utf8');
  assert.match(inspector, /settings\.surface\.chat/, 'ChatInspectorDrawer must expose settings.surface.chat testid');
  assert.match(inspector, /Inherited/, 'ChatInspectorDrawer must show Inherited state');
  assert.match(inspector, /↺/, 'ChatInspectorDrawer must include Reset (↺) control');

  const admin = fs.readFileSync(adminPath, 'utf8');
  assert.match(admin, /settings\.surface\.admin/, 'AdminConsoleModal must expose settings.surface.admin testid');
  assert.match(admin, /UsersSettingsTab/, 'AdminConsoleModal must host UsersSettingsTab');
});

test('Sidebar separates Personal Preferences, Project gear, and Admin Console', () => {
  const sidebar = readUi('src/components/Sidebar.tsx');
  assert.match(sidebar, /⚙ Preferences/);
  assert.match(sidebar, /session\.sidebar\.settings/);
  assert.match(sidebar, /onOpenProjectSettings|session\.sidebar\.project\..*\.settings/);
  assert.match(sidebar, /onOpenAdminConsole|session\.sidebar\.admin/);
});

test('ChatHeader exposes Chat Inspector drawer toggle', () => {
  const header = readUi('src/components/ChatHeader.tsx');
  assert.match(header, /chat\.header\.inspector|onToggleInspector/);
});

test('Personal ergonomics keys are never overridable on project or chat', () => {
  const surfaces = readUi('src/lib/settingsSurfaces.ts');
  for (const key of [
    'ui_locale',
    'reduce_motion',
    'keybinding_style',
    'vim_escape_sequence',
    'leader_key',
    'message_time_clock',
    'code_block_wrap',
    'stt_enabled',
  ]) {
    const re = new RegExp(`${key}:\\s*\\{\\s*ownerSurface:\\s*'personal',\\s*overrideSurfaces:\\s*\\[\\]\\s*\\}`);
    assert.match(surfaces, re, `${key} must be personal-only with no overrideSurfaces`);
  }
});
