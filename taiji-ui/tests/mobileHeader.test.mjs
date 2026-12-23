import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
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

test('ChatHeader renders consistent 1.5px stroke SVGs, context percentage, and drawer active states', async () => {
  const { ChatHeader } = await loadTsModule('src/components/ChatHeader.tsx');
  const html = renderToStaticMarkup(
    React.createElement(ChatHeader, {
      chatOnly: true,
      projectLabel: 'Taiji',
      sessionLabel: 'Neue Session',
      hasActiveSession: true,
      drawerOpen: false,
      contextDrawerOpen: true,
      contextUsedPct: 4.2,
      providerLabel: 'llama',
      showQrButton: false,
      canCreateSession: true,
      onOpenDrawer: () => {},
      onToggleContextDrawer: () => {},
      onToggleModelPicker: () => {},
      onNewSession: () => {},
      onScanQr: () => {},
    }),
  );

  assert.match(html, /data-testid="chat\.session-header"/);
  assert.match(html, /Neue Session/);
  assert.match(html, /Chats/);
  assert.match(html, /4%/);
  assert.match(html, /ctx-toggle-btn is-open/);
  assert.match(html, /aria-pressed="true"/);
  assert.match(html, /stroke-width="1\.5"/);
  assert.match(html, /width="18"/);
  assert.match(html, /height="18"/);
});

test('index.css defines mobile header specs, tabular numerals, hidden footer, and chat-scroll top padding', () => {
  const css = fs.readFileSync(path.join(uiRoot, 'src/index.css'), 'utf8');

  assert.match(css, /48px/);
  assert.match(css, /border-bottom:\s*1px solid #2b2d30/);
  assert.match(css, /border-radius:\s*9999px/);
  assert.match(css, /font-variant-numeric:\s*tabular-nums/);
  assert.match(css, /color:\s*#d995b0/);
  assert.match(css, /padding-top:\s*12px/);
  assert.match(css, /\.status-footer\s*\{\s*display:\s*none;/);
});
