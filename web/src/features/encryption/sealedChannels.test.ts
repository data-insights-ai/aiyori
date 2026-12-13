// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { waitFor } from '@testing-library/react';

import { MemoryMarks, sealedTopic } from './crypto/store';
import { knownSealed, marksOf, markSealed, openSealed, sealedNow } from './sealedChannels';

// Encrypted is one-way on this browser (ADR 0006): what the page knows
// answers at once, and a channel it does not know is asked of the marks,
// which another tab or the crypto worker may have set meanwhile. The page
// reads only the marks, never the crypto worker's store.

const quiet = () => undefined;

afterEach(() => {
  vi.unstubAllGlobals();
  vi.doUnmock('./crypto/store');
});

test('a channel marked by another tab after the page read the marks is still encrypted', async () => {
  const userId = crypto.randomUUID();
  const plain = crypto.randomUUID();
  const elsewhere = crypto.randomUUID();
  await openSealed(userId, quiet);
  expect(await knownSealed(userId, plain)).toBe(false);
  // Written to the marks without a word to this page.
  await (await marksOf(userId)).add(elsewhere);
  expect(await knownSealed(userId, elsewhere)).toBe(true);
  expect(await knownSealed(userId, plain)).toBe(false);
});

test('a mark another tab tells of while the page reads the marks is kept, and heard', async () => {
  const userId = crypto.randomUUID();
  const told = crypto.randomUUID();
  const heard: string[] = [];
  const tab = new BroadcastChannel(sealedTopic(userId));
  await openSealed(userId, (id) => heard.push(id));
  tab.postMessage(told);
  // Not in the marks: only what the page heard says it.
  await waitFor(async () => {
    expect(await knownSealed(userId, told)).toBe(true);
  });
  expect(heard).toEqual([told]);
  tab.close();
});

test('a channel the server called encrypted stays so', async () => {
  const userId = crypto.randomUUID();
  const channel = crypto.randomUUID();
  await markSealed(userId, channel);
  expect(await knownSealed(userId, channel)).toBe(true);
  expect(await (await marksOf(userId)).has(channel)).toBe(true);
});

test('the page never opens the crypto worker’s store, and reads the marks again after a failure', async () => {
  // A fresh module on mocked IndexedDB parts: the setup loaded the real one.
  vi.resetModules();
  const indexedDbMarks = vi.fn();
  const indexedDbStore = vi.fn();
  vi.doMock('./crypto/store', async (original) => ({
    ...(await original<typeof import('./crypto/store')>()),
    indexedDbMarks,
    indexedDbStore,
  }));
  const { knownSealed } = await import('./sealedChannels');
  vi.stubGlobal('indexedDB', {});
  const userId = crypto.randomUUID();
  const channel = crypto.randomUUID();
  const marks = new MemoryMarks();
  await marks.add(channel);
  indexedDbMarks.mockRejectedValueOnce(new Error('blocked')).mockResolvedValueOnce(marks);
  await expect(knownSealed(userId, channel)).rejects.toThrow('blocked');
  expect(await knownSealed(userId, channel)).toBe(true);
  expect(indexedDbStore).not.toHaveBeenCalled();
});

test('once the marks are read, a write learns at once whether a channel is marked', async () => {
  const userId = crypto.randomUUID();
  const marked = crypto.randomUUID();
  await (await marksOf(userId)).add(marked);
  expect(sealedNow(userId, marked)).toBeUndefined();
  await openSealed(userId, quiet);
  expect(sealedNow(userId, marked)).toBe(true);
  expect(sealedNow(userId, crypto.randomUUID())).toBe(false);
});
