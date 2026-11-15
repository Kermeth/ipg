import { test } from 'node:test';
import assert from 'node:assert/strict';
import { faceFor, EXPRESSIONS } from './expression.ts';

const all = [...EXPRESSIONS];

test('a mood shows the expression its first meaningful word means', () => {
  assert.equal(faceFor('cynical and desperate', all), 'disapproval');
  assert.equal(faceFor('frustrated and disappointed', all), 'annoyance');
  assert.equal(faceFor('irritated but serene', all), 'annoyance');
  assert.equal(faceFor('hungry and wary', all), 'nervousness');
  assert.equal(faceFor('Joyful!', all), 'joy');
});

test('no mood, no pictures, or no known word keeps the main portrait', () => {
  assert.equal(faceFor('', all), '');
  assert.equal(faceFor('furious', []), '');
  assert.equal(faceFor('purple', all), '');
});

test('a missing expression falls back to the nearest the character has', () => {
  assert.equal(faceFor('irritated', ['anger', 'joy']), 'anger');
  assert.equal(faceFor('heartbroken', ['sadness']), 'sadness');
  assert.equal(faceFor('heartbroken', ['joy']), '');
});

test('a custom label matches its own word, and negation skips a word', () => {
  assert.equal(faceFor('flustered and pink', ['flustered', 'embarrassment']), 'flustered');
  assert.equal(faceFor('not angry, just tired', all), 'neutral');
});

test('a spanish mood shows its face, in either gender and with or without accents', () => {
  assert.equal(faceFor('enfadada y celosa', all), 'anger');
  assert.equal(faceFor('Tímido', all), 'embarrassment');
  assert.equal(faceFor('timida', all), 'embarrassment');
  assert.equal(faceFor('fría y calculadora', all), 'disapproval');
  assert.equal(faceFor('burlona', all), 'amusement');
  assert.equal(faceFor('con ganas de pelea', all), '');
  assert.equal(faceFor('desconsolada', ['sadness']), 'sadness');
});

test('a spanish negation skips a word, and a label is matched by its folded spelling', () => {
  assert.equal(faceFor('nada contenta, solo cansada', all), 'neutral');
  assert.equal(faceFor('sin miedo, decidida', all), 'pride');
  assert.equal(faceFor('llena de alegría', ['Alegría', 'joy']), 'Alegría');
});
