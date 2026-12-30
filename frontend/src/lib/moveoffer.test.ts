import { test } from 'node:test';
import assert from 'node:assert/strict';
import { placeNamed } from './moveoffer.ts';

const near = (...names: string[]) => names.map((plain) => ({ id: plain, plain }));
const named = (text: string, ...names: string[]) => placeNamed(text, near(...names))?.id ?? null;

test('a nearby place is found by whole words, whatever its case, accents or article', () => {
  assert.equal(named('I walk into the kitchen.', 'Kitchen', 'Bedroom'), 'Kitchen');
  assert.equal(named('*She heads for "the rusty flagon"*', 'The Rusty Flagon'), 'The Rusty Flagon');
  assert.equal(named('Voy al salon', 'El Salón'), 'El Salón');
  assert.equal(named('Entro en la cocina', 'Cocina'), 'Cocina');
  assert.equal(named('The barrel is empty', 'Bar'), null);
  assert.equal(named('', 'Bar'), null);
  assert.equal(named('Hello there', 'Bar', ''), null);
});

test('numbered rooms and names within names are told apart', () => {
  assert.equal(named('on to Room 10', 'Room 1', 'Room 10'), 'Room 10');
  assert.equal(named('on to Room 1!', 'Room 1', 'Room 10'), 'Room 1');
  assert.equal(named('I enter the old tavern', 'Tavern', 'Old Tavern'), 'Old Tavern');
});

test('of several places the last named is where they are going', () => {
  assert.equal(named('From the bar I go down to the cellar', 'Cellar', 'Bar'), 'Cellar');
});
