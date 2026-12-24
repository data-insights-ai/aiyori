// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A device's kept group states: archiving an earlier generation, as
// reading one of its messages does, never ends the current state, and
// retiring one ends it only while it is still the current generation. The
// devices that left a group are read defensively from the store. An
// earlier generation walked forward gives no ballot secret anew.

import { Changes } from './changes';
import { memberAuthentication } from '../trust/identity';
import * as mls from '../mls';
import { secretAt } from './epochSecrets';
import { Stuck } from './groupErrors';
import { GroupStates, leftOf } from './states';
import { MemoryStore, putJson } from '../store';

const channelId = crypto.randomUUID();

async function generations() {
  const keys = await (await mls.ciphersuite()).signature.keygen();
  const device = {
    userId: crypto.randomUUID(),
    deviceId: crypto.randomUUID(),
    signKey: keys.signKey,
    publicKey: keys.publicKey,
  };
  const ctx = await mls.contextOf(memberAuthentication());
  const old = (await mls.newGroup(ctx, device, channelId, 0)).state;
  const next = (await mls.newGroup(ctx, device, channelId, 1)).state;
  const store = new MemoryStore();
  return { old, next, device, store, states: new GroupStates(store, new Changes(store)) };
}

test('archiving or retiring an older generation leaves a newer current state', async () => {
  const { old, next, states } = await generations();
  await states.save(channelId, next);
  await states.archive(channelId, old);
  await states.retire(channelId, old);
  const current = await states.state(channelId);
  expect(current && mls.groupGeneration(current)).toBe(1);
  expect(await states.archived(channelId, 0)).toBeDefined();
});

test('retiring the current generation ends it, archived', async () => {
  const { old, states } = await generations();
  await states.save(channelId, old);
  await states.retire(channelId, old);
  expect(await states.state(channelId)).toBeUndefined();
  expect(await states.archived(channelId, 0)).toBeDefined();
});

test('a list of left devices in the older format fails closed', async () => {
  const { old, device, store, states } = await generations();
  await putJson(store, `left:${mls.groupIdOf(channelId, 0)}`, [device.deviceId]);
  await expect(states.refuseReturning(old)).rejects.toThrow(Stuck);
  expect(leftOf(['a', 7]).get('a')).toBe(Number.MAX_SAFE_INTEGER);
});

test('stored left devices are read as a plain object only, never through a prototype', () => {
  const stored: unknown = JSON.parse('{"__proto__": 3, "constructor": 4, "a": "x"}');
  const left = leftOf(stored);
  expect([...left.entries()]).toEqual([
    ['__proto__', 3],
    ['constructor', 4],
    ['a', Number.MAX_SAFE_INTEGER],
  ]);
  expect(Object.prototype).not.toHaveProperty('3');
  expect(left.has('toString')).toBe(false);
  for (const other of ['left', 5, null, new Date(), new Map([['a', 1]])])
    expect(leftOf(other).size).toBe(0);
});

test('a state of an earlier generation, walked forward to read its messages, gets no ballot secret', async () => {
  const { old, next, store, states } = await generations();
  await states.record(channelId, next);
  await states.record(channelId, old);
  expect(await secretAt(store, 'ballot', channelId, { g: 0, e: 0 })).toBeUndefined();
  expect(await secretAt(store, 'ballot', channelId, { g: 1, e: 0 })).toBeDefined();
});
