import { test } from 'node:test';
import assert from 'node:assert/strict';
import { hexToHsl, hslToHex, isHex, nameColour, readable, spreadHue, vividHue } from './colour.ts';

test('hex round-trips through hsl', () => {
  for (const hex of ['#cc3333', '#336699', '#ffffff', '#000000', '#7f7f00']) {
    assert.equal(hslToHex(hexToHsl(hex)!), hex);
  }
  assert.equal(hslToHex(hexToHsl('#c33')!), '#cc3333');
});

test('only hex is a colour', () => {
  for (const bad of ['red', 'rgb(1,2,3)', '#12345', '#123;}', 'var(--x)', '']) {
    assert.equal(isHex(bad), false, bad);
    assert.equal(readable(bad), '', bad);
  }
});

test('a dark or pale pick is pulled into the readable band, keeping its hue', () => {
  const dark = hexToHsl(readable('#200000'))!;
  assert.ok(dark.l >= 0.6 && Math.round(dark.h) === 0, readable('#200000'));
  const pale = hexToHsl(readable('#fff0f0'))!;
  assert.ok(pale.l <= 0.83, readable('#fff0f0'));
  assert.equal(readable('#aa66dd'), '#aa66dd');
});

test('a name always gives the same colour', () => {
  assert.equal(nameColour('Rin'), nameColour(' rin '));
  assert.notEqual(nameColour('Rin'), nameColour('Aria'));
  assert.ok(isHex(nameColour('')));
});

function px(colours: [number, number, number, number][], each: number): number[] {
  return colours.flatMap(([r, g, b, a]) => Array.from({ length: each }, () => [r, g, b, a]).flat());
}

test('the vivid colour of a picture wins over a wider dull spread', () => {
  // Lots of skin and grey wall, less of a bright red jumper.
  const pixels = [
    ...px([[230, 200, 180, 255]], 300),
    ...px([[90, 90, 95, 255]], 400),
    ...px([[200, 20, 30, 255]], 150),
  ];
  const h = hexToHsl(vividHue(pixels))!.h;
  assert.ok(h < 10 || h > 350, `hue ${h}`);
});

test('a grey or see-through picture has no vivid colour', () => {
  assert.equal(vividHue(px([[120, 120, 120, 255]], 50)), '');
  assert.equal(vividHue(px([[255, 0, 0, 0]], 50)), '');
});

test('a shared picture spreads its colour evenly round the wheel', () => {
  const base = '#cc3333';
  assert.equal(spreadHue(base, 0, 3), base);
  assert.equal(spreadHue(base, 2, 1), base);
  const hues = [0, 1, 2].map((k) => hexToHsl(spreadHue(base, k, 3))!.h);
  const h0 = hexToHsl(base)!.h;
  assert.ok(Math.abs(hues[1] - ((h0 + 120) % 360)) < 1.5, String(hues));
  assert.ok(Math.abs(hues[2] - ((h0 + 240) % 360)) < 1.5, String(hues));
  assert.equal(spreadHue('red', 1, 2), '');
});
