// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MemoryMarks, MemoryStore, withMarks } from './store';

// Encrypted is one-way on a browser (ADR 0006): a server that later calls
// an encrypted channel plain gets no plain text of it.

test('a group a device stores marks its channel encrypted', async () => {
  const marks = new MemoryMarks();
  const store = withMarks(new MemoryStore(), marks);
  const channel = crypto.randomUUID();
  const earlier = crypto.randomUUID();
  await store.put(`group:${channel}`, Uint8Array.of(1));
  await store.put(`archive:${earlier}#1`, Uint8Array.of(1));
  await store.put('device', Uint8Array.of(1));
  expect(await marks.has(channel)).toBe(true);
  expect(await marks.has(earlier)).toBe(true);
  expect(await marks.all()).toHaveLength(2);
});

test('a reset that deletes a group stored before marks keeps its channel marked', async () => {
  const kept = new MemoryStore();
  const channel = crypto.randomUUID();
  // Stored by a release whose groups did not mark their channel.
  await kept.put(`group:${channel}`, Uint8Array.of(1));
  const marks = new MemoryMarks();
  const store = withMarks(kept, marks);
  for (const k of await store.keys('')) await store.delete(k);
  expect(await store.keys('')).toEqual([]);
  expect(await marks.has(channel)).toBe(true);
});
