import assert from 'node:assert/strict';
import { test } from 'node:test';
import { inLanguageFirst, systemLocale } from './system.ts';

test('the first system language the app has wins', () => {
  assert.equal(systemLocale(['es-MX', 'en-US'], ['en', 'es'], 'en'), 'es');
  assert.equal(systemLocale(['de-DE', 'ES'], ['en', 'es'], 'en'), 'es');
  assert.equal(systemLocale(['de-DE'], ['en', 'es'], 'en'), 'en');
  assert.equal(systemLocale([], ['en', 'es'], 'en'), 'en');
});

test('worlds in the interface language come first, otherwise in order', () => {
  const ws = [{ id: 1, language: 'es' }, { id: 2, language: 'en' }, { id: 3, language: 'es' }, { id: 4, language: 'en' }];
  assert.deepEqual(inLanguageFirst(ws, 'en').map((w) => w.id), [2, 4, 1, 3]);
  assert.deepEqual(inLanguageFirst(ws, 'fr').map((w) => w.id), [1, 2, 3, 4]);
});
