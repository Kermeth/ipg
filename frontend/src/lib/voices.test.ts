import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseProse } from './prose.ts';
import { voiceColours } from './voices.ts';

const voices = [
  { name: 'Rin Tohsaka', colour: '#ff5555' },
  { name: 'Mira', colour: '#55aaff' },
];

// The colours given to the speech runs only, in order.
function speech(text: string): string[] {
  const runs = parseProse(text);
  const colours = voiceColours(runs, voices);
  return runs.flatMap((r, i) => (r.kind === 'speech' ? [colours[i]] : []));
}

test('a quote goes to the last person named before it, across paragraphs', () => {
  const text =
    '*Rin stands amidst the throng.*\n\n*She stops abruptly and turns toward the warrior.*\n\n"Don\'t just stand there!"\n\n*She bites her lip.*\n\n"Come on. Move it!"';
  assert.deepEqual(speech(text), ['#ff5555', '#ff5555']);
});

test('the nearest sentence that names someone decides, by its first name', () => {
  assert.deepEqual(speech('*Rin glares at Mira. Mira flinches.* "Sorry."'), ['#55aaff']);
  assert.deepEqual(speech('*Mira waits. Rin glares at Mira.* "Move."'), ['#ff5555']);
});

test('a speech tag after the quote counts when nothing before it in the paragraph names anyone', () => {
  assert.deepEqual(speech('*Rin sighs.*\n\n"Fine," *Mira says.*'), ['#55aaff']);
});

test('two speakers in one message each get their own colour', () => {
  assert.deepEqual(speech('*Rin turns.* "Late again."\n\n*Mira shrugs.* "Traffic."'), ['#ff5555', '#55aaff']);
});

test('a name inside a quote is not the speaker', () => {
  assert.deepEqual(speech('*Mira points.* "Rin, look!"'), ['#55aaff']);
});

test('whole words only, and nobody named leaves the quote plain', () => {
  assert.deepEqual(speech('*The admiral nods.* "Proceed."'), ['']);
  assert.deepEqual(speech('*Mirabel laughs.* "Ha."'), ['']);
});

test('a nameless speaker is someone outside the cast, not the last person named', () => {
  const text =
    '*Alise leans on a post. She shifts her weight.* "Quit your whining, girl."\n\n' +
    '*A commotion erupts. The dockworker is sweating.*\n\n' +
    '"This wasn\'t the deal!" *the dockworker bellows, his voice cracking.*\n\n' +
    '*Rin huffs and turns back.* "Well?"';
  const v = [...voices, { name: 'Alise', colour: '#ffaa00' }];
  const runs = parseProse(text);
  const colours = voiceColours(runs, v);
  const got = runs.flatMap((r, i) => (r.kind === 'speech' ? [colours[i]] : []));
  assert.deepEqual(got, ['#ffaa00', '', '#ff5555']);
});

test('a tag leading into the quote decides', () => {
  assert.deepEqual(speech('*Rin turns away.*\n\n*A guard snaps,* "Halt!"'), ['']);
  assert.deepEqual(speech('*Rin waits.*\n\n*Mira snaps,* "Halt!"'), ['#55aaff']);
  assert.deepEqual(speech('*Mira waits.* "Fine," *Rin says.*'), ['#ff5555']);
});

test('a spanish tag puts its verb first', () => {
  assert.deepEqual(speech('*Rin se cruza de brazos.*\n\n—Ni hablar —*dice Mira*—. Me quedo.'), ['#55aaff', '#55aaff']);
  assert.deepEqual(speech('*Mira espera.*\n\n—¡Fuera de aquí! —*grita el estibador.*'), ['']);
  assert.deepEqual(speech('*Mira waits.* "Halt!" *said the guard.*'), ['']);
});

test('a name that is also a word counts only with its capital', () => {
  // "mira" is Spanish for "looks at": Rin speaks here, not Mira.
  assert.deepEqual(speech('*Rin mira hacia la puerta.* "¿Quién anda ahí?"'), ['#ff5555']);
  assert.deepEqual(speech('*Rin se gira y Mira mira hacia la puerta.* "¿Quién anda ahí?"'), ['#ff5555']);
  assert.deepEqual(speech('*Mira mira hacia la puerta.* "¿Quién anda ahí?"'), ['#55aaff']);
});
