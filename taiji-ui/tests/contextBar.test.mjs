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

test('formatContextTokens formats compact lowercase tok values', async () => {
  const { formatContextTokens, formatContextDataLine } = await loadTsModule('src/lib/contextBar.ts');
  assert.equal(formatContextTokens(850), '850');
  assert.equal(formatContextTokens(7000), '7.0k');
  assert.equal(formatContextTokens(128000), '128k');
  assert.equal(formatContextTokens(1000000), '1.0M');
  assert.equal(formatContextDataLine(7000, 128000), '7.0k / 128k tok');
  assert.equal(formatContextDataLine(7000, 0), '7.0k tok');
});

test('formatContextCost formats positive prices and omits zero', async () => {
  const { formatContextCost } = await loadTsModule('src/lib/contextBar.ts');
  assert.equal(formatContextCost(0), '');
  assert.equal(formatContextCost(-1), '');
  assert.equal(formatContextCost(0.0042), '$0.0042');
  assert.equal(formatContextCost(0.1234), '$0.123');
});

test('formatContextBarSegments supports all 5 styles with subcell and braille precision', async () => {
  const { formatContextBarSegments, normalizeContextBarStyle } = await loadTsModule('src/lib/contextBar.ts');
  assert.equal(normalizeContextBarStyle(''), 'subcell');
  assert.equal(normalizeContextBarStyle('invalid'), 'subcell');
  assert.equal(normalizeContextBarStyle('braille'), 'braille');

  const line = formatContextBarSegments(50, 20, 'line');
  assert.equal(line.filled, '━'.repeat(10));
  assert.equal(line.empty, '─'.repeat(10));

  const block = formatContextBarSegments(50, 20, 'block');
  assert.equal(block.filled, '█'.repeat(10));
  assert.equal(block.empty, '░'.repeat(10));

  const ascii = formatContextBarSegments(50, 20, 'ascii');
  assert.equal(ascii.prefix, '[');
  assert.equal(ascii.suffix, ']');
  assert.equal(ascii.filled, '#'.repeat(9));
  assert.equal(ascii.empty, '-'.repeat(9));

  const subLow = formatContextBarSegments(5, 20, 'subcell');
  assert.equal(subLow.filled, '█');
  const subTiny = formatContextBarSegments(1, 20, 'subcell');
  assert.match(subTiny.filled, /^[▏▎▍▌▋▊▉]$/);

  const braillePartial = formatContextBarSegments(22, 20, 'braille');
  assert.match(braillePartial.filled, /^⣿+[⣄⣤⣦⣶⣷]?$/);
  assert.match(braillePartial.empty, /^⣀+$/);
});

