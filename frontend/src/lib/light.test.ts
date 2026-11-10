import { test } from 'node:test';
import assert from 'node:assert/strict';
import { lightAt } from './light.ts';

test('midday is untouched and midnight is dark blue', () => {
  assert.deepEqual(lightAt(12 * 60), { tint: '#ffffff', alpha: 0, dim: 1, figures: 1 });
  const night = lightAt(0);
  assert.equal(night.tint, '#1a2a6c');
  assert.ok(night.dim < 0.6 && night.figures > night.dim, JSON.stringify(night));
});

test('the light blends between hours rather than jumping', () => {
  const a = lightAt(18 * 60 + 29);
  const b = lightAt(18 * 60 + 30);
  assert.ok(Math.abs(a.alpha - b.alpha) < 0.01 && Math.abs(a.dim - b.dim) < 0.01);
  // Across midnight too.
  assert.ok(Math.abs(lightAt(23 * 60 + 59).dim - lightAt(0).dim) < 0.01);
});

test('dawn and dusk are warm, evening cool', () => {
  const warm = (hex: string) => parseInt(hex.slice(1, 3), 16) > parseInt(hex.slice(5, 7), 16);
  assert.ok(warm(lightAt(6 * 60).tint));
  assert.ok(warm(lightAt(18 * 60 + 30).tint));
  assert.ok(!warm(lightAt(20 * 60).tint));
});

test('any minute wraps into the day', () => {
  assert.deepEqual(lightAt(24 * 60 + 12 * 60), lightAt(12 * 60));
  assert.deepEqual(lightAt(-60), lightAt(23 * 60));
});

test('indoors, night is warm lamplight rather than moonlight', () => {
  const warm = (hex: string) => parseInt(hex.slice(1, 3), 16) > parseInt(hex.slice(5, 7), 16);
  const lamps = lightAt(23 * 60, true);
  assert.ok(warm(lamps.tint), lamps.tint);
  assert.ok(lamps.dim > lightAt(23 * 60).dim, 'lamps are brighter than the night outside');
  // By day a room is a little dimmer than the street, and blends into lamplight at dusk.
  assert.ok(lightAt(12 * 60, true).dim < 1);
  assert.ok(Math.abs(lightAt(23 * 60 + 59, true).dim - lightAt(0, true).dim) < 0.01);
});
