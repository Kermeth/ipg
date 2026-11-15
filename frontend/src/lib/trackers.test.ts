import { test } from 'node:test';
import assert from 'node:assert/strict';
import { describeDelta, parseItems, wornText, offText } from './trackers.ts';

const t = (key: string, p?: Record<string, string | number>) =>
  key + (p ? ' ' + Object.values(p).join('|') : '');

test('describeDelta lists time, people, arrivals', () => {
  const lines = describeDelta(
    {
      minutes: 30,
      characters: [
        { name: 'Mira', outfit: null, gained: ['coin'], lost: null, mood: 'cross', relation: null, closeness: -1 },
        { name: 'Odo', outfit: null, gained: [], lost: [], mood: null, relation: null, closeness: 0 },
        { name: 'Aria', spot: 'hearth', position: 'by the hearth', outfit: null, gained: null, lost: null, mood: 'tired', relation: null, closeness: 0 },
      ],
      arrived: ['Odo'],
      left: null,
      newSpots: ['hearth'],
    },
    t,
    (m) => `${m}m`,
  );
  assert.deepEqual(lines, [
    'trackers.timePassed 30m',
    'Mira: trackers.moodNow cross; trackers.closenessChange -1; trackers.gained coin',
    'Aria: trackers.spotNow hearth; trackers.positionNow by the hearth; trackers.moodNow tired',
    'trackers.arrived Odo',
    'trackers.newSpots hearth',
  ]);
});

test('describeDelta lists thread changes', () => {
  const lines = describeDelta(
    {
      minutes: 0, characters: null, arrived: null, left: null,
      threads: {
        opened: [{ text: 'Rumour: a monster', place: '' }],
        advanced: [{ id: 'thr_a', text: 'Find the shrine', note: 'north' }],
        closed: [{ id: 'thr_b', text: 'Old debt', outcome: 'faded' }],
        heard: null,
      },
    },
    t,
    (m) => `${m}m`,
  );
  assert.deepEqual(lines, [
    'trackers.threadOpened Rumour: a monster',
    'trackers.threadAdvanced Find the shrine|north',
    'trackers.threadFaded Old debt',
  ]);
});

test('parseItems splits, trims and dedupes', () => {
  assert.deepEqual(parseItems('rope\n  iron   key, Rope\n\n'), ['rope', 'iron key']);
});

test('describeDelta lists garment changes', () => {
  const lines = describeDelta(
    {
      minutes: 0,
      characters: [{
        name: 'Mira', gained: null, lost: null, mood: null, relation: null, closeness: 0,
        clothes: [
          { item: 'shirt', state: 'off', where: 'on the floor' },
          { item: 'skirt', state: 'open' },
          { item: 'robe', state: 'worn' },
          { item: 'boots', state: 'off' },
        ],
      }],
      arrived: null,
      left: null,
    },
    t,
    (m) => `${m}m`,
  );
  assert.deepEqual(lines, [
    'Mira: trackers.garmentOffWhere shirt|on the floor; trackers.garmentOpened skirt; trackers.garmentOn robe; trackers.garmentOff boots',
  ]);
});

test('wornText and offText split what is on from what came off', () => {
  const gs = [
    { item: 'shirt', state: 'open' },
    { item: 'skirt', state: 'worn' },
    { item: 'boots', state: 'off', where: 'by the door' },
  ];
  assert.equal(wornText(gs, t), 'trackers.garmentOpen shirt, skirt');
  assert.equal(offText(gs, t), 'trackers.garmentWhere boots|by the door');
  assert.equal(offText([], t), '');
});
