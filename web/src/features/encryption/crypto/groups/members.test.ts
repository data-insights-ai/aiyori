// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A member who breaks the rules (ADR 0006's threat model): one who
// commits another person out under a commit the server cannot read, and
// one whose device's ids are spelled otherwise. The others see the change
// from the commit itself, flagged, and the evicted device comes back.
import { unsafeTestingAuthenticationService } from 'ts-mls';

import { certificateMessage } from '../trust/identity';
import * as mls from '../mls';
import { listed, person, text, World } from '../testing';

const channel = crypto.randomUUID();

test('a member who commits another out is flagged, and the device rejoins', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  const bob = await person(w, 'bob');
  const mallory = await person(w, 'mallory');
  w.members.set(channel, new Set([alice.userId, bob.userId, mallory.userId]));
  await alice.device.send(channel, text('opening'));
  await alice.device.invite(channel, bob.userId);
  await alice.device.invite(channel, mallory.userId);
  await mallory.device.read(channel, listed(w, channel));

  // Mallory removes Bob's leaf in a commit that tells the server it
  // removes nobody.
  const stored = await mallory.store.get(`group:${channel}`);
  if (!stored) throw new Error('mallory is not in the group');
  const state = mls.decodeState(stored);
  const bobs = mls.leaves(state).find((l) => l.userId === bob.userId);
  if (!bobs) throw new Error('bob is not in the group');
  const ctx = await mls.contextOf(unsafeTestingAuthenticationService);
  const made = await mls.commit(ctx, state, [], [bobs.leaf]);
  await mallory.server.postCommit(channel, {
    deviceId: mallory.device.device.deviceId,
    epoch: Number(mls.epoch(state)),
    commit: made.commit,
    groupInfo: made.groupInfo,
    added: [],
    removed: [],
    external: false,
  });

  await alice.device.send(channel, text('after'));
  expect((await alice.device.channel(channel))?.log.at(-1)).toMatchObject({
    by: mallory.userId,
    kind: 'removed',
    userId: bob.userId,
    allowed: false,
  });
  // Bob's device, still seated as far as the server knows, joins again by
  // itself, and the others take it: Bob is still in the group.
  await bob.device.send(channel, text('back'));
  const opened = await alice.device.read(channel, listed(w, channel));
  expect(opened.get(listed(w, channel).at(-1)?.id ?? '')).toMatchObject({
    payload: { text: 'back' },
    sender: { userId: bob.userId, verified: true },
  });
});

test('ids are taken only as the API spells them', () => {
  const id = crypto.randomUUID();
  const key = new Uint8Array(32);
  expect(() => certificateMessage(id.toUpperCase(), key)).toThrow(/not a UUID/);
  expect(() => certificateMessage(`{${id}}`, key)).toThrow(/not a UUID/);
  expect(certificateMessage(id, key)).toHaveLength(29 + 16 + 32);
  const credential = (userId: string) => mls.credentialOf(userId, crypto.randomUUID());
  expect(mls.credentialOwner(credential(id))).toBeDefined();
  expect(mls.credentialOwner(credential(id.toUpperCase()))).toBeUndefined();
});
