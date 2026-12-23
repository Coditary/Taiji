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

test('Sidebar renders Search button directly below New Chat', async () => {
  const { Sidebar } = await loadTsModule('src/components/Sidebar.tsx');
  const html = renderToStaticMarkup(
    React.createElement(Sidebar, {
      sidebar: { current_project: '', current_session: '', folders: [], projects: [], chats: [] },
      auth: { authenticated: true, role: 'admin', local: true, auth_method: 'local', username: 'local-admin', lan: false, has_users: false },
      activeProject: '',
      activeSession: '',
      connection: 'connected',
      providerLabel: 'dummy',
      open: true,
      onClose: () => {},
      onSelectSession: () => {},
      onNewSession: () => {},
      onDeleteSession: () => {},
      onOpenWorkspace: async () => {},
      onOpenSettings: () => {},
      onOpenSearch: () => {},
    }),
  );

  const newPos = html.indexOf('session.sidebar.primary-new-chat');
  const searchPos = html.indexOf('session.sidebar.search');
  assert.ok(newPos >= 0 && searchPos > newPos, 'expected Search button below New Chat');
  assert.match(html, />Search</);
  assert.match(html, /Ctrl\+F/);
});

test('SearchModal renders input, filter chips, domain badges, and highlighted snippet', async () => {
  const { SearchModal } = await loadTsModule('src/components/SearchModal.tsx');
  const html = renderToStaticMarkup(
    React.createElement(SearchModal, {
      activeSession: 'c-1',
      initialQuery: 'docker',
      initialHits: [
        {
          project_root: 'user:chats',
          group_name: 'CHATS',
          domain: 'chats',
          session_id: 'c-1',
          session_name: 'Docker Setup',
          model: 'gemma4_26b',
          role: 'assistant',
          snippet: 'Restart nginx inside docker compose.',
          match_kind: 'content',
          updated_at: new Date().toISOString(),
          score: 2100,
        },
        {
          project_root: '/home/demo/proj',
          group_name: 'Taiji',
          domain: 'projects',
          session_id: 'p-1',
          session_name: 'Notes',
          match_kind: 'group',
          updated_at: new Date().toISOString(),
          score: 500,
        },
      ],
      onSelect: () => {},
      onClose: () => {},
    }),
  );

  assert.match(html, /data-testid="search\.modal"/);
  assert.match(html, /data-testid="search\.modal\.input"/);
  assert.match(html, /data-testid="search\.modal\.results"/);
  assert.match(html, /f:folder/);
  assert.match(html, /p:project/);
  assert.match(html, /is:active/);
  assert.match(html, /t:today/);
  assert.match(html, /\[CHATS\]/);
  assert.match(html, /\[Project: Taiji\]/);
  assert.match(html, /<mark class="search-hl">Docker<\/mark>/);
  assert.match(html, /<mark class="search-hl">docker<\/mark>/);
});

test('ChatFeed displays per-turn recorded model and thinking level instead of current live model', async () => {
  const { ChatFeed } = await loadTsModule('src/components/ChatFeed.tsx');
  const html = renderToStaticMarkup(
    React.createElement(ChatFeed, {
      turns: [
        {
          user: 'Hi',
          assistant: 'Hello from Gemma',
          metrics: {
            total_duration_ms: 900,
            provider: 'llama-local',
            model: 'gemma4_26b-128k',
            thinking_level: 'high',
          },
        },
      ],
      inFlight: null,
      running: false,
      workDir: '/repo',
      modelLabel: 'different-current-model',
      onQuickAction: () => {},
    }),
  );

  assert.match(html, /gemma4_26b-128k · high/);
  assert.doesNotMatch(html, /different-current-model/);
});

test('ChatFeed does not leak current live model onto legacy finished turns without recorded model', async () => {
  const { ChatFeed } = await loadTsModule('src/components/ChatFeed.tsx');
  const html = renderToStaticMarkup(
    React.createElement(ChatFeed, {
      turns: [
        {
          user: 'Old question',
          assistant: 'Old answer',
          metrics: { total_duration_ms: 900 },
        },
      ],
      inFlight: null,
      running: false,
      workDir: '/repo',
      modelLabel: 'newly-selected-model',
      onQuickAction: () => {},
    }),
  );

  assert.doesNotMatch(html, /newly-selected-model/);
});
