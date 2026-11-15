import { test } from 'node:test';
import assert from 'node:assert/strict';
import { bandOf, hidePartialMarker, rollCommand, rollText, splitRolls } from './dice.ts';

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
  assert.equal(bandOf('x = 8, éxito con un coste'), 'partial');
  assert.equal(bandOf('x = 11, éxito'), 'hit');
  assert.equal(bandOf('x = 4, fallo'), 'miss');
  assert.equal(bandOf('Aria se echa atrás: x'), 'off');
});

test('rollText words a roll line in the screen language', () => {
  const es: Record<string, string> = {
    'dice.line': '{who} — {action} ({diff}): {dice} = {total}, {band}',
    'dice.lineOff': '{who} se echa atrás: {action}',
    'dice.diff.hard': 'difícil', 'dice.diff.normal': 'normal',
    'dice.band.hit': 'Éxito', 'dice.band.partial': 'Éxito con un coste', 'dice.band.miss': 'Fallo',
  };
  const t = (key: string, p: Record<string, string | number> = {}) =>
    Object.entries(p).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), es[key] ?? key);
  assert.equal(rollText('Aria — forzar la cerradura (hard): 4 + 3 (−1) = 6, failure', t),
    'Aria — forzar la cerradura (difícil): 4 + 3 (−1) = 6, fallo');
  assert.equal(rollText('Odo — mentir (normal): 5 + 3 = 8, success at a cost', t),
    'Odo — mentir (normal): 5 + 3 = 8, éxito con un coste');
  assert.equal(rollText('Aria backs off from: saltar el muro', t), 'Aria se echa atrás: saltar el muro');
  assert.equal(rollText('something else', t), 'something else');
  // A line Go wrote in Spanish reads the same, and on an English screen in English.
  assert.equal(rollText('Aria — forzar la cerradura (difícil): 4 + 3 (−1) = 6, fallo', t),
    'Aria — forzar la cerradura (difícil): 4 + 3 (−1) = 6, fallo');
  assert.equal(rollText('Aria se echa atrás: saltar el muro', t), 'Aria se echa atrás: saltar el muro');
  const en: Record<string, string> = {
    'dice.line': '{who} — {action} ({diff}): {dice} = {total}, {band}',
    'dice.diff.easy': 'easy', 'dice.band.hit': 'Success',
  };
  const tEn = (key: string, p: Record<string, string | number> = {}) =>
    Object.entries(p).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), en[key] ?? key);
  assert.equal(rollText('Odo — trepar (fácil): 6 + 5 (+1) = 12, éxito', tEn), 'Odo — trepar (easy): 6 + 5 (+1) = 12, success');
});

test('hidePartialMarker and rollCommand', () => {
  assert.equal(hidePartialMarker('He swings. [[roll: Odo | hi'), 'He swings.');
  assert.equal(hidePartialMarker('No marker.'), 'No marker.');
  assert.equal(rollCommand('/roll climb the wall'), 'climb the wall');
  assert.equal(rollCommand('/rollx'), null);
});
