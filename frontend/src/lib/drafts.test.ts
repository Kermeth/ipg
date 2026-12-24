import assert from 'node:assert/strict';
import { test } from 'node:test';
import { loadDraft, saveDraft } from './drafts.ts';

test('a draft is kept per world and forgotten when blank', () => {
  for (const storage of [undefined, fakeStorage()]) {
    Object.defineProperty(globalThis, 'localStorage', { value: storage, configurable: true });
    saveDraft('a', '*I wait.*');
    saveDraft('b', 'Hello');
    assert.equal(loadDraft('a'), '*I wait.*');
    assert.equal(loadDraft('b'), 'Hello');
    saveDraft('a', '  \n');
    assert.equal(loadDraft('a'), '');
    assert.equal(loadDraft('b'), 'Hello');
    saveDraft('b', '');
  }
});

function fakeStorage() {
  const m = new Map<string, string>();
  return {
    getItem: (k: string) => m.get(k) ?? null,
    setItem: (k: string, v: string) => void m.set(k, v),
    removeItem: (k: string) => void m.delete(k),
  };
}
