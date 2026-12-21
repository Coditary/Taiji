import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const uiRoot = path.resolve(__dirname, '..');
const require = createRequire(import.meta.url);
const viteRequire = createRequire(require.resolve('vite', { paths: [uiRoot] }));
const esbuild = viteRequire('esbuild');

const uiRequire = createRequire(path.join(uiRoot, 'package.json'));

async function loadTsModule(relPath) {
  const entry = path.join(uiRoot, relPath);
  const res = await esbuild.build({
    entryPoints: [entry],
    bundle: true,
    write: false,
    format: 'cjs',
    platform: 'node',
    jsx: 'automatic',
    external: ['react', 'react-dom', 'react/jsx-runtime'],
  });
  const code = res.outputFiles[0].text;
  const mod = { exports: {} };
  const fn = new Function('require', 'module', 'exports', code);
  fn(uiRequire, mod, mod.exports);
  return mod.exports;
}

test('modelPicker helper formats, sorts, filters, and supports direct custom model input', async () => {
  const mod = await loadTsModule('src/lib/modelPicker.ts');

  assert.equal(mod.formatModelDisplayLabel('ollama/gemma4_26b.gguf'), 'gemma4_26b');
  assert.equal(mod.formatModelDisplayLabel('gpt-4o'), 'gpt-4o');

  const sorted = mod.sortModelOptions([
    { id: 'ollama/qwen3.gguf', name: 'ollama/qwen3.gguf' },
    { id: 'ollama/gemma4_26b.gguf', name: 'ollama/gemma4_26b.gguf' },
    { id: 'claude-sonnet', name: 'Claude Sonnet' },
  ]);
  assert.deepEqual(
    sorted.map((m) => m.id),
    ['claude-sonnet', 'ollama/gemma4_26b.gguf', 'ollama/qwen3.gguf'],
  );

  const items = mod.buildModelPickerItems(sorted, 'gem26');
  assert.equal(items.length, 2, 'should include matching model plus custom model option when query is not an exact match');
  assert.equal(items[0].id, 'ollama/gemma4_26b.gguf');
  assert.equal(items[0].isCustom, false);
  assert.equal(items[1].id, 'gem26');
  assert.equal(items[1].isCustom, true);

  const customOnly = mod.buildModelPickerItems(sorted, 'my-custom/model-v2');
  assert.equal(customOnly.length, 1);
  assert.equal(customOnly[0].id, 'my-custom/model-v2');
  assert.equal(customOnly[0].isCustom, true);

  const exact = mod.buildModelPickerItems(sorted, 'gpt-4o');
  assert.equal(exact.length, 1);
  assert.equal(exact[0].isCustom, true);

  const exactMatch = mod.buildModelPickerItems(sorted, 'claude-sonnet');
  assert.equal(exactMatch.length, 1);
  assert.equal(exactMatch[0].id, 'claude-sonnet');
  assert.equal(exactMatch[0].isCustom, false);

  const initialIdx = mod.findCurrentModelIndex(
    mod.buildModelPickerItems(sorted, ''),
    'gemma4_26b',
  );
  assert.equal(initialIdx, 1);
});

test('ModelPickerPopover renders a single scrollable model list without provider tabs', async () => {
  const { ModelPickerPopover } = await loadTsModule('src/components/ModelPickerPopover.tsx');

  const html = renderToStaticMarkup(
    React.createElement(ModelPickerPopover, {
      provider: 'llama',
      currentModel: 'gemma4_26b',
      models: [
        { id: 'ollama/qwen3.gguf', name: 'ollama/qwen3.gguf' },
        { id: 'ollama/gemma4_26b.gguf', name: 'ollama/gemma4_26b.gguf' },
      ],
      query: '',
      activeIndex: 0,
      loading: false,
      saving: false,
      error: null,
      onActiveIndexChange: () => {},
      onSelect: () => {},
      onClose: () => {},
    }),
  );

  assert.match(html, /data-testid="composer\.model-picker"/);
  assert.doesNotMatch(html, /model-picker-providers/, 'must not render horizontal/vertical provider pill list');
  assert.doesNotMatch(html, /role="tablist"/, 'must not render provider tabs');
  assert.match(html, /role="listbox"/);
  assert.match(html, /gemma4_26b/);
  assert.match(html, /qwen3/);
  assert.match(html, /aria-selected="true"/);
});

test('ModelPickerPopover shows direct custom model row when user types an unlisted model', async () => {
  const { ModelPickerPopover } = await loadTsModule('src/components/ModelPickerPopover.tsx');

  const html = renderToStaticMarkup(
    React.createElement(ModelPickerPopover, {
      provider: 'openrouter',
      currentModel: 'gpt-4o',
      models: [{ id: 'gpt-4o', name: 'gpt-4o' }],
      query: 'anthropic/claude-sonnet-4',
      activeIndex: 0,
      loading: false,
      saving: false,
      error: null,
      onActiveIndexChange: () => {},
      onSelect: () => {},
      onClose: () => {},
    }),
  );

  assert.match(html, /anthropic\/claude-sonnet-4/);
  assert.match(html, /role="option"/);
});

