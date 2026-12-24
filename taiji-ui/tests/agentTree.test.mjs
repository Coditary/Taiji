import assert from 'node:assert/strict';
import test from 'node:test';

import {
  applyAgentEventToStatuses,
  buildAgentTree,
  cyclePermissionEffect,
  formatAgentStatus,
  parseAgentStateEntries,
  shortenToolName,
} from '../src/lib/agentTree.ts';

test('buildAgentTree nests children under their parent with tree connectors', () => {
  const rows = buildAgentTree([
    { id: 'Reviewer', parent_id: 'Taiji', status: 'done' },
    { id: 'Taiji', status: 'idle' },
    { id: 'Researcher', parent_id: 'Taiji', status: 'running' },
  ]);

  assert.equal(rows.length, 3);
  assert.equal(rows[0].entry.id, 'Taiji');
  assert.equal(rows[0].depth, 0);
  assert.equal(rows[0].treePrefix, '');

  assert.equal(rows[1].entry.id, 'Researcher');
  assert.equal(rows[1].depth, 1);
  assert.equal(rows[1].treePrefix, '├─ ');

  assert.equal(rows[2].entry.id, 'Reviewer');
  assert.equal(rows[2].depth, 1);
  assert.equal(rows[2].treePrefix, '└─ ');
});

test('buildAgentTree keeps multi-level hierarchy and orphans visible', () => {
  const rows = buildAgentTree([
    { id: 'Taiji', status: 'idle' },
    { id: 'Lead', parent_id: 'Taiji', status: 'waiting' },
    { id: 'Worker', parent_id: 'Lead', status: 'running' },
    { id: 'Orphan', parent_id: 'Missing', status: 'idle' },
  ]);

  assert.deepEqual(
    rows.map((r) => [r.entry.id, r.treePrefix]),
    [
      ['Taiji', ''],
      ['Lead', '└─ '],
      ['Worker', '   └─ '],
      ['Orphan', ''],
    ],
  );
});

test('shortenToolName and formatAgentStatus produce compact badges', () => {
  assert.equal(shortenToolName('grep'), 'rg');
  assert.equal(shortenToolName('read_file'), 'read');
  assert.equal(shortenToolName('shell'), 'sh');
  assert.equal(shortenToolName('delegate_task'), 'del');
  assert.equal(shortenToolName('custom_long_tool_name'), 'custom_l');

  assert.deepEqual(formatAgentStatus({ kind: 'idle', label: 'IDLE' }), {
    glyph: '●',
    label: 'IDLE',
    kind: 'idle',
  });
  assert.deepEqual(formatAgentStatus({ kind: 'waiting', label: 'WAITING' }), {
    glyph: '◐',
    label: 'WAITING',
    kind: 'waiting',
  });
  assert.deepEqual(formatAgentStatus({ kind: 'done', label: 'DONE' }), {
    glyph: '✓',
    label: 'DONE',
    kind: 'done',
  });
  assert.deepEqual(formatAgentStatus({ kind: 'error', label: 'ERROR' }), {
    glyph: '×',
    label: 'ERROR',
    kind: 'error',
  });
  assert.equal(formatAgentStatus({ kind: 'running', label: 'TOOL:rg' }).label, 'TOOL:rg');
});

test('parseAgentStateEntries extracts aligned key/value rows', () => {
  const entries = parseAgentStateEntries(
    'mode: deep_search · target: sway-err.log · matches: 14 · next_step: summarize_errors',
  );
  assert.deepEqual(entries, [
    { key: 'mode', value: 'deep_search' },
    { key: 'target', value: 'sway-err.log' },
    { key: 'matches', value: '14' },
    { key: 'next_step', value: 'summarize_errors' },
  ]);
});

test('applyAgentEventToStatuses tracks subagent start, tool call, parent waiting, and completion', () => {
  let state = {
    statuses: {},
    parents: {},
    activeChildren: {},
  };

  state = applyAgentEventToStatuses(state, 'Taiji', {
    type: 'subagent',
    text: 'Researcher:1',
    data: { id: 'Researcher:1', parent_id: 'Taiji', status: 'running' },
  });
  assert.equal(state.statuses['Researcher:1'].label, 'THINKING');
  assert.equal(state.statuses['Taiji'].label, 'WAITING');
  assert.equal(state.parents['Researcher:1'], 'Taiji');

  state = applyAgentEventToStatuses(state, 'Taiji', {
    type: 'tool_call',
    tool_name: 'grep',
    data: { subagent_id: 'Researcher:1' },
  });
  assert.equal(state.statuses['Researcher:1'].label, 'TOOL:rg');
  assert.equal(state.statuses['Taiji'].label, 'WAITING');

  state = applyAgentEventToStatuses(state, 'Taiji', {
    type: 'observation',
    tool_name: 'grep',
    data: { subagent_id: 'Researcher:1' },
  });
  assert.equal(state.statuses['Researcher:1'].label, 'THINKING');

  state = applyAgentEventToStatuses(state, 'Taiji', {
    type: 'subagent',
    text: 'Researcher:1',
    data: { id: 'Researcher:1', parent_id: 'Taiji', status: 'idle' },
  });
  assert.equal(state.statuses['Researcher:1'].label, 'DONE');
  assert.equal(state.statuses['Taiji'].label, 'THINKING');
});

test('ContextPanel groups Tools, MCP, Decisions, Skills, and LSP inside CAPABILITIES', async () => {
  const fs = await import('node:fs');
  const src = fs.readFileSync(new URL('../src/components/ContextPanel.tsx', import.meta.url), 'utf8');
  assert.match(src, /data-testid="sidebar\.capabilities"|testId="sidebar\.capabilities"/);
  assert.match(src, /title="CAPABILITIES"/);
  assert.match(src, /testId="sidebar\.tools"/);
  assert.match(src, /testId="sidebar\.mcp"/);
  assert.match(src, /testId="sidebar\.decisions"/);
  assert.match(src, /testId="sidebar\.skills"/);
  assert.match(src, /testId="sidebar\.lsp"/);
  const capIdx = src.indexOf('sidebar.capabilities');
  const toolsIdx = src.indexOf('sidebar.tools');
  const mcpIdx = src.indexOf('sidebar.mcp');
  const decIdx = src.indexOf('sidebar.decisions');
  const skillsIdx = src.indexOf('sidebar.skills');
  const lspIdx = src.indexOf('sidebar.lsp');
  assert.ok(capIdx >= 0 && capIdx < toolsIdx && toolsIdx < mcpIdx && mcpIdx < lspIdx && lspIdx < skillsIdx && skillsIdx < decIdx);
  assert.match(src, /●/);
  assert.match(src, /◐/);
  assert.match(src, /○/);
});

test('cyclePermissionEffect rotates allow, ask, deny forward and backward', () => {
  assert.equal(cyclePermissionEffect('ALW', 1), 'ask');
  assert.equal(cyclePermissionEffect('ALW*', 1), 'ask');
  assert.equal(cyclePermissionEffect('ASK', 1), 'deny');
  assert.equal(cyclePermissionEffect('DNY', 1), 'allow');
  assert.equal(cyclePermissionEffect('ALW', -1), 'deny');
  assert.equal(cyclePermissionEffect('DNY', -1), 'ask');
  assert.equal(cyclePermissionEffect('ASK', -1), 'allow');
});
