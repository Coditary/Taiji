import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';

function loadTsModule(relPath) {
  const fullPath = path.resolve(process.cwd(), relPath);
  const src = fs.readFileSync(fullPath, 'utf8');
  const transpiled = ts.transpileModule(src, {
    compilerOptions: {
      module: ts.ModuleKind.ESNext,
      target: ts.ScriptTarget.ES2022,
    },
  }).outputText;
  const encoded = Buffer.from(transpiled, 'utf8').toString('base64');
  return import(`data:text/javascript;base64,${encoded}`);
}

test('isNearBottom returns true only when within threshold of bottom', async () => {
  const { isNearBottom } = await loadTsModule('src/lib/autoScroll.ts');

  assert.equal(isNearBottom(920, 400, 1320), true);
  assert.equal(isNearBottom(860, 400, 1320), true);
  assert.equal(isNearBottom(839, 400, 1320), false);
  assert.equal(isNearBottom(0, 400, 1320), false);
  assert.equal(isNearBottom(0, 400, 300), true);
});

test('shouldAutoScroll pauses when user scrolled up and resumes on new run', async () => {
  const { shouldAutoScroll } = await loadTsModule('src/lib/autoScroll.ts');

  assert.equal(shouldAutoScroll({ stickToBottom: true, isNewTurnOrRun: false }), true);
  assert.equal(shouldAutoScroll({ stickToBottom: false, isNewTurnOrRun: false }), false);
  assert.equal(shouldAutoScroll({ stickToBottom: false, isNewTurnOrRun: true }), true);
});
