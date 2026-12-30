import { test } from 'node:test';
import assert from 'node:assert/strict';
import { chain, deletes, holdersFor, shownAs, takenNames, waysIn, waysOn, waysOut } from './mapview.ts';

const places = new Map(
  [
    ['city', ''], ['village', ''], ['tavern', 'city'], ['castle', 'city'], ['cellar', 'tavern'], ['bar', 'tavern'],
  ].map(([id, parentId]) => [id, { id, parentId, name: id }]),
);
const ways = [
  { a: 'city', b: 'village', minutes: 60 },
  { a: 'castle', b: 'tavern', minutes: 5 },
  { a: 'tavern', b: 'village', minutes: 40 },
  { a: 'bar', b: 'tavern', minutes: 1 },
  { a: 'bar', b: 'cellar', minutes: 2 },
];

test('a place is drawn as itself or as what holds it', () => {
  assert.deepEqual(chain(places, 'cellar'), ['cellar', 'tavern', 'city']);
  assert.equal(shownAs(places, '', 'cellar'), 'city');
  assert.equal(shownAs(places, 'city', 'cellar'), 'tavern');
  assert.equal(shownAs(places, 'tavern', 'village'), '');
  const loop = new Map([['a', { id: 'a', parentId: 'b', name: '' }], ['b', { id: 'b', parentId: 'a', name: '' }]]);
  assert.equal(chain(loop, 'a').length, 2);
});

test('ways are drawn between what the level shows, the quickest once', () => {
  assert.deepEqual(waysOn(places, '', ways), [{ a: 'city', b: 'village', minutes: 40 }]);
  assert.deepEqual(waysOn(places, 'city', ways), [{ a: 'castle', b: 'tavern', minutes: 5 }]);
  assert.deepEqual(waysOn(places, 'tavern', ways), [{ a: 'bar', b: 'cellar', minutes: 2 }]);
});

test('ways out are marked, but never on the world map', () => {
  assert.deepEqual([...waysOut(places, 'tavern', ways)], ['bar']);
  assert.deepEqual([...waysOut(places, 'city', ways)], ['tavern']);
  assert.deepEqual([...waysOut(places, '', ways)], []);
});

test('a place cannot be moved into itself or what it holds', () => {
  assert.deepEqual(holdersFor(places, 'tavern').map((p) => p.id), ['village', 'castle']);
  assert.deepEqual(holdersFor(places, 'village').map((p) => p.id), ['city', 'tavern', 'castle', 'cellar', 'bar']);
});

test('Delete deletes a place, but not from a text field', () => {
  const key = (over: object) => deletes({ key: 'Delete', repeat: false, ctrlKey: false, altKey: false, shiftKey: false, metaKey: false, target: null, ...over });
  assert.equal(key({}), true);
  assert.equal(key({ target: { tagName: 'BUTTON' } as unknown as EventTarget }), true);
  for (const tagName of ['INPUT', 'TEXTAREA', 'SELECT']) assert.equal(key({ target: { tagName } as unknown as EventTarget }), false);
  assert.equal(key({ target: { tagName: 'DIV', isContentEditable: true } as unknown as EventTarget }), false);
  for (const over of [{ key: 'Backspace' }, { repeat: true }, { ctrlKey: true }, { altKey: true }, { shiftKey: true }, { metaKey: true }]) assert.equal(key(over), false);
});

test('names already used on the map are caught, those left out are not', () => {
  assert.deepEqual([...takenNames(['Gate', ' old  WELL', 'gate', null, ' ', 'Vault'], ['Old Well'])], [1, 2, 4]);
});

test('rooms past one left out are reached from what led to it', () => {
  const rooms = (skip: number[]) => [[], [0], [1], [2, 0], [2]].map((from, i) => ({ from, skip: skip.includes(i) }));
  assert.deepEqual(waysIn(rooms([])), [[], [0], [1], [2, 0], [2]]);
  assert.deepEqual(waysIn(rooms([2])), [[], [0], [], [1, 0], [1]]);
  assert.deepEqual(waysIn(rooms([0])), [[], [], [1], [2], [2]]);
  assert.deepEqual(waysIn(rooms([1, 2])), [[], [], [], [0], [0]]);
});
