import assert from 'node:assert/strict';
import { test } from 'node:test';
import { offered, ONLINE_MODELS, SUGGESTED_MODELS } from './models.ts';

// A suggestion is a plain download: one file, over https, smallest first.
test('suggested models are direct downloads, smallest first', () => {
  assert.ok(SUGGESTED_MODELS.length > 0);
  for (const m of SUGGESTED_MODELS) assert.match(m.url, /^https:\/\/huggingface\.co\/.+\/resolve\/main\/[^/]+\.gguf$/);
  const sizes = SUGGESTED_MODELS.map((m) => m.gb);
  assert.deepEqual(sizes, [...sizes].sort((a, b) => a - b));
});

test('online suggestions the server no longer lists are left out', () => {
  assert.deepEqual(offered([]), ONLINE_MODELS);
  assert.deepEqual(offered(['other/model']), []);
  assert.deepEqual(offered(['other/model', ONLINE_MODELS[1].id]), [ONLINE_MODELS[1]]);
});
