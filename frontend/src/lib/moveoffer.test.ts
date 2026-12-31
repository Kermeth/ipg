import { test } from 'node:test';
import assert from 'node:assert/strict';
import { lastNamed, levelFor, offerFor } from './moveoffer.ts';

const near = (...names: string[]) => names.map((plain) => ({ id: plain, plain, near: true }));
const named = (text: string, ...names: string[]) => lastNamed(text, near(...names))?.place.id ?? null;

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

const map = [
  { id: 'Kitchen', plain: 'Kitchen', near: true },
  { id: 'Bar', plain: 'Bar', near: true },
  { id: 'Harbour', plain: 'The Harbour', near: false },
  { id: 'Train Station', plain: 'Train Station', near: false },
];
const offer = (text: string, places = map) => {
  const o = offerFor(text, places, { here: 'Main Street', player: 'Nora', others: ['Greta', 'Old Tom'] });
  return o && (o.place ? o.place.id : `+${o.fresh}`);
};

test('a place the map does not have is offered when the words go there', () => {
  const bare = map.slice(0, 2);
  for (const [text, want] of [
    ['After that i went directly to the Train Station, tired and a little late.', '+Train Station'],
    ['*After that i went directly to the Train Station, tired and a little late*', '+Train Station'],
    ['i went to the train station and bought a ticket', '+Train Station'],
    ['*walks slowly to the old lighthouse*', '+Old Lighthouse'],
    ['We head back to the Temple of Varra with the relic', '+Temple of Varra'],
    ["I make my way to Greta's room", "+Greta's Room"],
    ['Nora enters the shopping mall', '+Shopping Mall'],
    ['I leave the Kitchen and walk to the park', '+Park'],
    ['I wanted to stay, but I drove to the airport', '+Airport'],
    ['"Bye!" I say, and run to the pharmacy', '+Pharmacy'],
    ['Después voy a la estación de tren', '+Estación de tren'],
    ['Me dirijo al mercado con Greta', '+Mercado'],
    ['Entré en la biblioteca', '+Biblioteca'],
    ['I do not linger here and i head towards the Bus depot "I am late already"', '+Bus Depot'],
    ['I walk to the Coffee shop quietly', '+Coffee Shop'],
    ['She smiles and I walk to the park', '+Park'],
    ["I can't stay here so I go to the hotel", '+Hotel'],
    ['I leave for the airport', '+Airport'],
    ['I take the last train to the airport', '+Airport'],
    ['I make my way to the lighthouse', '+Lighthouse'],
    ['I take her to the hospital', '+Hospital'],
    ['I walk to Pier 9', '+Pier 9'],
    ['I walk to the 5th Avenue', '+5th Avenue'],
    ['We set off for the lighthouse', '+Lighthouse'],
    ["I'm on my way to the beach", '+Beach'],
    ['I follow her to the garage', '+Garage'],
    ['No espero más y voy a la estación', '+Estación'],
    ['Ella sonríe y yo voy al parque', '+Parque'],
    ['Tomo un taxi al aeropuerto', '+Aeropuerto'],
    ['Cojo el tren a Sevilla', '+Sevilla'],
    ['Sigo a Greta hasta el garaje', '+Garaje'],
    ['La llevo al hospital', '+Hospital'],
    ['Llevo a Greta al hospital', '+Hospital'],
    ['Me acerco a la taberna', '+Taberna'],
    ['Paso al salón', '+Salón'],
    ['Decido ir al museo', '+Museo'],
    ['He ido al mercado', '+Mercado'],
    ['Vuelvo a casa de Greta', '+Casa de Greta'],
    ['Subo las escaleras hasta el ático', '+Ático'],
    ['Salgo un momento al jardín', '+Jardín'],
    ['Corro un rato hasta el faro', '+Faro'],
    ['Regreso a la 5ª Avenida', '+5ª Avenida'],
    ['Al menos voy al parque', '+Parque'],
  ]) {
    assert.equal(offer(text, bare), want, text);
  }
});

