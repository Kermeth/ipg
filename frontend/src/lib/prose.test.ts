import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseProse, type Run } from './prose.ts';

/**
 * The invariant that matters most: nothing the model wrote may disappear off the screen.
 *
 * Asterisks are stripped from both sides before comparing, because an asterisk is the one
 * character the parser is entitled to consume — it is the marker. Every other character must
 * survive, in order, whatever state the markup is in.
 */
function assertLossless(input: string, runs: Run[]) {
  const strip = (s: string) => s.replace(/\*/g, '');
  const kept = runs.map((r) => r.text).join('');
  assert.equal(
    strip(kept),
    strip(input),
    `text was lost or invented\n  in:  ${JSON.stringify(input)}\n  out: ${JSON.stringify(kept)}`,
  );
}

function kinds(runs: Run[]) {
  return runs.map((r) => `${r.kind}:${r.text}`);
}

test('splits the convention into action and speech', () => {
  const input = '*He steps back, boots grinding.* "Who sent you?"';
  const runs = parseProse(input);
  assert.deepEqual(kinds(runs), [
    'action:He steps back, boots grinding.',
    'plain: ',
    'speech:"Who sent you?"',
  ]);
  assertLossless(input, runs);
});

test('speech keeps its quotes, action drops its asterisks', () => {
  const runs = parseProse('*nods* "yes"');
  assert.equal(runs[0].text, 'nods');
  assert.equal(runs[2].text, '"yes"');
});

test('unmarked prose is plain, which is how every older turn renders', () => {
  const input = 'The blade bites deep into the shoulder.';
  const runs = parseProse(input);
  assert.deepEqual(kinds(runs), [`plain:${input}`]);
  assertLossless(input, runs);
});

test('an unclosed asterisk is content, not markup', () => {
  // This is every streaming turn, mid-flight: the opener has arrived and the closer has not.
  // Colouring the tail as action and then re-colouring it would make the transcript flicker.
  const input = 'He turns *and then the reply was cut off mid';
  const runs = parseProse(input);
  assert.deepEqual(kinds(runs), [`plain:${input}`]);
});

test('an unclosed quote is content, not markup', () => {
  const input = 'She says "I will not';
  const runs = parseProse(input);
  assert.deepEqual(kinds(runs), [`plain:${input}`]);
  assertLossless(input, runs);
});

test('double asterisks are one marker, not bold plus content', () => {
  const runs = parseProse('**He waits.** "Well?"');
  assert.deepEqual(kinds(runs), ['action:He waits.', 'plain: ', 'speech:"Well?"']);
});

test('empty markers stay plain rather than swallowing what follows', () => {
  for (const input of ['** nothing here', '"" nothing here', '* * spaced']) {
    const runs = parseProse(input);
    assert.ok(
      runs.every((r) => r.kind === 'plain'),
      `${JSON.stringify(input)} produced ${JSON.stringify(kinds(runs))}`,
    );
    assertLossless(input, runs);
  }
});

test('typographic quotes are recognised and may be mixed with straight ones', () => {
  assert.equal(parseProse('“Who sent you?”')[0].kind, 'speech');
  // Models mix them within one sentence; a curly opener closed by a straight quote is still
  // speech, because the alternative is losing the colour for the rest of the line.
  assert.equal(parseProse('“Who sent you?"')[0].kind, 'speech');
});

test('several exchanges in one reply', () => {
  const input = '*He laughs.* "No." *He turns away.* "Not for you."';
  const runs = parseProse(input);
  assert.deepEqual(
    runs.filter((r) => r.kind !== 'plain').map((r) => r.kind),
    ['action', 'speech', 'action', 'speech'],
  );
  assertLossless(input, runs);
});

test('an apostrophe inside speech does not end it', () => {
  const runs = parseProse(`"Don't. It isn't worth it."`);
  assert.equal(runs.length, 1);
  assert.equal(runs[0].kind, 'speech');
});

test('newlines survive inside a run', () => {
  const input = '*He waits.\n\nThe rain does not stop.*';
  const runs = parseProse(input);
  assert.equal(runs.length, 1);
  assert.equal(runs[0].text, 'He waits.\n\nThe rain does not stop.');
});

test('speech inside asterisks belongs to the outer action run', () => {
  // Nesting is forbidden by the prompt but not by reality. Whatever it produces must still
  // be lossless, which is the only guarantee worth making about malformed input.
  const input = '*He says "no" and leaves.*';
  assertLossless(input, parseProse(input));
});

test('empty and whitespace input produce nothing to render', () => {
  assert.deepEqual(parseProse(''), []);
  assert.deepEqual(kinds(parseProse('   ')), ['plain:   ']);
});

