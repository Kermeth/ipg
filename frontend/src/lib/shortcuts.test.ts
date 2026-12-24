import { test } from 'node:test';
import assert from 'node:assert/strict';
import { shortcutOf, withKey } from './shortcuts.ts';

const key = (k: Partial<KeyboardEvent>) =>
  ({ key: '', code: '', altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...k }) as KeyboardEvent;

test('Alt with a letter is a story action, by physical key', () => {
  assert.equal(shortcutOf(key({ key: 'r', code: 'KeyR', altKey: true })), 'regenerate');
  assert.equal(shortcutOf(key({ key: '®', code: 'KeyR', altKey: true })), 'regenerate');
  assert.equal(shortcutOf(key({ key: 'ArrowRight', code: 'ArrowRight', altKey: true })), 'swipeNext');
  assert.equal(shortcutOf(key({ key: 'r', code: 'KeyR' })), null);
});

test('AltGr never triggers a shortcut', () => {
  // AltGr+2 types @ on a Spanish keyboard; AltGr+E types €.
  assert.equal(shortcutOf(key({ key: '€', code: 'KeyE', altKey: true, ctrlKey: true })), null);
  assert.equal(shortcutOf(key({ key: 'r', code: 'KeyR', altKey: true, ctrlKey: true })), null);
});

test('help and escape', () => {
  assert.equal(shortcutOf(key({ key: 'f', code: 'KeyF', ctrlKey: true })), 'search');
  assert.equal(shortcutOf(key({ key: 'f', code: 'KeyF' })), null);
  assert.equal(shortcutOf(key({ key: 'F1', code: 'F1' })), 'help');
  assert.equal(shortcutOf(key({ key: '/', code: 'Slash', ctrlKey: true })), 'help');
  assert.equal(shortcutOf(key({ key: 'Escape', code: 'Escape' })), 'escape');
  assert.equal(shortcutOf(key({ key: 'Escape', code: 'Escape', ctrlKey: true })), null);
});

test('button titles carry the key', () => {
  assert.equal(withKey('Regenerate', 'regenerate'), 'Regenerate (Alt+R)');
  assert.equal(withKey('Swipe', 'swipePrev'), 'Swipe');
});
