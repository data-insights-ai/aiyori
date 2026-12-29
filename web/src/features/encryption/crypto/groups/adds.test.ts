// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Members added and removed while a reader was away: what happened since to
// who added them, or that they came back, makes the change no breach in the
// reader's log.
import { listed, person, text } from '../testing';
import { changeIdentity, syncFails, two } from '../testing/devices';
import { evict, smuggle } from '../testing/impostor';
import { revoke } from '../trust';
import { Untrusted } from './groupErrors';

const channel = crypto.randomUUID();

/** Alice and Bob in the channel's group; Bob adds Carol, Alice away. */
async function carolAdded() {
  const { w, alice, bob } = await two(channel);
  const carol = await person(w, 'carol');
  w.members.get(channel)?.add(carol.userId);
  await bob.device.read(channel, listed(w, channel));
  await bob.device.invite(channel, carol.userId);
  const log = async () => (await alice.device.channel(channel))?.log ?? [];
  return { w, alice, bob, carol, log };
}

test('an add is not flagged because who made it left since', async () => {
  const s = await carolAdded();
  s.w.members.get(channel)?.delete(s.bob.userId);
  await s.alice.device.read(channel, listed(s.w, channel));
  expect(await s.log()).toContainEqual(
    expect.objectContaining({ kind: 'added', userId: s.carol.userId, allowed: true }),
  );
  expect((await s.log()).filter((c) => !c.allowed)).toEqual([]);
  // When Bob left is the server's word, so Alice writes only once a member
  // she trusts added Carol: she herself.
  await expect(s.alice.device.send(channel, text('after'))).rejects.toThrow(Untrusted);
  await s.alice.device.invite(channel, s.carol.userId);
  await s.alice.device.send(channel, text('with Carol'));
  const seats = [s.alice, s.carol].map((p) => p.device.device.deviceId);
  expect(s.w.groups.get(channel)?.seats).toEqual(new Set(seats));
});

test('nor because their identity key changed since', async () => {
  const s = await carolAdded();
  await changeIdentity(s.w, s.bob);
  await s.alice.device.read(channel, listed(s.w, channel));
  expect(await s.alice.device.trust.changed()).toHaveLength(1);
  expect((await s.log()).filter((c) => !c.allowed)).toEqual([]);
});

test('a removal is not flagged because the person came back since', async () => {
  const { w, alice, bob } = await two(channel);
  const carol = await person(w, 'carol');
  const members = w.members.get(channel);
  members?.add(carol.userId);
  await alice.device.invite(channel, carol.userId);
  await carol.device.read(channel, listed(w, channel));
  members?.delete(bob.userId);
  // Alice learns that Bob left, then goes offline before Carol's commit
  // that takes him out.
  await carol.device.send(channel, text('without Bob'));
  await syncFails(alice, channel);
  members?.add(bob.userId);
  await carol.device.invite(channel, bob.userId);
  await alice.device.read(channel, listed(w, channel));
  const log = (await alice.device.channel(channel))?.log ?? [];
  expect(log).toContainEqual(expect.objectContaining({ kind: 'removed', userId: bob.userId }));
  expect(log.filter((c) => !c.allowed)).toEqual([]);
});

test('a removal of a person whose add the reader did not take is flagged', async () => {
  const { w, alice, bob } = await two(channel);
  const mallory = await person(w, 'mallory');
  const carol = await person(w, 'carol');
  const members = w.members.get(channel);
  members?.add(mallory.userId);
  await alice.device.invite(channel, mallory.userId);
  await bob.device.read(channel, listed(w, channel));
  members?.add(carol.userId);
  await bob.device.invite(channel, carol.userId);
  await mallory.device.read(channel, listed(w, channel));
  await evict(w, mallory, channel, carol.userId);
  members?.delete(bob.userId);
  await alice.device.read(channel, listed(w, channel));
  const log = (await alice.device.channel(channel))?.log ?? [];
  expect(log.filter((c) => !c.allowed)).toEqual([
    expect.objectContaining({ kind: 'removed', by: mallory.userId, userId: carol.userId }),
  ]);
});

// What ended before the add, as the reader knew, still breaks the rule.
test.each<[string, (s: Awaited<ReturnType<typeof two>>) => Promise<unknown>]>([
  ['left', ({ w, bob }) => Promise.resolve(w.members.get(channel)?.delete(bob.userId))],
  [
    'was revoked',
    async ({ bob }) => {
      const { deviceId, publicKey } = bob.device.device;
      const { signKey } = bob.keys.identity;
      await bob.server.removeDevice(deviceId, await revoke(signKey, bob.userId, publicKey));
    },
  ],
  ['has another identity key', ({ w, bob }) => changeIdentity(w, bob)],
  [
    'has another identity key, accepted',
    async ({ w, alice, bob }) => {
      await changeIdentity(w, bob);
      await alice.device.read(channel, listed(w, channel));
      const [changed] = await alice.device.trust.changed();
      await alice.device.trust.accept(bob.userId, changed?.fingerprint ?? '');
    },
  ],
])('an add by who %s, known before, is flagged', async (_, end) => {
  const s = await two(channel);
  const { w, alice, bob } = s;
  const eve = await person(w, 'eve');
  await bob.device.read(channel, listed(w, channel));
  await end(s);
  // Alice learns of it, but does not get to commit Bob's device out.
  const commit = vi.spyOn(alice.server, 'postCommit').mockRejectedValue(new Error('offline'));
  await alice.device.read(channel, listed(w, channel)).catch(() => undefined);
  commit.mockRestore();
  await smuggle(w, bob, channel, eve);
  await alice.device.read(channel, listed(w, channel));
  const state = await alice.device.channel(channel);
  expect(state?.log.filter((c) => !c.allowed)).toEqual([
    expect.objectContaining({ kind: 'added', by: bob.userId, userId: eve.userId }),
  ]);
  expect(state?.people).not.toContain(eve.userId);
});