async function loadPanelHarness() {
  const result = await esbuild.build({
    stdin: {
      contents: `
        export { ContextPanel } from './src/components/ContextPanel';
        export { AppearanceProvider } from './src/lib/appearanceContext';
        export { DEFAULT_APPEARANCE } from './src/lib/appearance';
      `,
      resolveDir: uiRoot,
      loader: 'tsx',
    },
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

test('ContextPanel renders 3-line CONTEXT layout with bar and optional cost', async () => {
  const { ContextPanel, AppearanceProvider, DEFAULT_APPEARANCE } = await loadPanelHarness();

  const baseSnap = {
    context_tokens: 7000,
    context_window: 128000,
    context_used_pct: 5.5,
    input_tokens: 6000,
    output_tokens: 1000,
    estimated_cost_usd: 0.042,
    tokens_per_sec: 45,
    is_local_provider: false,
    model_label: 'claude',
    provider_label: 'anthropic',
    thinking_mode: '',
    active_skills: [],
    available_skills: [],
    decisions: [],
    lsp: [],
    agents: [],
    agent_states: {},
    agent_state_entries: {},
    mcp_servers: [],
    tool_calls: [],
    capabilities: { tools_policy: 'ASK', mcp_policy: 'ASK', skills_policy: 'AUTO', decisions_policy: 'ASK' },
    todos: [],
    hud_line: '',
  };

  const html = renderToStaticMarkup(
    React.createElement(
      AppearanceProvider,
      { value: { ...DEFAULT_APPEARANCE, context_bar_style: 'ascii' } },
      React.createElement(ContextPanel, {
        snapshot: baseSnap,
        connection: 'connected',
        selectedAgentId: '',
        open: true,
        onClose: () => {},
        onSelectAgent: () => {},
        onAgentDoubleClick: () => {},
      }),
    ),
  );
  const plain = html.replace(/<[^>]+>/g, '');

  assert.match(plain, /CONTEXT/);
  assert.match(plain, /6%/);
  assert.match(plain, /\[#+-+\]/);
  assert.match(plain, /7\.0k \/ 128k tok/);
  assert.match(plain, /\$0\.042/);

  const freeHtml = renderToStaticMarkup(
    React.createElement(
      AppearanceProvider,
      { value: { ...DEFAULT_APPEARANCE, context_bar_style: 'block' } },
      React.createElement(ContextPanel, {
        snapshot: { ...baseSnap, estimated_cost_usd: 0, is_local_provider: true },
        connection: 'connected',
        selectedAgentId: '',
        open: true,
        onClose: () => {},
        onSelectAgent: () => {},
        onAgentDoubleClick: () => {},
      }),
    ),
  );
  const freePlain = freeHtml.replace(/<[^>]+>/g, '');
  assert.match(freePlain, /█+░+/);
  assert.match(freePlain, /7\.0k \/ 128k tok/);
  assert.doesNotMatch(freePlain, /\$/);
});

test('formatBreakdownLabel formats optional item counts', async () => {
  const { formatBreakdownLabel } = await loadTsModule('src/lib/contextBar.ts');
  assert.equal(formatBreakdownLabel({ id: 'system', label: 'System', tokens: 1200 }), 'System');
  assert.equal(formatBreakdownLabel({ id: 'tools', label: 'Tools', tokens: 3100, count: 48 }), 'Tools (48)');
  assert.equal(formatBreakdownLabel({ id: 'mcp', label: 'MCP', tokens: 800, count: 0 }), 'MCP');
});

test('ContextPanel exposes context.breakdown toggle when breakdown items exist', async () => {
  const { ContextPanel, AppearanceProvider, DEFAULT_APPEARANCE } = await loadPanelHarness();
  const snap = {
    context_tokens: 7000,
    context_window: 128000,
    context_used_pct: 5.5,
    input_tokens: 6000,
    output_tokens: 1000,
    estimated_cost_usd: 0,
    tokens_per_sec: 45,
    is_local_provider: true,
    model_label: 'gemma',
    provider_label: 'llama',
    thinking_mode: '',
    active_skills: [],
    available_skills: [],
    decisions: [],
    lsp: [],
    agents: [],
    agent_states: {},
    agent_state_entries: {},
    mcp_servers: [],
    tool_calls: [],
    context_breakdown: [
      { id: 'system', label: 'System', tokens: 1200 },
      { id: 'tools', label: 'Tools', tokens: 3100, count: 48 },
      { id: 'chat', label: 'Chat', tokens: 1800 },
      { id: 'tool_outputs', label: 'Tool Outputs', tokens: 900 },
    ],
    capabilities: { tools_policy: 'ASK', mcp_policy: 'ASK', skills_policy: 'AUTO', decisions_policy: 'ASK' },
    todos: [],
    hud_line: '',
  };

  const html = renderToStaticMarkup(
    React.createElement(
      AppearanceProvider,
      { value: DEFAULT_APPEARANCE },
      React.createElement(ContextPanel, {
        snapshot: snap,
        connection: 'connected',
        selectedAgentId: '',
        open: true,
        onClose: () => {},
        onSelectAgent: () => {},
        onAgentDoubleClick: () => {},
      }),
    ),
  );
  assert.match(html, /data-testid="context\.breakdown"/);
  assert.match(html, /aria-expanded="false"/);
  assert.match(html, /▸/);

  const fs = await import('node:fs');
  const src = fs.readFileSync(path.join(uiRoot, 'src/components/ContextPanel.tsx'), 'utf8');
  assert.doesNotMatch(src, /onMouseEnter|onMouseLeave/);
});

test('ContextPanel renders distinct segment colors in the progress bar and breakdown legend', async () => {
  const { ContextPanel, AppearanceProvider, DEFAULT_APPEARANCE } = await loadPanelHarness();
  const snap = {
    context_tokens: 64000,
    context_window: 128000,
    context_used_pct: 50,
    input_tokens: 48000,
    output_tokens: 16000,
    estimated_cost_usd: 0,
    tokens_per_sec: 45,
    is_local_provider: true,
    model_label: 'gemma',
    provider_label: 'llama',
    thinking_mode: '',
    active_skills: [],
    available_skills: [],
    decisions: [],
    lsp: [],
    agents: [],
    agent_states: {},
    agent_state_entries: {},
    mcp_servers: [],
    tool_calls: [],
    context_breakdown: [
      { id: 'system', label: 'System', tokens: 16000 },
      { id: 'rag', label: 'RAG', tokens: 16000 },
      { id: 'memory', label: 'Memory', tokens: 16000 },
      { id: 'chat', label: 'Chat', tokens: 16000 },
    ],
    capabilities: { tools_policy: 'ASK', mcp_policy: 'ASK', skills_policy: 'AUTO', decisions_policy: 'ASK' },
    todos: [],
    hud_line: '',
  };

  const html = renderToStaticMarkup(
    React.createElement(
      AppearanceProvider,
      { value: { ...DEFAULT_APPEARANCE, context_bar_style: 'block' } },
      React.createElement(ContextPanel, {
        snapshot: snap,
        connection: 'connected',
        selectedAgentId: '',
        open: true,
        onClose: () => {},
        onSelectAgent: () => {},
        onAgentDoubleClick: () => {},
      }),
    ),
  );

  // Extract theme CSS variable colors inside the progress bar (no hardcoded hex)
  const barMatch = html.match(/role="progressbar"[^>]*>([\s\S]*?)<\/div>/);
  assert.ok(barMatch, 'expected progressbar markup');
  const vars = [...barMatch[1].matchAll(/color:\s*(var\(--[a-z-]+\))/g)].map((m) => m[1]);
  assert.equal(new Set(vars).size, 4, `expected 4 distinct theme color vars in bar, got ${vars.join(',')}`);
  assert.doesNotMatch(barMatch[1], /#[0-9a-fA-F]{3,6}/);

  const fs = await import('node:fs');
  const libSrc = fs.readFileSync(path.join(uiRoot, 'src/lib/contextBar.ts'), 'utf8');
  assert.doesNotMatch(libSrc, /#[0-9a-fA-F]{6}/);
});
