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

test('auth capability helpers distinguish local admin, remote admin, and chat-only user', async () => {
  const {
    isAdminAuth,
    isChatOnlyAuth,
    canSignOut,
    validateNewUserInput,
  } = await loadTsModule('src/lib/auth.ts');

  const localAdmin = { authenticated: true, role: 'admin', local: true, auth_method: 'local', username: 'local-admin', lan: true, has_users: true };
  const remoteAdmin = { authenticated: true, role: 'admin', local: false, auth_method: 'user', username: 'leo', lan: true, has_users: true };
  const chatUser = { authenticated: true, role: 'user', local: false, auth_method: 'user', username: 'alice', lan: true, has_users: true };
  const anon = { authenticated: false, local: false, lan: true, has_users: true };

  assert.equal(isAdminAuth(localAdmin), true);
  assert.equal(isChatOnlyAuth(localAdmin), false);
  assert.equal(canSignOut(localAdmin), false);

  assert.equal(isAdminAuth(remoteAdmin), true);
  assert.equal(isChatOnlyAuth(remoteAdmin), false);
  assert.equal(canSignOut(remoteAdmin), true);

  assert.equal(isAdminAuth(chatUser), false);
  assert.equal(isChatOnlyAuth(chatUser), true);
  assert.equal(canSignOut(chatUser), true);

  assert.equal(isAdminAuth(anon), false);
  assert.equal(isChatOnlyAuth(anon), false);
  assert.equal(canSignOut(anon), false);

  assert.notEqual(validateNewUserInput('a', 'secret'), null);
  assert.notEqual(validateNewUserInput('alice', '123'), null);
  assert.equal(validateNewUserInput('alice', 'secret'), null);
});

test('Sidebar hides folders and projects for chat-only users while exposing personal Settings', async () => {
  const { Sidebar } = await loadTsModule('src/components/Sidebar.tsx');
  const html = renderToStaticMarkup(
    React.createElement(Sidebar, {
      sidebar: {
        current_project: 'user:chats',
        current_session: 's1',
        folders: [],
        projects: [
          {
            root: 'user:chats',
            name: 'Chats',
            sessions: [{ id: 's1', name: 'Private Chat', created_at: new Date().toISOString(), messages: 2 }],
          },
        ],
      },
      auth: { authenticated: true, role: 'user', local: false, auth_method: 'user', username: 'alice', lan: true, has_users: true },
      activeProject: 'user:chats',
      activeSession: 's1',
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

  assert.match(html, /CHATS/);
  assert.match(html, /Private Chat/);
  assert.match(html, /session\.sidebar\.new-chat/);
  assert.match(html, /session\.sidebar\.logout/);
  assert.match(html, /session\.sidebar\.settings/);
  assert.doesNotMatch(html, /FOLDERS/);
  assert.doesNotMatch(html, /PROJECTS/);
  assert.doesNotMatch(html, /session\.sidebar\.add-folder/);
});

test('Sidebar shows CHATS above FOLDERS and PROJECTS for admin accounts', async () => {
  const { Sidebar } = await loadTsModule('src/components/Sidebar.tsx');
  const now = new Date().toISOString();
  const html = renderToStaticMarkup(
    React.createElement(Sidebar, {
      sidebar: {
        current_project: '/repo/taiji',
        current_session: 'p1',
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
        chats: [
          { id: 'c1', name: 'Quick Note', created_at: now, messages: 2 },
        ],
      },
      workspaceProjects: [
        { id: 'wp1', owner_id: 'admin', name: 'Legacy', folders: ['/repo/legacy'], created_at: now, updated_at: now },
      ],
      auth: { authenticated: true, role: 'admin', local: false, auth_method: 'user', username: 'leo', lan: true, has_users: true },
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
      onCreateProject: async () => {},
      onLogout: () => {},
    }),
  );

  const chatsPos = html.indexOf('CHATS');
  const foldersPos = html.indexOf('FOLDERS');
  const projectsPos = html.indexOf('PROJECTS');
  assert.ok(chatsPos >= 0 && foldersPos > chatsPos && projectsPos > foldersPos, 'expected CHATS < FOLDERS < PROJECTS');
  assert.match(html, /Quick Note/);
  assert.match(html, /session\.sidebar\.new-chat/);
  assert.match(html, /session\.sidebar\.add-folder/);
  assert.doesNotMatch(html, /MY PROJECTS/);
  assert.doesNotMatch(html, /session\.sidebar\.standalone-projects/);
  assert.doesNotMatch(html, /session\.sidebar\.projects\.add/);
});

test('LoginScreen renders username/password form by default even before users exist', async () => {
  const { LoginScreen } = await loadTsModule('src/components/LoginScreen.tsx');
  const html = renderToStaticMarkup(
    React.createElement(LoginScreen, {
      lan: true,
      hasUsers: false,
      signupEnabled: true,
      onLogin: async () => {},
      onRegister: async () => {},
      onPair: async () => {},
    }),
  );

  assert.match(html, /auth\.login-screen/);
  assert.match(html, /Username/i);
  assert.match(html, /Password/i);
  assert.match(html, /name="username"/);
  assert.match(html, /name="password"/);
  assert.match(html, /Request account/i);

  const disabledHtml = renderToStaticMarkup(
    React.createElement(LoginScreen, {
      lan: true,
      hasUsers: true,
      signupEnabled: false,
      onLogin: async () => {},
      onRegister: async () => {},
      onPair: async () => {},
    }),
  );
  assert.doesNotMatch(disabledHtml, /Request account/i);
});
