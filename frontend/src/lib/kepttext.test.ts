import { test } from 'node:test';
import assert from 'node:assert/strict';
import { keepTyped } from './kepttext.ts';

test('what the player typed is kept, a draft is not', () => {
  assert.equal(keepTyped('I open the door', '', ''), 'I open the door');
  assert.equal(keepTyped('  ', '', 'older'), '');
  // Asking again for another draft still keeps the first words.
  assert.equal(keepTyped('a draft', 'a draft', 'I open the door'), 'I open the door');
  // A draft the player changed is theirs.
  assert.equal(keepTyped('a draft, changed', 'a draft', 'I open the door'), 'a draft, changed');
});