test('Composer renders inline model picker directly above the bottom prompt input', async () => {
  const { Composer } = await loadTsModule('src/components/Composer.tsx');

  const html = renderToStaticMarkup(
    React.createElement(Composer, {
      textareaRef: { current: null },
      draft: '',
      onDraftChange: () => {},
      running: false,
      onSend: () => {},
      onCancel: () => {},
      onOpenModelPicker: () => {},
      modelLabel: 'gemma4_26b',
      providerLabel: 'llama',
      overlay: 'model',
      onOverlay: () => {},
      modelPicker: {
        provider: 'llama',
        currentModel: 'gemma4_26b',
        models: [
          { id: 'ollama/gemma4_26b.gguf', name: 'ollama/gemma4_26b.gguf' },
          { id: 'ollama/qwen3.gguf', name: 'ollama/qwen3.gguf' },
        ],
        query: '',
        activeIndex: 0,
        loading: false,
        saving: false,
        error: null,
        onQueryChange: () => {},
        onActiveIndexChange: () => {},
        onSelect: () => {},
        onClose: () => {},
      },
      themes: ['dark'],
      onPreviewTheme: () => {},
      onPickTheme: () => {},
      thinkingChoices: ['off', 'full'],
      onPickThinking: () => {},
      actorChoices: [],
      onPickActor: () => {},
      onPalette: () => {},
      images: [],
      onAddImages: () => {},
      onRemoveImage: () => {},
      onOpenImage: () => {},
      chips: [],
      onRemoveChip: () => {},
      sttEnabled: false,
      recording: false,
      onToggleMic: () => {},
    }),
  );

  const pickerIdx = html.indexOf('data-testid="composer.model-picker"');
  const inputIdx = html.indexOf('data-testid="composer.prompt.input"');
  assert.ok(pickerIdx !== -1, 'composer should render inline model picker when overlay === "model"');
  assert.ok(inputIdx !== -1, 'composer should render prompt input');
  assert.ok(pickerIdx < inputIdx, 'model picker list must render above the bottom prompt input');
  assert.match(html, /Filter or enter model/i, 'bottom prompt input should act as filter/custom model input');
});

test('Composer renders bottom toolbar with plus, model trigger, mic, Send ⏎, and multiline divider', async () => {
  const { Composer } = await loadTsModule('src/components/Composer.tsx');

  const baseProps = {
    textareaRef: { current: null },
    draft: '',
    onDraftChange: () => {},
    running: false,
    onSend: () => {},
    onCancel: () => {},
    onOpenModelPicker: () => {},
    modelLabel: 'qwen3.8_27b',
    providerLabel: 'llama',
    overlay: null,
    onOverlay: () => {},
    themes: ['dark'],
    onPreviewTheme: () => {},
    onPickTheme: () => {},
    thinkingChoices: ['off', 'full'],
    onPickThinking: () => {},
    actorChoices: [],
    onPickActor: () => {},
    onPalette: () => {},
    images: [],
    onAddImages: () => {},
    onRemoveImage: () => {},
    onOpenImage: () => {},
    chips: [],
    onRemoveChip: () => {},
    sttEnabled: true,
    recording: false,
    onToggleMic: () => {},
  };

  const singleHtml = renderToStaticMarkup(React.createElement(Composer, baseProps));
  const inputIdx = singleHtml.indexOf('data-testid="composer.prompt.input"');
  const toolbarIdx = singleHtml.indexOf('class="composer-toolbar"');
  const plusIdx = singleHtml.indexOf('data-testid="composer.prompt.plus"');
  const modelIdx = singleHtml.indexOf('data-testid="composer.model-trigger"');
  const micIdx = singleHtml.indexOf('data-testid="composer.speech-mic"');
  const submitIdx = singleHtml.indexOf('data-testid="composer.submit"');

  assert.ok(toolbarIdx > inputIdx, 'toolbar should render below textarea');
  assert.ok(plusIdx > toolbarIdx && modelIdx > plusIdx && micIdx > modelIdx && submitIdx > micIdx);
  assert.match(singleHtml, /Send ⏎/);
  assert.doesNotMatch(singleHtml, /is-multiline/);

  const multiHtml = renderToStaticMarkup(
    React.createElement(Composer, { ...baseProps, draft: 'hallo\ntest\ntest' }),
  );
  assert.match(multiHtml, /is-multiline/);
});
