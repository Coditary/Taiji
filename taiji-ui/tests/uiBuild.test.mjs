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

test('shouldReloadForUIBuild detects changed non-empty server UI builds', async () => {
  const { shouldReloadForUIBuild } = await loadTsModule('src/lib/uiBuild.ts');

  assert.equal(shouldReloadForUIBuild('abc123def456', '999888777666'), true);
  assert.equal(shouldReloadForUIBuild('abc123def456', 'abc123def456'), false);
  assert.equal(shouldReloadForUIBuild('', '999888777666'), false);
  assert.equal(shouldReloadForUIBuild('abc123def456', ''), false);
  assert.equal(shouldReloadForUIBuild('abc123def456', undefined), false);
});

test('buildCacheBustedReloadUrl and stripUiCacheBustParam round-trip cleanly', async () => {
  const { buildCacheBustedReloadUrl, stripUiCacheBustParam } = await loadTsModule('src/lib/uiBuild.ts');

  const busted = buildCacheBustedReloadUrl('http://192.168.1.10:7331/?web=1#chat', 'deadbeef1234');
  assert.equal(busted, 'http://192.168.1.10:7331/?web=1&_ui=deadbeef1234#chat');

  const updated = buildCacheBustedReloadUrl(busted, 'cafebabe5678');
  assert.equal(updated, 'http://192.168.1.10:7331/?web=1&_ui=cafebabe5678#chat');

  const cleaned = stripUiCacheBustParam(updated);
  assert.equal(cleaned, '/?web=1#chat');

  const cleanedRoot = stripUiCacheBustParam('http://192.168.1.10:7331/?_ui=cafebabe5678');
  assert.equal(cleanedRoot, '/');
});

test('ContextPanel renders the active UI build ID in the footer version label', async () => {
  const { ContextPanel } = await loadTsModule('src/components/ContextPanel.tsx');
  const html = renderToStaticMarkup(
    React.createElement(ContextPanel, {
      snapshot: null,
      connection: 'connected',
      selectedAgentId: null,
      open: true,
      onClose: () => {},
      onSelectAgent: () => {},
      onAgentDoubleClick: () => {},
      version: '0.1.0',
      uiBuild: 'a1b2c3d4e5f6',
    }),
  );

  assert.match(html, /v0\.1\.0/);
  assert.match(html, /a1b2c3d4/);
});
