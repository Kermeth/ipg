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
