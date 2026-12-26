import { test } from 'node:test';
import assert from 'node:assert/strict';
import { byRole, mentioned, mentionName, personLabel, roleHead } from './people.ts';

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

test('a leading @ addresses by full name, first name, role or as the narrator', () => {
  const people = [
    { id: 'g', name: 'Garrik Coldwind', role: 'cook' },
    { id: 't', name: 'Torvin' },
    { id: 'b', name: 'Torvin Black' },
    { id: 'a', name: 'Ana Ruiz' },
    { id: 'z', name: 'Ana Zamora' },
  ];
  const to = (raw: string, present: string[] = []) => mentioned(raw, people, present, ['narrator', 'Narrador']);
  assert.deepEqual(to('@Garrik Coldwind hello'), { to: 'g', body: 'hello' });
  assert.deepEqual(to('@garrik hello there'), { to: 'g', body: 'hello there' });
  assert.deepEqual(to('@Garrik, hello'), { to: 'g', body: 'hello' });
  assert.deepEqual(to('@Torvin Black hi'), { to: 'b', body: 'hi' });
  assert.deepEqual(to('@Torvin hi'), { to: 't', body: 'hi' });
  assert.deepEqual(to('@cook more stew'), { to: 'g', body: 'more stew' });
  assert.deepEqual(to('@Narrador qué pasa aquí'), { to: null, body: 'qué pasa aquí' });
  assert.equal(to('@Ana hi'), undefined);
  assert.deepEqual(to('@Ana hi', ['z']), { to: 'z', body: 'hi' });
  assert.equal(to('@Nobody hi'), undefined);
  assert.equal(to('hi @Garrik'), undefined);
});

test('the name to type is the shortest that works', () => {
  const people = [{ id: 'g', name: 'Garrik Coldwind' }, { id: 'a', name: 'Ana Ruiz' }, { id: 'z', name: 'Ana Zamora' }];
  assert.equal(mentionName(people[0], people, []), 'Garrik');
  assert.equal(mentionName(people[1], people, []), 'Ana Ruiz');
});
