import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const uiRoot = path.resolve(__dirname, '..');
const uiRequire = createRequire(path.join(uiRoot, 'package.json'));
const viteEntry = uiRequire.resolve('vite');
const viteRequire = createRequire(viteEntry);
const esbuild = viteRequire('esbuild');
const React = uiRequire('react');
const { renderToStaticMarkup } = uiRequire('react-dom/server');

async function loadTsModule(relPath) {
  const result = await esbuild.build({
    entryPoints: [path.join(uiRoot, relPath)],
    bundle: true,
    format: 'cjs',
    platform: 'node',
    jsx: 'automatic',
    external: ['react', 'react-dom', 'react/jsx-runtime'],
    write: false,
  });
  const code = result.outputFiles[0].text;
  const mod = { exports: {} };
  const fn = new Function('require', 'module', 'exports', code);
  fn(uiRequire, mod, mod.exports);
  return mod.exports;
}

test('Sidebar respects section_order and marks sections, groups, and sessions draggable', async () => {
  const { Sidebar } = await loadTsModule('src/components/Sidebar.tsx');
  const now = new Date().toISOString();
  const html = renderToStaticMarkup(
    React.createElement(Sidebar, {
      sidebar: {
        current_project: '/repo/taiji',
        current_session: 'p1',
        section_order: ['projects', 'chats', 'folders'],
        folders: [
          {
            root: '/repo/taiji',
            name: 'Taiji',
            sessions: [{ id: 'p1', name: 'Folder Chat', created_at: now, messages: 1 }],
          },
        ],
        projects: [
          {
            root: '/repo/other',
            name: 'Other',
            sessions: [{ id: 'p2', name: 'Project Chat', created_at: now, messages: 1 }],
          },
        ],
        chats: [{ id: 'c1', name: 'Quick Note', created_at: now, messages: 2 }],
      },
      auth: { authenticated: true, role: 'admin', local: false, auth_method: 'user', username: 'leo', lan: true, has_users: true },
      activeProject: '/repo/taiji',
      activeSession: 'p1',
      connection: 'connected',
      providerLabel: 'dummy',
      open: true,
      onClose: () => {},
      onSelectSession: () => {},
      onNewSession: () => {},
      onDeleteSession: () => {},
      onOpenWorkspace: async () => {},
      onOpenSettings: () => {},
      onLogout: () => {},
    }),
  );

  const projectsPos = html.indexOf('PROJECTS');
  const chatsPos = html.indexOf('CHATS');
  const foldersPos = html.indexOf('FOLDERS');
  assert.ok(projectsPos >= 0 && chatsPos > projectsPos && foldersPos > chatsPos, 'expected PROJECTS < CHATS < FOLDERS');
  assert.match(html, /draggable="true"/);
  assert.match(html, /session\.sidebar\.primary-new-chat/);
  assert.match(html, /sb-folder-icon/);
  assert.match(html, /sb-project-icon/);
  assert.match(html, /sb-hover-plus/);
  assert.match(html, /sb-hover-chevron/);
  assert.doesNotMatch(html, /class="sb-chevron"/);
});

test('Sidebar prefers updated_at over created_at for relative session age', async () => {
  const { Sidebar } = await loadTsModule('src/components/Sidebar.tsx');
  const oldIso = new Date(Date.now() - 30 * 86400 * 1000).toISOString();
  const nowIso = new Date().toISOString();
  const html = renderToStaticMarkup(
    React.createElement(Sidebar, {
      sidebar: {
        current_project: 'user:chats',
        current_session: 'c1',
        folders: [],
        projects: [],
        chats: [{ id: 'c1', name: 'Revived Chat', created_at: oldIso, updated_at: nowIso, messages: 4 }],
      },
      auth: { authenticated: true, role: 'admin', local: true, auth_method: 'local', username: 'local-admin', lan: false, has_users: false },
      activeProject: 'user:chats',
      activeSession: 'c1',
      connection: 'connected',
      providerLabel: 'dummy',
      open: true,
      onClose: () => {},
      onSelectSession: () => {},
      onNewSession: () => {},
      onDeleteSession: () => {},
      onOpenWorkspace: async () => {},
      onOpenSettings: () => {},
    }),
  );

  assert.match(html, /Revived Chat/);
  assert.match(html, />now</);
  assert.doesNotMatch(html, />30d</);
});

test('Sidebar renders collapsible section toggles without leading chevron', async () => {
  const { Sidebar } = await loadTsModule('src/components/Sidebar.tsx');
  const now = new Date().toISOString();
  const html = renderToStaticMarkup(
    React.createElement(Sidebar, {
      sidebar: {
        current_project: 'user:chats',
        current_session: 'c1',
        folders: [{ root: '/repo/a', name: 'Alpha', sessions: [] }],
        projects: [{ root: '/repo/b', name: 'Beta', sessions: [] }],
        chats: [{ id: 'c1', name: 'Quick Note', created_at: now, messages: 1 }],
      },
      auth: { authenticated: true, role: 'admin', local: true, auth_method: 'local', username: 'local-admin', lan: false, has_users: false },
      activeProject: 'user:chats',
      activeSession: 'c1',
      connection: 'connected',
      providerLabel: 'dummy',
      open: true,
      onClose: () => {},
      onSelectSession: () => {},
      onNewSession: () => {},
      onDeleteSession: () => {},
      onOpenWorkspace: async () => {},
      onOpenSettings: () => {},
    }),
  );

  const toggleMatches = html.match(/class="sb-section-toggle"/g) ?? [];
  assert.equal(toggleMatches.length, 3, 'expected 3 collapsible section toggle buttons');
  const expandedMatches = html.match(/aria-expanded="true"/g) ?? [];
  assert.equal(expandedMatches.length, 3, 'expected 3 expanded section toggles by default');
  assert.doesNotMatch(html, /sb-section-chevron/);
});

test('index.css omits leading rule before section titles', async () => {
  const fs = await import('node:fs');
  const css = fs.readFileSync(path.join(uiRoot, 'src/index.css'), 'utf8');
  assert.doesNotMatch(css, /\.sb-section-title::before\s*\{/);
  assert.match(css, /\.sb-section-title::after\s*\{/);
});
