import { test } from 'node:test';
import assert from 'node:assert/strict';
import { bandOf, hidePartialMarker, rollCommand, splitRolls } from './dice.ts';

test('splitRolls separates roll lines from prose', () => {
  const segs = splitRolls('*She tries.*\n\n[🎲 Aria — climb (hard): 4 + 3 (−1) = 6, failure]\n\nShe slips.');
  assert.deepEqual(segs, [
    { kind: 'text', text: '*She tries.*' },
    { kind: 'roll', text: 'Aria — climb (hard): 4 + 3 (−1) = 6, failure' },
    { kind: 'text', text: 'She slips.' },
  ]);
  assert.deepEqual(splitRolls('Plain [🎲 not a line] text'), [{ kind: 'text', text: 'Plain [🎲 not a line] text' }]);
});

test('bandOf', () => {
  assert.equal(bandOf('x = 8, success at a cost'), 'partial');
  assert.equal(bandOf('x = 11, success'), 'hit');
  assert.equal(bandOf('x = 4, failure'), 'miss');
  assert.equal(bandOf('Aria backs off from: x'), 'off');
});

test('hidePartialMarker and rollCommand', () => {
  assert.equal(hidePartialMarker('He swings. [[roll: Odo | hi'), 'He swings.');
  assert.equal(hidePartialMarker('No marker.'), 'No marker.');
  assert.equal(rollCommand('/roll climb the wall'), 'climb the wall');
  assert.equal(rollCommand('/rollx'), null);
});
