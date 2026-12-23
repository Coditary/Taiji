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
  assert.match(html, /sb-folder-icon/);
  assert.match(html, /sb-project-icon/);
  assert.match(html, /sb-hover-plus/);
  assert.doesNotMatch(html, /sb-chevron|▸|▾/);
});
