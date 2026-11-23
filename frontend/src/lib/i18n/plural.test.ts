import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { plurals } from './plural.ts';

test('picks the form by the number', () => {
  const s = '{n|# change|# changes}';
  assert.equal(plurals(s, { n: 1 }, 'en'), '1 change');
  assert.equal(plurals(s, { n: 0 }, 'en'), '0 changes');
  assert.equal(plurals(s, { n: 3 }, 'en'), '3 changes');
  assert.equal(plurals('{m|pasó # minuto|pasaron # minutos}', { m: 1 }, 'es'), 'pasó 1 minuto');
  assert.equal(plurals('{m|pasó # minuto|pasaron # minutos}', { m: 5 }, 'es'), 'pasaron 5 minutos');
  assert.equal(plurals('mentioned {n|once|# times}', { n: 1 }, 'en'), 'mentioned once');
});

test('leaves a form alone when its number is missing', () => {
  assert.equal(plurals('{n|# change|# changes}', {}, 'en'), '{n|# change|# changes}');
  assert.equal(plurals('{n} of {total}', { n: 2, total: 3 }, 'en'), '{n} of {total}');
});

// Every plural in every catalog has two forms and names a placeholder the other language also
// uses for that key, so a typo cannot reach the screen as "{n|...".
test('catalog plurals are well formed', () => {
  const dir = new URL('.', import.meta.url);
  const cats = Object.fromEntries(
    readdirSync(dir)
      .filter((f) => f.endsWith('.json'))
      .map((f) => [f, JSON.parse(readFileSync(new URL(f, dir), 'utf8')) as Record<string, string>]),
  );
  const names = (s: string) => [...s.matchAll(/\{(\w+)\|/g)].map((m) => m[1]).sort().join(',');
  for (const [file, cat] of Object.entries(cats)) {
    for (const [key, value] of Object.entries(cat)) {
      const filled = plurals(value, { n: 2, m: 2 }, 'en');
      assert.ok(!/\{\w+\|/.test(filled), `${file} ${key}: malformed plural in ${JSON.stringify(value)}`);
      assert.equal(names(value), names(cats['en.json'][key] ?? ''), `${file} ${key}: plural placeholders differ from English`);
    }
  }
});
