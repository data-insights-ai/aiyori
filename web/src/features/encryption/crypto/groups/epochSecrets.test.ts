// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A device's epoch ballot secrets across a channel's group generations:
// an earlier generation's, and the current one's earlier epochs, go a
// grace window after the device reached a later epoch; another channel's
// stay.
import { MemoryStore, putJson } from '../store';
import { secretGraceMs, secretAt, sweepSecrets } from './epochSecrets';

const channelId = crypto.randomUUID();
const other = crypto.randomUUID();

test('the secrets of every earlier generation and epoch go a grace window after a later epoch', async () => {
  const store = new MemoryStore();
  const kept = [
    { g: 0, e: 0 },
    { g: 0, e: 5 },
    { g: 1, e: 0 },
    { g: 1, e: 1 },
  ];
  for (const at of kept)
    await putJson(
      store,
      `ballotKey:${channelId}${at.g ? `#${String(at.g)}` : ''}:${String(at.e)}`,
      {
        secret: 'c2VjcmV0',
      },
    );
  await putJson(store, `ballotKey:${other}:0`, { secret: 'c2VjcmV0' });
  const left = async () => {
    const out = [];
    for (const at of kept) if (await secretAt(store, 'ballot', channelId, at)) out.push(at);
    return out;
  };

  await sweepSecrets(store, channelId, { g: 1, e: 1 });
  expect(await left()).toEqual(kept);
  vi.setSystemTime(Date.now() + secretGraceMs + 60_000);
  // Also where no sweep came by: a secret past its window is not used.
  expect(await left()).toEqual([{ g: 1, e: 1 }]);
  expect(await store.keys(`ballotKey:${channelId}`)).toHaveLength(1);
  await sweepSecrets(store, channelId, { g: 1, e: 1 });
  expect(await left()).toEqual([{ g: 1, e: 1 }]);
  expect(await store.get(`ballotKey:${other}:0`)).toBeDefined();
});
