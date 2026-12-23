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

test('API client exposes standalone per-user project CRUD and folder endpoints', () => {
  const api = readUi('src/lib/api.ts');
  for (const method of [
    'listProjects',
    'createProject',
    'updateProject',
    'deleteProject',
    'addProjectFolder',
    'removeProjectFolder',
  ]) {
    assert.match(api, new RegExp(`\\b${method}\\b`), `api.ts must define ${method}`);
  }
  assert.match(api, /\/api\/v1\/projects/);
});

test('Sidebar renders standalone projects with create and multi-folder controls', () => {
  const sidebar = readUi('src/components/Sidebar.tsx');
  assert.match(sidebar, /session\.sidebar\.projects\.create|onCreateProject/);
  assert.match(sidebar, /onAddProjectFolder|Add folder/);
  assert.match(sidebar, /onRemoveProjectFolder/);
  assert.match(sidebar, /onDeleteProject/);
});
