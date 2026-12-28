import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const UI_ROOT = path.resolve(__dirname, '..');
const uiRequire = createRequire(path.join(UI_ROOT, 'package.json'));
const viteEntry = uiRequire.resolve('vite');
const viteRequire = createRequire(viteEntry);
const esbuild = viteRequire('esbuild');

function readUi(relPath) {
  return fs.readFileSync(path.join(UI_ROOT, relPath), 'utf8');
}

async function loadTsModule(relPath) {
  const result = await esbuild.build({
    entryPoints: [path.join(UI_ROOT, relPath)],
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

const composerProps = {
  textareaRef: { current: null },
  draft: '',
  onDraftChange() {},
  running: false,
  onSend() {},
  onCancel() {},
  onOpenModelPicker() {},
  overlay: null,
  onOverlay() {},
  themes: [],
  onPreviewTheme() {},
  onPickTheme() {},
  thinkingChoices: [],
  onPickThinking() {},
  actorChoices: [],
  onPickActor() {},
  onPalette() {},
  images: [],
  onAddImages() {},
  onRemoveImage() {},
  onOpenImage() {},
  chips: [],
  onRemoveChip() {},
  sttEnabled: false,
  recording: false,
  onToggleMic() {},
};

test('Composer stays in plan mode without printing Read only inside the prompt', async () => {
  const { Composer } = await loadTsModule('src/components/Composer.tsx');
  const html = renderToStaticMarkup(
    React.createElement(Composer, { ...composerProps, planMode: true }),
  );
  assert.doesNotMatch(html, /Read only/);
  assert.doesNotMatch(html, /READ-ONLY/);
  assert.doesNotMatch(html, /composer.plan-badge/);
  assert.match(html, /is-plan-mode/);
  assert.match(html, />Plan</);

  const ready = renderToStaticMarkup(
    React.createElement(Composer, { ...composerProps, planMode: true, planReady: true }),
  );
  assert.doesNotMatch(ready, /Read only/);
  assert.match(ready, /Approve &amp; execute/);

  const idle = renderToStaticMarkup(
    React.createElement(Composer, { ...composerProps, planMode: false }),
  );
  assert.doesNotMatch(idle, /is-plan-mode/);
  assert.doesNotMatch(idle, /Read only/);
});

test('Composer plus menu includes Plan next to the other prompt actions', async () => {
  const { Composer } = await loadTsModule('src/components/Composer.tsx');
  const html = renderToStaticMarkup(
    React.createElement(Composer, { ...composerProps, overlay: 'palette' }),
  );
  assert.match(html, /data-testid="composer.palette"/);
  assert.match(html, />Plan</);
  assert.match(html, />Files</);
});

test('Composer plan handoff offers approve, fresh execute, refine, and cancel', async () => {
  const { Composer } = await loadTsModule('src/components/Composer.tsx');
  const html = renderToStaticMarkup(
    React.createElement(Composer, {
      ...composerProps,
      planMode: true,
      planReady: true,
      onPlanHandoff() {},
    }),
  );
  assert.match(html, /data-testid="composer.plan-handoff"/);
  assert.match(html, /Approve &amp; execute/);
  assert.match(html, /fresh context/);
  assert.match(html, /Keep refining/);
  assert.match(html, /Cancel/);
});

test('Context panel AGENT STATE stays free of PLAN and READ-ONLY in plan mode', async () => {
  const { ContextPanel } = await loadTsModule('src/components/ContextPanel.tsx');
  const snapshot = {
    context_tokens: 10,
    context_window: 100,
    context_used_pct: 10,
    input_tokens: 0,
    output_tokens: 0,
    estimated_cost_usd: 0,
    tokens_per_sec: 0,
    is_local_provider: false,
    model_label: 'dummy',
    provider_label: 'dummy',
    thinking_mode: '',
    active_skills: [],
    available_skills: [],
    decisions: [],
    lsp: [],
    agents: [{ id: 'Taiji' }],
    agent_states: { Taiji: '' },
    mcp_servers: [],
    todos: [],
    hud_line: '',
    interaction_mode: 'plan',
    plan_ready: true,
  };
  const html = renderToStaticMarkup(
    React.createElement(ContextPanel, {
      snapshot,
      connection: 'connected',
      selectedAgentId: 'Taiji',
      open: true,
      onClose() {},
      onSelectAgent() {},
      onAgentDoubleClick() {},
    }),
  );
  assert.doesNotMatch(html, /PLAN · READ-ONLY/);
  assert.doesNotMatch(html, /READ-ONLY/);
  assert.doesNotMatch(html, />PLAN</);
  assert.doesNotMatch(html, /sidebar.actor-state/);

  const withState = renderToStaticMarkup(
    React.createElement(ContextPanel, {
      snapshot: { ...snapshot, agent_states: { Taiji: 'goal: retry invoices' } },
      connection: 'connected',
      selectedAgentId: 'Taiji',
      open: true,
      onClose() {},
      onSelectAgent() {},
      onAgentDoubleClick() {},
    }),
  );
  assert.match(withState, /retry invoices/);
  assert.doesNotMatch(withState, /READ-ONLY/);
  assert.doesNotMatch(withState, /PLAN · READ-ONLY/);

  const agentHtml = renderToStaticMarkup(
    React.createElement(ContextPanel, {
      snapshot: { ...snapshot, interaction_mode: 'agent', plan_ready: false },
      connection: 'connected',
      selectedAgentId: 'Taiji',
      open: true,
      onClose() {},
      onSelectAgent() {},
      onAgentDoubleClick() {},
    }),
  );
  assert.doesNotMatch(agentHtml, /READ-ONLY/);
});

test('App wires plan mode from the active session snapshot into the composer', () => {
  const app = readUi('src/App.tsx');
  assert.match(app, /interaction_mode/);
  assert.match(app, /planMode=/);
  assert.match(app, /planReady=/);
  assert.match(app, /\/plan approve/);
});

test('App enters plan mode from the plus menu and leaves it when the Plan chip is removed', () => {
  const app = readUi('src/App.tsx');
  const composer = readUi('src/components/Composer.tsx');
  assert.match(composer, /\['plan', 'Plan'\]/);
  assert.match(app, /action === 'plan'/);
  assert.match(app, /\/plan on/);
  assert.match(app, /\/plan exit/);
  assert.match(app, /onRemoveChip/);
});

test('Composer exposes slash picker with /plan commands when draft starts with /plan', async () => {
  const { Composer } = await loadTsModule('src/components/Composer.tsx');
  const html = renderToStaticMarkup(
    React.createElement(Composer, {
      ...composerProps,
      draft: '/plan',
      onPlanHandoff() {},
    }),
  );
  assert.match(html, /data-testid="composer\.slash-picker"/);
  assert.match(html, /\/plan on/);
  assert.match(html, /\/plan approve/);
  assert.match(html, /\/plan approve fresh/);
  assert.match(html, /\/plan refine/);
  assert.match(html, /\/plan exit/);
});

test('Composer wires hotkeys 1-4 for plan handoff when prompt is empty', () => {
  const composer = readUi('src/components/Composer.tsx');
  assert.match(composer, /'1':\s*'\/plan approve'/);
  assert.match(composer, /'2':\s*'\/plan approve fresh'/);
  assert.match(composer, /'3':\s*'\/plan refine'/);
  assert.match(composer, /'4':\s*'\/plan exit'/);
});