test('words that go nowhere offer nothing', () => {
  for (const text of [
    'I miss the Train Station',
    'I want to go to the airport',
    "I don't go to the airport",
    'She went to the airport',
    'Greta walks to the airport',
    'When I went to the airport it rained',
    '"I went to the airport," I tell her',
    '“We could go to the airport”',
    'I walk to the window',
    'I walk to the workbench',
    'I go to the front door and listen',
    'I walk over to Greta',
    'I reach the end of the corridor',
    'I return to my seat',
    'I walk up to the bartender',
    'I go to bed',
    'I go to sleep',
    'I went to get some water',
    'I walk to the street',
    'I went for a walk',
    'I get to know her',
    'Voy a comer algo',
    'Voy a la puerta',
    'Subo la caja al ático',
    'Bajo la mirada al parque',
    'Llevo la llave a la caja fuerte',
    'Llevo la llave al sótano',
    'Vuelvo al 3er piso',
    'Regreso al tercer piso',
    'Vuelvo a la carga',
    'Vuelvo a casa',
    'Me acerco a Greta',
    'Me acerco al guardia',
    'Paso la mano por la mesa',
    'Paso a la acción',
    'Tomo un café en la terraza',
    'Tomo el tren en el puerto',
    'Tomo la llave al vuelo',
    'Sigo al guardia',
    'Decido no ir al museo',
    'Quiero decidir si he ido al mercado',
    'Quiero ir al aeropuerto',
    'Ella va al aeropuerto',
    "I don't want to get up and go to the airport",
    'If he calls and I go to the airport',
    'Unless I go to the airport',
    'I return to the 3rd floor',
    'I arrive at 5',
    'I move my hand to the lamp',
    'I run my hand into the bag',
    'I take the key to the safe',
    'I take it to the counter',
    'I remember the rain and we walked to the airport',
    'She gets up and goes to the airport',
    'Ella se ríe y va al aeropuerto',
    'I leave a note for the landlord',
    'I left for a while',
    'I head for the door',
    'I take out the map for the others',
    'I follow her to the window',
  ]) {
    assert.equal(offer(text), null, text);
  }
});

test('a place further off is offered only when the words go there, by its name or the end of it', () => {
  assert.equal(offer('I went to the Train Station'), 'Train Station');
  assert.equal(offer('I went to the station'), 'Train Station');
  assert.equal(offer('Then we ride to the harbour'), 'Harbour');
  assert.equal(offer('The harbour smells of fish'), null);
});

test('a nearby place needs only its name, and the last place wins', () => {
  assert.equal(offer('What is in the kitchen?'), 'Kitchen');
  assert.equal(offer('I go to the counter in the bar'), 'Bar');
  assert.equal(offer('From the bar I go to the harbour'), 'Harbour');
});

test('only words that go somewhere are asked about before they are sent', () => {
  const goes = (text: string) => offerFor(text, map, { here: 'Main Street', player: 'Nora', others: ['Greta'] })?.goes ?? null;
  const ride = '*I pull my coat tight and get inside the tram car and then take the tram to Harbour';
  assert.equal(offer(ride), 'Harbour');
  for (const text of [ride, 'I walk into the kitchen', 'I go to the counter in the bar', 'I drove to the airport', 'Entro en la biblioteca']) {
    assert.equal(goes(text), true, text);
  }
  for (const text of ['What is in the kitchen?', 'I look towards the bar', 'I walk to the window. The bar is empty.', 'I want to go to the kitchen']) {
    assert.equal(goes(text), false, text);
  }
  assert.equal(goes('I sit down'), null);
});

test('somebody the story has only mentioned is no place to add', () => {
  const said = (text: string, mentioned: string[] = [], ...story: string[]) => {
    const o = offerFor(text, map, { here: 'Main Street', player: 'Nora', others: ['Greta'], mentioned, story });
    return o && (o.place ? o.place.id : `+${o.fresh}`);
  };
  // By what the player goes on to say.
  assert.equal(said('"What?" *I go towards Harlan and stand in front of him, looking him in the eyes* "A storm?"'), null);
  assert.equal(said('I walk to the merchant and take her hand'), null);
  assert.equal(said('Voy hacia Harlan y me paro frente a él'), null);
  // By how the story speaks of them.
  assert.equal(said('I go towards Harlan'), '+Harlan');
  for (const line of ['Harlan nods slowly.', '"Trouble," Harlan said.', 'Mr. Harlan is at the bar.', "The lamp lights Harlan's tired eyes.", 'Harlan asiente.', 'La mano de Harlan tiembla.']) {
    assert.equal(said('I go towards Harlan', [], 'Rain falls.', line), null, line);
  }
  assert.equal(said('I walk over to Captain Harlan'), null);
  // By what memory has noted.
  assert.equal(said('I go towards Harlan', ['Tom Harlan']), null);
  // A place stays one, whoever is there or shares its name.
  assert.equal(said('I go to Downtown', [], 'Downtown is loud tonight. People look up at the towers of Downtown.'), '+Downtown');
  assert.equal(said('I go to the Harlan Hotel and stand in front of him', ['Harlan'], 'Harlan nods.'), '+Harlan Hotel');
  assert.equal(said('I walk to the study and take her hand'), '+Study');
  assert.equal(said('Voy a la Biblioteca Harlan y me paro junto a él'), '+Biblioteca Harlan');
  assert.equal(said('I go to the depot', ['Depot Master']), '+Depot');
  assert.equal(said('I go to the harbour and take her hand', ['Harbour']), 'Harbour');
});

test('a new place goes outside from a room, unless it is a room itself', () => {
  const levels = [{ id: 'living' }, { id: 'flat' }, { id: 'city' }, { id: '' }];
  assert.equal(levelFor('Train Station', levels, true), 'city');
  assert.equal(levelFor('Baño', levels, true), 'flat');
  assert.equal(levelFor('Train Station', levels, false), 'flat');
  assert.equal(levelFor('Train Station', [{ id: 'street' }, { id: '' }], false), '');
});
