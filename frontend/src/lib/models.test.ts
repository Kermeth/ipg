import assert from 'node:assert/strict';
import { test } from 'node:test';
import { SUGGESTED_MODELS } from './models.ts';

// A suggestion is a plain download: one file, over https, smallest first.
test('suggested models are direct downloads, smallest first', () => {
  assert.ok(SUGGESTED_MODELS.length > 0);
  for (const m of SUGGESTED_MODELS) assert.match(m.url, /^https:\/\/huggingface\.co\/.+\/resolve\/main\/[^/]+\.gguf$/);
  const sizes = SUGGESTED_MODELS.map((m) => m.gb);
  assert.deepEqual(sizes, [...sizes].sort((a, b) => a - b));
});