test('a player line in the old habit still colours correctly', () => {
  // Real content from an existing campaign, typed by the player rather than generated.
  const input = '*Trancos hits the bandit with his sword*';
  assert.deepEqual(kinds(parseProse(input)), ['action:Trancos hits the bandit with his sword']);
});

test('adjacent runs of one kind are merged into one span', () => {
  const runs = parseProse('"Stop." "I mean it."');
  assert.deepEqual(kinds(runs), ['speech:"Stop."', 'plain: ', 'speech:"I mean it."']);
  // With nothing between them there is nothing to separate, so they become one run.
  assert.deepEqual(kinds(parseProse('"Stop.""I mean it."')), ['speech:"Stop.""I mean it."']);
});

test('a long unmarked reply is one run, not many', () => {
  const input = 'A '.repeat(500);
  const runs = parseProse(input);
  assert.equal(runs.length, 1);
  assertLossless(input, runs);
});

test('real model output, captured from a live run', () => {
  // Measured against a 26B Q4 with the format directive in the system prompt. Kept verbatim
  // because a parser tested only on hand-written examples is tested on the wrong thing.
  const narrator =
    '*You shoulder past a group of drunken farmers, your arm brushing against a sticky, ' +
    'overturned mug of ale.* *The smell of stale beer and sweat fills your nose as you reach ' +
    'the scarred wooden counter.* "Another round for the table!" *The bartender shouts over ' +
    'the roar of the crowd.*';
  const runs = parseProse(narrator);
  assertLossless(narrator, runs);
  assert.deepEqual(
    runs.filter((r) => r.kind !== 'plain').map((r) => r.kind),
    ['action', 'action', 'speech', 'action'],
  );

  const npc =
    '*He wipes a smudge of soot from his brow and glares.* ' +
    '"A blade takes time and heat. Why should I waste my coal on your sudden whim?"';
  const npcRuns = parseProse(npc);
  assertLossless(npc, npcRuns);
  assert.deepEqual(kinds(npcRuns), [
    'action:He wipes a smudge of soot from his brow and glares.',
    'plain: ',
    'speech:"A blade takes time and heat. Why should I waste my coal on your sudden whim?"',
  ]);
});

test('a reply arriving one chunk at a time never renders a marker as content', () => {
  // The streaming path parses the buffer on every delta, so every prefix has to be sane.
  const full = '*He steps back.* "Who sent you?" The rain does not stop.';
  for (let n = 1; n <= full.length; n += 1) {
    const prefix = full.slice(0, n);
    const runs = parseProse(prefix);
    assertLossless(prefix, runs);
    for (const run of runs) {
      if (run.kind === 'action') {
        assert.ok(!run.text.includes('*'), `asterisk leaked into an action run at ${n}`);
      }
    }
  }
});

// Spanish dialogue opens a line with a dash. Read as the Go formatter reads it, so a formatted
// reply ("—Hola —*dijo Juan*—. ¿Vienes?") renders its spoken parts as speech.
test('a line opening with a dash is spanish dialogue', () => {
  const input = '—Hola —*dijo Juan*—. ¿Vienes?';
  const runs = parseProse(input);
  assert.deepEqual(kinds(runs), ['speech:—Hola', 'plain: —', 'action:dijo Juan', 'plain:—. ', 'speech:¿Vienes?']);
  assertLossless(input, runs);
});

test('an unformatted aside is plain, and runs to the end of the line', () => {
  const input = 'La puerta cruje.\n\n—¿Quién anda ahí? —pregunta Odo, despacio.\n\nNadie responde.';
  const runs = parseProse(input);
  assert.deepEqual(kinds(runs), [
    'plain:La puerta cruje.\n\n',
    'speech:—¿Quién anda ahí?',
    'plain: —pregunta Odo, despacio.\n\nNadie responde.',
  ]);
  assertLossless(input, runs);
});

test('spanish dialogue in spaced en dashes, and an aside the model wrapped whole', () => {
  assert.deepEqual(kinds(parseProse('– Vete – *gruñe Odo* –, ahora.')), [
    'speech:– Vete',
    'plain: – ',
    'action:gruñe Odo',
    'plain: –, ',
    'speech:ahora.',
  ]);
  assert.deepEqual(kinds(parseProse('—Hola *—dijo Juan—.* ¿Vienes?')), [
    'speech:—Hola',
    'plain: ',
    'action:—dijo Juan—.',
    'plain: ',
    'speech:¿Vienes?',
  ]);
});

test('a dash inside narration is not dialogue', () => {
  assert.deepEqual(kinds(parseProse('*He paused —then left.*')), ['action:He paused —then left.']);
});
