import { test } from 'node:test';
import assert from 'node:assert/strict';
import { calendarLabel, hhmm, partEmoji, shortDuration, untilNext } from './clock.ts';

test('hhmm pads', () => {
  assert.equal(hhmm({ hour: 8, minute: 5 }), '08:05');
});

test('untilNext rolls over to tomorrow', () => {
  assert.equal(untilNext(7 * 60, 8), 60);
  assert.equal(untilNext(8 * 60, 8), 24 * 60);
  assert.equal(untilNext(1440 + 23 * 60, 8), 9 * 60);
});

test('shortDuration', () => {
  assert.equal(shortDuration(25), '25 min');
  assert.equal(shortDuration(90), '1 h 30 min');
  assert.equal(shortDuration(1440 + 180 + 5), '1 d 3 h');
});

test('calendarLabel keeps the date in UTC', () => {
  assert.equal(calendarLabel('', 'en'), null);
  assert.match(calendarLabel('1892-03-14', 'en') ?? '', /Monday.*14.*1892/);
});

test('every part of the day has a sign', () => {
  for (const part of ['night', 'dawn', 'morning', 'midday', 'afternoon', 'evening']) {
    assert.ok(partEmoji(part), part);
  }
  assert.equal(partEmoji('teatime'), '');
});
