import { test } from 'node:test';
import assert from 'node:assert/strict';
import { byRole, personLabel, roleHead } from './people.ts';

test('a role-only person reads as role and place', () => {
  assert.equal(personLabel({ name: 'Bram' }), 'Bram');
  assert.equal(personLabel({ name: '', role: 'innkeeper', place: 'Rusty Anchor' }), 'innkeeper · Rusty Anchor');
  assert.equal(personLabel({ name: '', role: 'innkeeper at Rusty Anchor', place: 'Rusty Anchor' }), 'innkeeper at Rusty Anchor');
});

test('roles are matched by their head word', () => {
  assert.equal(roleHead('innkeeper at Rusty Anchor'), 'innkeeper');
  assert.equal(roleHead('the gate guard'), 'guard');
  assert.equal(roleHead('posadero · El Ancla Oxidada'), 'posadero');
  assert.equal(roleHead("the Anchor's innkeeper"), 'innkeeper');
  const people = [
    { id: 'b', role: 'innkeeper at Rusty Anchor' },
    { id: 'c', role: 'innkeeper at Salt Gull' },
    { id: 'd', role: '' },
  ];
  assert.equal(byRole('innkeeper', people, ['c'])?.id, 'c');
  assert.equal(byRole('innkeeper', people, []), undefined);
  assert.equal(byRole('guard', people, []), undefined);
});
